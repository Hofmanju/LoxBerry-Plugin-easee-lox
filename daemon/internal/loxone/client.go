// Package loxone liest Zustaende von Bausteinen direkt vom Miniserver
// (Websocket-Schnittstelle laut Loxone-Dokument "Communicating with the
// Miniserver", Stand 17.0). Easee-Lox braucht davon nur die Eintraege eines
// Wecker-Bausteins (AlarmClock, Zustand entryList), weil deren Namen das
// Ladeziel tragen ("Pendeln 30%") und kein Baustein-Ausgang sie liefert.
//
// Ablauf je Verbindung: oeffentlichen Schluessel holen (HTTP), Websocket
// oeffnen, AES-Sitzungsschluessel austauschen (RSA), mit Benutzer und
// Passwort ein Token holen oder ein gespeichertes Token verwenden,
// Strukturdatei laden, Wecker suchen, Statusmeldungen einschalten.
package loxone

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Options beschreibt die Verbindung.
type Options struct {
	Host      string // IP oder Name, ohne Schema
	Port      int    // HTTP-Port, 0 = 80
	User      string
	Password  string
	AlarmName string // Name des Wecker-Bausteins in Loxone Config
	TokenFile string // hier wird das Token gespeichert (leer = nicht speichern)
	// Status meldet den Verbindungszustand als Text (fuer die Oberflaeche).
	Status func(connected bool, text string)
	// Entries liefert die Eintraege des Weckers bei jeder Aenderung.
	Entries func([]AlarmEntry)
	// Raw liefert den Rohtext der Eintraege nach jedem Verbinden und bei
	// Aenderung, dazu die Namen der Betriebsmodi (fuer das Protokoll).
	Raw func(entryList, modes string)
	// Next: naechster Eintrag laut Miniserver (nextEntry, nextEntryTime in
	// Sekunden seit 1.1.2009), -1 = keiner.
	Next func(id string, secs float64)
	Logf func(format string, args ...any)
}

// AlarmEntry ist ein Eintrag des Wecker-Bausteins.
type AlarmEntry struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Active     bool   `json:"active"`
	TimeS      int    `json:"time_s"` // Sekunden nach Mitternacht
	Modes      []int  `json:"modes"`  // Betriebsmodi, 3 = Montag ... 9 = Sonntag
	NightLight bool   `json:"night_light,omitempty"`
	Daily      bool   `json:"daily,omitempty"`
	// OnceAt: Zeitpunkt eines einmaligen Eintrags (Unix-Sekunden). Kommt
	// nicht vom Miniserver, die Engine legt ihn fest.
	OnceAt int64 `json:"once_at,omitempty"`
}

// ParseEntryList liest den Text des Zustands entryList.
func ParseEntryList(text string) ([]AlarmEntry, error) {
	var raw map[string]struct {
		Name       string          `json:"name"`
		IsActive   json.RawMessage `json:"isActive"`
		AlarmTime  json.Number     `json:"alarmTime"`
		Modes      json.RawMessage `json:"modes"`
		NightLight json.RawMessage `json:"nightLight"`
		Daily      json.RawMessage `json:"daily"`
	}
	d := json.NewDecoder(strings.NewReader(text))
	d.UseNumber()
	if err := d.Decode(&raw); err != nil {
		return nil, fmt.Errorf("entryList ist kein JSON: %w", err)
	}
	out := make([]AlarmEntry, 0, len(raw))
	for id, r := range raw {
		t, _ := r.AlarmTime.Float64()
		out = append(out, AlarmEntry{
			ID: id, Name: r.Name, Active: jsonBool(r.IsActive), TimeS: int(t),
			Modes: jsonInts(r.Modes), NightLight: jsonBool(r.NightLight), Daily: jsonBool(r.Daily),
		})
	}
	return out, nil
}

func jsonBool(m json.RawMessage) bool {
	s := strings.Trim(strings.TrimSpace(string(m)), `"`)
	return s == "true" || s == "1"
}

