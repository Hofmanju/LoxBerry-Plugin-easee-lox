package loxone

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestParseEntryList(t *testing.T) {
	txt := `{"1":{"name":"Pendeln 30%","isActive":true,"alarmTime":27000,"modes":[3,4,5,6,7],"nightLight":false,"daily":false},` +
		`"2":{"name":"Fahrt Max","isActive":false,"alarmTime":"30600","modes":"8,9"}}`
	es, err := ParseEntryList(txt)
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 2 {
		t.Fatalf("%d Eintraege", len(es))
	}
	for _, e := range es {
		switch e.ID {
		case "1":
			if !e.Active || e.TimeS != 27000 || len(e.Modes) != 5 || e.Modes[0] != 3 {
				t.Errorf("Eintrag 1: %+v", e)
			}
		case "2":
			if e.Active || e.TimeS != 30600 || len(e.Modes) != 2 || e.Modes[1] != 9 {
				t.Errorf("Eintrag 2: %+v", e)
			}
		}
	}
}

func encodeUUID(s string) []byte {
	p := strings.Split(s, "-")
	b := make([]byte, 16)
	d1, _ := strconv.ParseUint(p[0], 16, 32)
	d2, _ := strconv.ParseUint(p[1], 16, 16)
	d3, _ := strconv.ParseUint(p[2], 16, 16)
	binary.LittleEndian.PutUint32(b[0:], uint32(d1))
	binary.LittleEndian.PutUint16(b[4:], uint16(d2))
	binary.LittleEndian.PutUint16(b[6:], uint16(d3))
	d4, _ := hex.DecodeString(p[3])
	copy(b[8:], d4)
	return b
}

func textTable(evs ...textEvent) []byte {
	var b []byte
	for _, ev := range evs {
		b = append(b, encodeUUID(ev.uuid)...)
		b = append(b, make([]byte, 16)...)
		n := make([]byte, 4)
		binary.LittleEndian.PutUint32(n, uint32(len(ev.text)))
		b = append(b, n...)
		b = append(b, ev.text...)
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
	}
	return b
}

func TestParseTextEvents(t *testing.T) {
	u1 := "1f6fd9dc-01cf-6e18-ffff0d3f4ab290a0"
	u2 := "0eb5a1e0-0123-4567-89abcdef01234567"
	tbl := textTable(textEvent{u1, "abc"}, textEvent{u2, "{\"x\":1}"})
	evs := parseTextEvents(tbl)
	if len(evs) != 2 || evs[0].uuid != u1 || evs[0].text != "abc" || evs[1].uuid != u2 || evs[1].text != `{"x":1}` {
		t.Fatalf("%+v", evs)
	}
}

func TestFindAlarm(t *testing.T) {
	raw := []byte(`{"controls":{"a":{"name":"Wecker Licht","type":"AlarmClock","states":{"entryList":"11111111-0000-0000-0000000000000001"}},
		"b":{"name":"Fahrzeug fertig um","type":"AlarmClock","states":{"entryList":"22222222-0000-0000-0000000000000002"}}}}`)
	u, err := findAlarm(raw, "fahrzeug fertig um ")
	if err != nil || u.entryList != "22222222-0000-0000-0000000000000002" {
		t.Fatalf("%q %v", u, err)
	}
	if _, err := findAlarm(raw, "Gibt es nicht"); err == nil || !strings.Contains(err.Error(), "Wecker Licht") {
		t.Fatalf("Fehlertext: %v", err)
	}
}

// fakeMS spielt einen Miniserver nach, soweit ihn der Client braucht.
type fakeMS struct {
	t        *testing.T
	priv     *rsa.PrivateKey
	user, pw string
	salt     string
	stateID  string
	mu       sync.Mutex
	logins   int
	tokens   int
	ws       *websocket.Conn
}

