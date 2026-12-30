// easeelox: LoxBerry-Dienst fuer die Easee-Wallbox. Verbindung zur Easee-
// Cloud (Login, Token-Refresh, SignalR, REST) stammt aus EaseeMQTT v0.1.12
// (MIT, Sascha Ludwig), Kern/Regelung (internal/core) ist neu.
//
// Umgebungsvariablen (siehe systemd-Unit):
//
//	EASEELOX_CONFIG     config.json (Standard: ./config.json)
//	EASEELOX_STATE      state.json  (Standard: neben config.json)
//	EASEELOX_LIVE       live.json   (Standard: neben config.json)
//	EASEELOX_DECISIONS  decisions.log (Standard: aus)
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"easeelox/internal/config"
	"easeelox/internal/core"
	"easeelox/internal/easee"
	"easeelox/internal/loxberrylog"
	"easeelox/internal/loxone"
)

// version wird beim Bauen per -ldflags gesetzt.
var version = "dev"

// runCrypto bedient "easeelox encrypt|decrypt <config-pfad>". Der Wert kommt
// ueber STDIN, damit ein Passwort nie in der Prozessliste steht. api.cgi ruft
// das auf, damit die Kryptografie nur an einer Stelle lebt.
func runCrypto(mode, cfgPath string) {
	reader := bufio.NewReader(os.Stdin)
	input, _ := reader.ReadString('\n')
	input = strings.TrimRight(input, "\r\n")

	var out string
	var err error
	switch mode {
	case "encrypt":
		out, err = config.Encrypt(cfgPath, input)
	case "decrypt":
		var ok bool
		out, ok = config.Decrypt(cfgPath, input)
		if !ok {
			err = fmt.Errorf("kein gueltiges Chiffrat")
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "easeelox "+mode+": "+err.Error())
		os.Exit(1)
	}
	fmt.Println(out)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	log.SetFlags(log.LstdFlags)

	if len(os.Args) >= 2 && (os.Args[1] == "version" || os.Args[1] == "--version") {
		fmt.Println(version)
		return
	}
	if len(os.Args) >= 2 && os.Args[1] == "defaults" {
		// Startwerte als JSON - Vorlage fuer config.json.default und api.cgi
		b, _ := json.MarshalIndent(config.Defaults(), "", "  ")
		fmt.Println(string(b))
		return
	}
	if len(os.Args) >= 3 && (os.Args[1] == "encrypt" || os.Args[1] == "decrypt") {
		runCrypto(os.Args[1], os.Args[2])
		return
	}

	cfgPath := envOr("EASEELOX_CONFIG", "config.json")
	dir := filepath.Dir(cfgPath)
	paths := core.Paths{
		State:     envOr("EASEELOX_STATE", filepath.Join(dir, "state.json")),
		Live:      envOr("EASEELOX_LIVE", filepath.Join(dir, "live.json")),
		Decisions: os.Getenv("EASEELOX_DECISIONS"),
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		log.Fatalf("Konfiguration konnte nicht geladen werden: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logLevel := loxberrylog.NewWatcher(loxberrylog.FolderFromConfigPath(cfgPath), "")
	logLevel.Start(ctx.Done())

	log.Printf("easeelox %s gestartet (Regler: %s)", version, map[string]string{"off": "aus", "dry": "Trockenlauf, sendet nichts", "live": "aktiv"}[cfg.Control.Mode])

	eng := core.New(cfg, paths)
	defer eng.Close()

	if cfg.MQTT.Host != "" {
		eng.Connect()
	} else {
		log.Printf("Kein MQTT-Broker eingestellt - bitte in der Weboberflaeche konfigurieren")
	}

	if missing := cfg.Missing(); len(missing) > 0 {
		log.Printf("Noch nicht vollstaendig eingerichtet, es fehlt: %s", strings.Join(missing, ", "))
		eng.SetEaseeState("nicht eingerichtet: " + strings.Join(missing, ", "))
	}
	if cfg.Easee.Username != "" && cfg.Easee.Password != "" && cfg.Easee.ChargerID != "" {
		go runEasee(ctx, cfg, eng, logLevel)
	}

	if lx := cfg.Loxone; lx.AlarmEnabled {
		if lx.Host == "" {
			eng.SetAlarmStatus(false, "kein Miniserver eingestellt")
		} else {
			go loxone.Run(ctx, loxone.Options{
				Host: lx.Host, Port: lx.Port, User: lx.Username, Password: lx.Password,
				AlarmName: lx.AlarmName,
				TokenFile: filepath.Join(dir, "loxone_token.json"),
				Status:    eng.SetAlarmStatus,
				Entries:   eng.SetAlarmEntries,
				Raw:       eng.LogAlarmRaw,
				Next:      eng.SetAlarmNext,
				Logf:      log.Printf,
			})
		}
	}

	eng.Run(ctx.Done())
	log.Println("easeelox beendet")
}

// runEasee meldet sich an und haelt die SignalR-Verbindung. Laeuft neben
// MQTT, damit Quellen und Oberflaeche auch ohne Easee-Cloud funktionieren.
func runEasee(ctx context.Context, cfg *config.Config, eng *core.Engine, logLevel *loxberrylog.Watcher) {
	auth := easee.NewAuth(cfg.Easee.Username, cfg.Easee.Password)
	if err := loginWithBackoff(ctx, auth, eng); err != nil {
		return // nur bei Dienstende
	}
	eng.SetEaseeState("angemeldet, verbinde SignalR")
	go auth.RunBackgroundRefresh(ctx)

	// Befehle an die Box: Regler (live) und Phasentest.
	client := easee.NewClient(auth)
	eng.SetControl(&boxControl{client: client, chargerID: cfg.Easee.ChargerID})
	go eng.EnergyHistory(ctx, func(ctx context.Context, from, to time.Time) ([]core.PastSession, error) {
		list, err := client.Sessions(ctx, cfg.Easee.ChargerID, from, to)
		out := make([]core.PastSession, 0, len(list))
		for _, s := range list {
			out = append(out, core.PastSession{End: s.End, KWh: s.KWh})
		}
		return out, err
	})

	hub := easee.NewHub(auth, []string{cfg.Easee.ChargerID}, eng.HandleObservation, logLevel)
	hub.OnState = eng.HandleSignalRState
	if err := hub.Run(ctx); err != nil && ctx.Err() == nil {
		eng.SetEaseeState("SignalR-Fehler: " + err.Error())
		log.Printf("SignalR-Hub beendet: %v", err)
	}
}

// loginWithBackoff versucht den Login mit wachsendem Abstand, statt den
// Dienst neu starten zu lassen: systemd wuerde sonst alle 5 s einen Login
// schicken, und Easee sperrt IPs bei zu vielen Aufrufen. Falsche
// Zugangsdaten: 5 min Abstand. Sonstige Fehler: 30 s bis 10 min.
func loginWithBackoff(ctx context.Context, auth *easee.Auth, eng *core.Engine) error {
	delay := 30 * time.Second
	for {
		err := auth.Login(ctx)
		if err == nil {
			log.Printf("Easee-Login erfolgreich")
			return nil
		}
		wait := delay
		if errors.Is(err, easee.ErrInvalidCredentials) {
			wait = 5 * time.Minute
			eng.SetEaseeState("Zugangsdaten abgelehnt - bitte auf der Seite Konto prüfen")
		} else {
			eng.SetEaseeState("Login fehlgeschlagen, neuer Versuch in " + wait.String())
			delay *= 2
			if delay > 10*time.Minute {
				delay = 10 * time.Minute
			}
		}
		log.Printf("Easee-Login fehlgeschlagen: %v - naechster Versuch in %s", err, wait)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// boxControl schickt Befehle an die Wallbox. Den Stromkreis sucht es beim
// ersten Phasenbefehl und merkt ihn sich.
type boxControl struct {
	client    *easee.Client
	chargerID string
	mu        sync.Mutex
	circuit   *easee.CircuitRef
}

func (b *boxControl) SetChargerCurrent(ctx context.Context, amps float64) error {
	return b.client.SetDynamicCurrent(ctx, b.chargerID, amps)
}

func (b *boxControl) ResumeCharging(ctx context.Context) error {
	return b.client.ResumeCharging(ctx, b.chargerID)
}

func (b *boxControl) StartCharging(ctx context.Context) error {
	return b.client.StartCharging(ctx, b.chargerID)
}

func (b *boxControl) SetCircuitCurrent(ctx context.Context, p1, p2, p3 int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.circuit == nil {
		ref, err := b.client.FindCircuit(ctx, b.chargerID)
		if err != nil {
			return err
		}
		log.Printf("easee: Wallbox haengt an Standort %d, Stromkreis %d", ref.SiteID, ref.CircuitID)
		b.circuit = &ref
	}
	return b.client.SetCircuitDynamicCurrent(ctx, *b.circuit, p1, p2, p3)
}