// jsonInts liest [3,4,5], "3,4,5" oder eine einzelne Zahl.
func jsonInts(m json.RawMessage) []int {
	var arr []json.Number
	if json.Unmarshal(m, &arr) == nil {
		var out []int
		for _, n := range arr {
			if v, err := n.Int64(); err == nil {
				out = append(out, int(v))
			}
		}
		return out
	}
	s := strings.Trim(strings.TrimSpace(string(m)), `"`)
	var out []int
	for _, p := range strings.Split(s, ",") {
		if v, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			out = append(out, v)
		}
	}
	return out
}

// ErrAuth: Benutzer oder Passwort falsch. Dann lange warten, sonst sperrt
// der Miniserver den LoxBerry (Code 4003 nach zu vielen Fehlversuchen).
var ErrAuth = errors.New("Anmeldung am Miniserver abgelehnt (Benutzer/Passwort)")

// Run haelt die Verbindung, bis ctx endet. Nach Fehlern wird mit
// wachsendem Abstand neu verbunden.
func Run(ctx context.Context, o Options) {
	if o.Port == 0 {
		o.Port = 80
	}
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	if o.Status == nil {
		o.Status = func(bool, string) {}
	}
	wait := 30 * time.Second
	for ctx.Err() == nil {
		o.Status(false, "verbinde")
		start := time.Now()
		err := session(ctx, o)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > 10*time.Minute {
			wait = 30 * time.Second
		}
		next := wait
		if errors.Is(err, ErrAuth) {
			next = 30 * time.Minute
		}
		msg := "getrennt"
		if err != nil {
			msg = err.Error()
		}
		o.Status(false, msg)
		o.Logf("Miniserver: %s, neuer Versuch in %s", msg, next)
		select {
		case <-ctx.Done():
			return
		case <-time.After(next):
		}
		if wait < 10*time.Minute {
			wait *= 2
		}
	}
}

type conn struct {
	ws     *websocket.Conn
	key    []byte // AES-256
	iv     []byte
	salt   string
	texts  chan []byte // Antworten (Kennung 0)
	events chan event  // Ereignistabellen
	done   chan struct{}
	err    error
	wmu    sync.Mutex
}

func session(ctx context.Context, o Options) error {
	base := "http://" + o.Host + ":" + strconv.Itoa(o.Port)
	pub, err := publicKey(ctx, base)
	if err != nil {
		return err
	}
	d := websocket.Dialer{HandshakeTimeout: 15 * time.Second, Subprotocols: []string{"remotecontrol"}}
	ws, _, err := d.DialContext(ctx, "ws://"+o.Host+":"+strconv.Itoa(o.Port)+"/ws/rfc6455", nil)
	if err != nil {
		return fmt.Errorf("Websocket: %w", err)
	}
	c := &conn{ws: ws, texts: make(chan []byte, 4), events: make(chan event, 256), done: make(chan struct{})}
	defer ws.Close()
	go c.readLoop()
	stop := context.AfterFunc(ctx, func() { ws.Close() })
	defer stop()

	if err := c.keyExchange(pub); err != nil {
		return err
	}
	if err := c.auth(o); err != nil {
		return err
	}
	raw, err := c.cmd("data/LoxAPP3.json")
	if err != nil {
		return fmt.Errorf("Strukturdatei: %w", err)
	}
	st, err := findAlarm(raw, o.AlarmName)
	if err != nil {
		return err
	}
	if _, err := c.cmd("jdev/sps/enablebinstatusupdate"); err != nil {
		return fmt.Errorf("Statusmeldungen: %w", err)
	}
	o.Status(true, "verbunden, Wecker „"+o.AlarmName+"“")
	o.Logf("Miniserver verbunden, Wecker %q gefunden", o.AlarmName)

	modes, lastRaw := operatingModes(raw), ""
	nextID, nextTime := "", 0.0
	haveTime := false
	next := func() {
		if o.Next != nil && nextID != "" && haveTime {
			o.Next(nextID, nextTime)
		}
	}
	keep := time.NewTicker(60 * time.Second)
	defer keep.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.done:
			return c.err
		case <-keep.C:
			if err := c.write("keepalive"); err != nil {
				return err
			}
		case <-c.texts:
			// keine offene Anfrage: ignorieren
		case tbl := <-c.events:
			if tbl.id == 2 {
				hit := false
				for _, ev := range parseValueEvents(tbl.data) {
					switch ev.uuid {
					case st.nextEntry:
						nextID, hit = strconv.FormatFloat(ev.value, 'f', -1, 64), true
					case st.nextTime:
						nextTime, haveTime, hit = ev.value, true, true
					}
				}
				if hit {
					next()
				}
				continue
			}
			for _, ev := range parseTextEvents(tbl.data) {
				if ev.uuid == st.nextEntry { // je nach Version Text oder Zahl
					nextID = strings.TrimSpace(ev.text)
					next()
				}
				if ev.uuid != st.entryList {
					continue
				}
				if o.Raw != nil && ev.text != lastRaw {
					lastRaw = ev.text
					o.Raw(ev.text, modes)
				}
				entries, err := ParseEntryList(ev.text)
				if err != nil {
					o.Logf("Wecker: %v", err)
					continue
				}
				if o.Entries != nil {
					o.Entries(entries)
				}
			}
		}
	}
}