func (f *fakeMS) handler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/jdev/sys/getPublicKey" {
		der, _ := x509.MarshalPKIXPublicKey(&f.priv.PublicKey)
		fmt.Fprintf(w, `{"LL":{"control":"dev/sys/getPublicKey","value":"-----BEGIN CERTIFICATE-----%s-----END CERTIFICATE-----","Code":"200"}}`,
			base64.StdEncoding.EncodeToString(der))
		return
	}
	up := websocket.Upgrader{Subprotocols: []string{"remotecontrol"}}
	ws, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	f.mu.Lock()
	f.ws = ws
	f.mu.Unlock()
	var key, iv []byte
	send := func(id byte, payload []byte, text bool) {
		h := []byte{3, id, 0, 0, 0, 0, 0, 0}
		binary.LittleEndian.PutUint32(h[4:], uint32(len(payload)))
		ws.WriteMessage(websocket.BinaryMessage, h)
		if id == 6 {
			return
		}
		mt := websocket.BinaryMessage
		if text {
			mt = websocket.TextMessage
		}
		ws.WriteMessage(mt, payload)
	}
	ok := func(ctl, val string) {
		send(0, []byte(fmt.Sprintf(`{"LL":{"control":%q,"value":%s,"Code":"200"}}`, ctl, val)), true)
	}
	for {
		_, msg, err := ws.ReadMessage()
		if err != nil {
			return
		}
		cmd := string(msg)
		if strings.HasPrefix(cmd, "jdev/sys/enc/") {
			c, _ := url.QueryUnescape(strings.TrimPrefix(cmd, "jdev/sys/enc/"))
			ct, _ := base64.StdEncoding.DecodeString(c)
			blk, _ := aes.NewCipher(key)
			pt := make([]byte, len(ct))
			cipher.NewCBCDecrypter(blk, iv).CryptBlocks(pt, ct)
			s := strings.TrimRight(string(pt), "\x00")
			if !strings.HasPrefix(s, "salt/") {
				f.t.Errorf("ohne Salt: %q", s)
			}
			cmd = s[strings.Index(s[5:], "/")+6:]
		}
		switch {
		case strings.HasPrefix(cmd, "jdev/sys/keyexchange/"):
			enc, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(cmd, "jdev/sys/keyexchange/"))
			pt, err := rsa.DecryptPKCS1v15(rand.Reader, f.priv, enc)
			if err != nil {
				f.t.Errorf("keyexchange: %v", err)
				return
			}
			k, i, _ := strings.Cut(string(pt), ":")
			key, _ = hex.DecodeString(k)
			iv, _ = hex.DecodeString(i)
			ok("dev/sys/keyexchange", `"xyz"`)
		case strings.HasPrefix(cmd, "jdev/sys/getkey2/"):
			ok("jdev/sys/getkey2", `{"key":"41424344","salt":"`+f.salt+`","hashAlg":"SHA256"}`)
		case strings.HasPrefix(cmd, "jdev/sys/getjwt/"):
			p := strings.Split(cmd, "/")
			if p[3] != userHash("SHA256", "41424344", f.salt, f.user, f.pw) || p[4] != f.user || p[5] != "4" {
				send(0, []byte(`{"LL":{"control":"getjwt","value":"","Code":"401"}}`), true)
				continue
			}
			f.mu.Lock()
			f.logins++
			f.mu.Unlock()
			ok("getjwt", `{"token":"TOK","validUntil":`+strconv.FormatInt(int64(time.Since(lxEpoch).Seconds())+30*86400, 10)+`,"tokenRights":4,"unsecurePass":false,"key":"k"}`)
		case strings.HasPrefix(cmd, "authwithtoken/"):
			p := strings.Split(cmd, "/")
			if p[1] != hmacHex("SHA256", "41424344", "TOK") {
				send(0, []byte(`{"LL":{"control":"authwithtoken","value":"","Code":"401"}}`), true)
				continue
			}
			f.mu.Lock()
			f.tokens++
			f.mu.Unlock()
			ok("authwithtoken", `{"validUntil":`+strconv.FormatInt(int64(time.Since(lxEpoch).Seconds())+30*86400, 10)+`,"tokenRights":4}`)
		case cmd == "data/LoxAPP3.json":
			send(0, []byte(`{"operatingModes":{"0":"Feiertag","3":"Montag","1":"Urlaub"},"controls":{"x":{"name":"Fahrzeug fertig um","type":"AlarmClock","states":{"entryList":"`+f.stateID+`","nextEntry":"`+nextEntryID+`","nextEntryTime":"`+nextTimeID+`"}}}}`), true)
		case cmd == "jdev/sps/enablebinstatusupdate":
			ok("dev/sps/enablebinstatusupdate", `"1"`)
			send(3, textTable(textEvent{"0fffffff-0000-0000-0000000000000000", "egal"},
				textEvent{f.stateID, `{"1":{"name":"Pendeln 30%","isActive":true,"alarmTime":27000,"modes":[3,4,5,6,7]}}`}), false)
			tbl := append(encodeUUID(nextEntryID), binary.LittleEndian.AppendUint64(nil, math.Float64bits(1))...)
			tbl = append(tbl, encodeUUID(nextTimeID)...)
			tbl = binary.LittleEndian.AppendUint64(tbl, math.Float64bits(567761400))
			send(2, tbl, false)
		case cmd == "keepalive":
			send(6, nil, false)
		default:
			f.t.Errorf("unbekannter Befehl %q", cmd)
		}
	}
}