// publicKey: jdev/sys/getPublicKey liefert den RSA-Schluessel als
// "-----BEGIN CERTIFICATE-----<base64>-----END CERTIFICATE-----".
func publicKey(ctx context.Context, base string) (*rsa.PublicKey, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/jdev/sys/getPublicKey", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Miniserver nicht erreichbar: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	ll, err := parseLL(body)
	if err != nil {
		return nil, fmt.Errorf("getPublicKey: %w", err)
	}
	return parsePublicKey(ll.str())
}

func parsePublicKey(s string) (*rsa.PublicKey, error) {
	for _, cut := range []string{"-----BEGIN CERTIFICATE-----", "-----END CERTIFICATE-----",
		"-----BEGIN PUBLIC KEY-----", "-----END PUBLIC KEY-----", "\n", "\r", " "} {
		s = strings.ReplaceAll(s, cut, "")
	}
	der, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("oeffentlicher Schluessel: %w", err)
	}
	k, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		if cert, cerr := x509.ParseCertificate(der); cerr == nil {
			k = cert.PublicKey
		} else {
			return nil, fmt.Errorf("oeffentlicher Schluessel: %w", err)
		}
	}
	rk, ok := k.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("oeffentlicher Schluessel ist kein RSA")
	}
	return rk, nil
}

// -- Nachrichten -------------------------------------------------------------

// Jede Nachricht des Miniservers beginnt mit einem 8-Byte-Kopf (0x03,
// Kennung, Info, reserviert, Laenge uint32 LE); danach folgt - ausser bei
// Keepalive und "ausser Betrieb" - die eigentliche Nachricht.
func (c *conn) readLoop() {
	defer close(c.done)
	var want byte = 0xff
	for {
		c.ws.SetReadDeadline(time.Now().Add(3 * time.Minute))
		mt, data, err := c.ws.ReadMessage()
		if err != nil {
			c.err = fmt.Errorf("Verbindung beendet: %w", err)
			return
		}
		if mt == websocket.BinaryMessage && len(data) == 8 && data[0] == 0x03 && want == 0xff {
			id, info := data[1], data[2]
			n := binary.LittleEndian.Uint32(data[4:8])
			if info&0x01 != 0 { // geschaetzt, der genaue Kopf folgt
				continue
			}
			switch id {
			case 5:
				c.err = errors.New("Miniserver ausser Betrieb (Neustart/Update)")
				return
			case 6: // Keepalive-Antwort
				continue
			}
			if n == 0 && id != 0 {
				continue
			}
			want = id
			continue
		}
		id := want
		want = 0xff
		switch id {
		case 0, 0xff: // Antwort auf einen Befehl (auch ohne Kopf toleriert)
			select {
			case c.texts <- data:
			default:
			}
		case 2, 3: // Zahlen- und Textwerte
			c.events <- event{id, data}
		}
	}
}

func (c *conn) write(s string) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.ws.SetWriteDeadline(time.Now().Add(15 * time.Second))
	return c.ws.WriteMessage(websocket.TextMessage, []byte(s))
}

// cmd sendet einen Befehl und wartet auf die naechste Textantwort.
func (c *conn) cmd(s string) ([]byte, error) {
	// alte, nicht abgeholte Antworten verwerfen
	for len(c.texts) > 0 {
		<-c.texts
	}
	if err := c.write(s); err != nil {
		return nil, err
	}
	select {
	case b := <-c.texts:
		return b, nil
	case <-c.done:
		return nil, c.err
	case <-time.After(30 * time.Second):
		return nil, errors.New("keine Antwort vom Miniserver")
	}
}

// ll ist die Antwort {"LL":{"control":..,"value":..,"Code":"200"}}.
type ll struct {
	Control string          `json:"control"`
	Value   json.RawMessage `json:"value"`
	Code    json.RawMessage `json:"Code"`
	Code2   json.RawMessage `json:"code"`
}

func (l ll) code() int {
	for _, m := range []json.RawMessage{l.Code, l.Code2} {
		if s := strings.Trim(string(m), `" `); s != "" {
			n, _ := strconv.Atoi(s)
			return n
		}
	}
	return 0
}

func (l ll) str() string {
	var s string
	if json.Unmarshal(l.Value, &s) == nil {
		return s
	}
	return string(l.Value)
}

func parseLL(b []byte) (ll, error) {
	var w struct {
		LL ll `json:"LL"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return ll{}, fmt.Errorf("unerwartete Antwort: %.80s", string(b))
	}
	if c := w.LL.code(); c != 200 && c != 0 {
		if c == 401 || c == 403 {
			return w.LL, ErrAuth
		}
		return w.LL, fmt.Errorf("Miniserver antwortet %d (%s)", c, w.LL.Control)
	}
	return w.LL, nil
}

func (c *conn) cmdLL(s string) (ll, error) {
	b, err := c.cmd(s)
	if err != nil {
		return ll{}, err
	}
	return parseLL(b)
}

// -- Verschluesselung --------------------------------------------------------

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *conn) keyExchange(pub *rsa.PublicKey) error {
	keyHex, ivHex := randHex(32), randHex(16)
	c.key, _ = hex.DecodeString(keyHex)
	c.iv, _ = hex.DecodeString(ivHex)
	c.salt = randHex(2)
	enc, err := rsa.EncryptPKCS1v15(rand.Reader, pub, []byte(keyHex+":"+ivHex))
	if err != nil {
		return err
	}
	if _, err := c.cmdLL("jdev/sys/keyexchange/" + base64.StdEncoding.EncodeToString(enc)); err != nil {
		return fmt.Errorf("Schluesselaustausch: %w", err)
	}
	return nil
}

// encCmd verschluesselt einen Befehl (AES-256-CBC, Null-Auffuellung).
func (c *conn) encCmd(s string) string {
	plain := []byte("salt/" + c.salt + "/" + s)
	if r := len(plain) % aes.BlockSize; r != 0 {
		plain = append(plain, make([]byte, aes.BlockSize-r)...)
	}
	blk, _ := aes.NewCipher(c.key)
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(blk, c.iv).CryptBlocks(out, plain)
	return "jdev/sys/enc/" + url.QueryEscape(base64.StdEncoding.EncodeToString(out))
}

// -- Anmeldung ---------------------------------------------------------------

type tokenInfo struct {
	Token      string `json:"token"`
	ValidUntil int64  `json:"validUntil"` // Sekunden seit 1.1.2009
	User       string `json:"user,omitempty"`
}

var lxEpoch = time.Date(2009, 1, 1, 0, 0, 0, 0, time.UTC)

func (t tokenInfo) until() time.Time { return lxEpoch.Add(time.Duration(t.ValidUntil) * time.Second) }

type keyInfo struct {
	Key     string `json:"key"`
	Salt    string `json:"salt"`
	HashAlg string `json:"hashAlg"`
}

func (c *conn) getKey2(user string) (keyInfo, error) {
	l, err := c.cmdLL(c.encCmd("jdev/sys/getkey2/" + url.PathEscape(user)))
	if err != nil {
		return keyInfo{}, err
	}
	var k keyInfo
	if err := json.Unmarshal(l.Value, &k); err != nil || k.Key == "" {
		return keyInfo{}, fmt.Errorf("getkey2: unerwartete Antwort")
	}
	return k, nil
}

func hasher(alg string) func() hash.Hash {
	if strings.EqualFold(alg, "SHA1") {
		return sha1.New
	}
	return sha256.New
}

// hmacHex: HMAC(msg) mit dem als Hex gelieferten Schluessel, Ergebnis hex.
func hmacHex(alg, keyHex, msg string) string {
	key, err := hex.DecodeString(keyHex)
	if err != nil {
		key = []byte(keyHex)
	}
	m := hmac.New(hasher(alg), key)
	m.Write([]byte(msg))
	return hex.EncodeToString(m.Sum(nil))
}

// userHash: HMAC("{user}:{PWHASH}") mit PWHASH = HASH("{passwort}:{salt}")
// in Grossbuchstaben.
func userHash(alg, keyHex, salt, user, password string) string {
	h := hasher(alg)()
	h.Write([]byte(password + ":" + salt))
	pw := strings.ToUpper(hex.EncodeToString(h.Sum(nil)))
	return hmacHex(alg, keyHex, user+":"+pw)
}

func (c *conn) auth(o Options) error {
	if t, ok := loadToken(o.TokenFile, o.User); ok {
		k, err := c.getKey2(o.User)
		if err != nil {
			return err
		}
		l, err := c.cmdLL(c.encCmd("authwithtoken/" + hmacHex(k.HashAlg, k.Key, t.Token) + "/" + url.PathEscape(o.User)))
		if err == nil {
			var r tokenInfo
			if json.Unmarshal(l.Value, &r) == nil && r.ValidUntil > 0 {
				t.ValidUntil = r.ValidUntil
				saveToken(o.TokenFile, t)
			}
			if time.Until(t.until()) < 7*24*time.Hour {
				c.refresh(o, t)
			}
			return nil
		}
		o.Logf("Miniserver: gespeichertes Token abgelehnt (%v), neue Anmeldung", err)
		// Bei abgelehntem Token ist die Verbindung je nach Version zu:
		// neue Anmeldung erst beim naechsten Versuch.
		os.Remove(o.TokenFile)
		return errors.New("gespeichertes Token abgelehnt, melde neu an")
	}
	if o.User == "" || o.Password == "" {
		return fmt.Errorf("%w: kein Benutzer/Passwort eingetragen", ErrAuth)
	}
	k, err := c.getKey2(o.User)
	if err != nil {
		return err
	}
	h := userHash(k.HashAlg, k.Key, k.Salt, o.User, o.Password)
	// Berechtigung 4 = App (langlebiges Token, wird gespeichert und bei
	// jeder Verbindung wiederverwendet statt neu angelegt).
	uuid := "0eb5a1e0-0000-0001-ffff" + randHex(6)
	cmd := fmt.Sprintf("jdev/sys/getjwt/%s/%s/4/%s/%s", h, url.PathEscape(o.User), uuid, url.PathEscape("Easee-Lox"))
	l, err := c.cmdLL(c.encCmd(cmd))
	if err != nil {
		return err
	}
	var t tokenInfo
	if err := json.Unmarshal(l.Value, &t); err != nil || t.Token == "" {
		return errors.New("getjwt: kein Token erhalten")
	}
	t.User = o.User
	saveToken(o.TokenFile, t)
	return nil
}

func (c *conn) refresh(o Options, t tokenInfo) {
	k, err := c.getKey2(o.User)
	if err != nil {
		return
	}
	l, err := c.cmdLL(c.encCmd("jdev/sys/refreshjwt/" + hmacHex(k.HashAlg, k.Key, t.Token) + "/" + url.PathEscape(o.User)))
	if err != nil {
		o.Logf("Miniserver: Token verlaengern fehlgeschlagen: %v", err)
		return
	}
	var r tokenInfo
	if json.Unmarshal(l.Value, &r) == nil && r.ValidUntil > 0 {
		if r.Token != "" {
			t.Token = r.Token
		}
		t.ValidUntil = r.ValidUntil
		saveToken(o.TokenFile, t)
	}
}

func loadToken(path, user string) (tokenInfo, bool) {
	if path == "" {
		return tokenInfo{}, false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return tokenInfo{}, false
	}
	var t tokenInfo
	if json.Unmarshal(b, &t) != nil || t.Token == "" || t.User != user || time.Until(t.until()) < time.Hour {
		return tokenInfo{}, false
	}
	return t, true
}

func saveToken(path string, t tokenInfo) {
	if path == "" {
		return
	}
	b, _ := json.Marshal(t)
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		os.Rename(tmp, path)
	}
}

// -- Strukturdatei und Ereignisse -------------------------------------------

// alarmStates: UUIDs der Zustaende des Weckers.
type alarmStates struct {
	entryList, nextEntry, nextTime string
}

// findAlarm sucht den Wecker-Baustein mit dem Namen und liefert die UUID
// seines Zustands entryList.
func findAlarm(raw []byte, name string) (alarmStates, error) {
	var s struct {
		Controls map[string]struct {
			Name   string         `json:"name"`
			Type   string         `json:"type"`
			States map[string]any `json:"states"`
		} `json:"controls"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return alarmStates{}, fmt.Errorf("Strukturdatei: %w", err)
	}
	var found []string
	for _, ctl := range s.Controls {
		if ctl.Type != "AlarmClock" {
			continue
		}
		found = append(found, ctl.Name)
		if strings.EqualFold(strings.TrimSpace(ctl.Name), strings.TrimSpace(name)) {
			id := func(k string) string {
				u, _ := ctl.States[k].(string)
				return strings.ToLower(u)
			}
			if id("entryList") != "" {
				return alarmStates{id("entryList"), id("nextEntry"), id("nextEntryTime")}, nil
			}
		}
	}
	if len(found) == 0 {
		return alarmStates{}, fmt.Errorf("kein Wecker für diesen Benutzer sichtbar (Rechte?)")
	}
	return alarmStates{}, fmt.Errorf("Wecker „%s“ nicht gefunden (sichtbar: %s)", name, strings.Join(found, ", "))
}