const (
	nextEntryID = "1f6fd9dc-01cf-6e18-ffff0d3f4ab290a1"
	nextTimeID  = "1f6fd9dc-01cf-6e18-ffff0d3f4ab290a2"
)

func TestSessionAgainstFakeMiniserver(t *testing.T) {
	priv, _ := rsa.GenerateKey(rand.Reader, 1024)
	f := &fakeMS{t: t, priv: priv, user: "easeelox", pw: "geheim", salt: "73616c74", stateID: "1f6fd9dc-01cf-6e18-ffff0d3f4ab290a0"}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	p, _ := strconv.Atoi(port)
	tokenFile := filepath.Join(t.TempDir(), "token.json")

	run := func() []AlarmEntry {
		got := make(chan []AlarmEntry, 1)
		var rawText, rawModes string
		next := make(chan string, 4)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go Run(ctx, Options{Host: host, Port: p, User: f.user, Password: f.pw, AlarmName: "Fahrzeug fertig um",
			TokenFile: tokenFile, Entries: func(e []AlarmEntry) { got <- e }, Logf: t.Logf,
			Raw:  func(l, m string) { rawText, rawModes = l, m },
			Next: func(id string, s float64) { next <- fmt.Sprintf("%s %.0f", id, s) }})
		defer func() {
			select {
			case n := <-next:
				if n != "1 567761400" {
					t.Errorf("naechster Eintrag: %q", n)
				}
			case <-time.After(5 * time.Second):
				t.Error("kein naechster Eintrag")
			}
		}()
		select {
		case e := <-got:
			if !strings.Contains(rawText, `"modes":[3,4,5,6,7]`) || rawModes != "0 Feiertag, 1 Urlaub" {
				t.Fatalf("Rohdaten: %q %q", rawText, rawModes)
			}
			return e
		case <-time.After(5 * time.Second):
			t.Fatal("keine Wecker-Eintraege erhalten")
		}
		return nil
	}
	e := run()
	if len(e) != 1 || e[0].Name != "Pendeln 30%" || e[0].TimeS != 27000 {
		t.Fatalf("%+v", e)
	}
	// Zweite Verbindung: gespeichertes Token statt neuer Anmeldung.
	run()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.logins != 1 || f.tokens != 1 {
		t.Fatalf("Anmeldungen %d, Token-Anmeldungen %d", f.logins, f.tokens)
	}
}

func TestWrongPassword(t *testing.T) {
	priv, _ := rsa.GenerateKey(rand.Reader, 1024)
	f := &fakeMS{t: t, priv: priv, user: "easeelox", pw: "geheim", salt: "73616c74", stateID: "1f6fd9dc-01cf-6e18-ffff0d3f4ab290a0"}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	p, _ := strconv.Atoi(port)
	err := session(context.Background(), Options{Host: host, Port: p, User: "easeelox", Password: "falsch", AlarmName: "x",
		Status: func(bool, string) {}, Logf: t.Logf})
	if err == nil || !strings.Contains(err.Error(), "abgelehnt") {
		t.Fatalf("erwartet Anmeldefehler, war %v", err)
	}
}