// operatingModes: Betriebsmodi der Strukturdatei ausser den Wochentagen
// (3 bis 9) als Text, z. B. "0 Feiertag, 1 Urlaub".
func operatingModes(raw []byte) string {
	var s struct {
		Modes map[string]any `json:"operatingModes"`
	}
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	var ids []int
	for k := range s.Modes {
		if n, err := strconv.Atoi(k); err == nil && (n < 3 || n > 9) {
			ids = append(ids, n)
		}
	}
	sort.Ints(ids)
	var parts []string
	for _, n := range ids {
		parts = append(parts, fmt.Sprintf("%d %v", n, s.Modes[strconv.Itoa(n)]))
	}
	return strings.Join(parts, ", ")
}

// event: eine Ereignistabelle mit ihrer Kennung (2 = Zahlen, 3 = Texte).
type event struct {
	id   byte
	data []byte
}

type valueEvent struct {
	uuid  string
	value float64
}

// parseValueEvents: je Ereignis UUID (16) und Wert (float64 LE).
func parseValueEvents(b []byte) []valueEvent {
	var out []valueEvent
	for ; len(b) >= 24; b = b[24:] {
		out = append(out, valueEvent{uuidString(b[:16]), math.Float64frombits(binary.LittleEndian.Uint64(b[16:24]))})
	}
	return out
}

type textEvent struct {
	uuid, text string
}

// uuidString: Loxone-UUID aus 16 Bytes (Data1 LE, Data2 LE, Data3 LE, Data4).
func uuidString(b []byte) string {
	return fmt.Sprintf("%08x-%04x-%04x-%s", binary.LittleEndian.Uint32(b[0:4]),
		binary.LittleEndian.Uint16(b[4:6]), binary.LittleEndian.Uint16(b[6:8]), hex.EncodeToString(b[8:16]))
}

// parseTextEvents: je Ereignis UUID (16), Icon-UUID (16), Laenge (uint32
// LE), Text; jedes Ereignis beginnt an einer durch 4 teilbaren Stelle.
func parseTextEvents(b []byte) []textEvent {
	var out []textEvent
	for len(b) >= 36 {
		n := int(binary.LittleEndian.Uint32(b[32:36]))
		if n < 0 || 36+n > len(b) {
			break
		}
		out = append(out, textEvent{uuid: uuidString(b[0:16]), text: string(bytes.TrimRight(b[36:36+n], "\x00"))})
		step := 36 + n
		if r := step % 4; r != 0 {
			step += 4 - r
		}
		if step > len(b) {
			break
		}
		b = b[step:]
	}
	return out
}
