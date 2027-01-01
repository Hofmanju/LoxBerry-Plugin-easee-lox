// Package core ist der Kern von Easee-Lox: er sammelt die Werte der Wallbox
// (SignalR-Push) und der Quellen (MQTT), rechnet den Ueberschuss, nimmt die
// Einstellungen von Loxone entgegen und publiziert alles unter
// <prefix>state/... Der Regler (regulator.go) entscheidet im Takt ueber
// Strom und Phasen; im Trockenlauf wird das nur angezeigt und protokolliert.
package core

import (
	"context"
	"fmt"
	"log"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"easeelox/internal/config"
	"easeelox/internal/easee"
	"easeelox/internal/loxone"
)

// Paths: wo der Dienst seine Laufzeitdateien ablegt.
type Paths struct {
	State     string // state.json (Einstellungen von Loxone, ueberlebt Neustart)
	Live      string // live.json (Momentaufnahme fuer die Weboberflaeche)
	Decisions string // decisions.log (Protokoll fuer die Weboberflaeche)
}

type sample struct {
	v   float64
	t   time.Time
	raw string
	err string
}

func (s sample) fresh(now time.Time, maxAge time.Duration) bool {
	return !s.t.IsZero() && s.err == "" && now.Sub(s.t) <= maxAge
}

type rawObs struct {
	Name  string    `json:"name"`
	Value string    `json:"value"`
	Time  time.Time `json:"time"`
}

// sentState: was zuletzt an die Wallbox ging (im Trockenlauf: gegangen waere).
type sentState struct {
	Known   bool      `json:"known"`
	Amps    float64   `json:"amps"`
	Phases  int       `json:"phases"`
	At      time.Time `json:"at"`
	Error   string    `json:"error,omitempty"`
	Pending bool      `json:"pending,omitempty"` // hoeherer Wert wartet auf Sendeabstand
}

// EaseeControl: was der Dienst an die Wallbox schicken kann.
type EaseeControl interface {
	SetChargerCurrent(ctx context.Context, amps float64) error
	SetCircuitCurrent(ctx context.Context, p1, p2, p3 int) error
	StartCharging(ctx context.Context) error
	ResumeCharging(ctx context.Context) error
}

// actions: was ein Reglertakt an die Wallbox schicken will (nur live).
type actions struct {
	current *float64
	circuit *[3]int
	start   bool // Startbefehl
	resume  bool // Fortsetzen-Befehl
}

type Engine struct {
	cfg   *config.Config
	paths Paths

	mu       sync.Mutex
	settings Settings

	// Wallbox
	obs          map[int]rawObs
	easeeState   string  // Login/Verbindung als Text fuer die Oberflaeche
	signalr      string  // connected/disconnected
	boostW       float64 // Hausspeicher-Zuschuss in diesem Takt (0 = aus)
	boostOn      bool
	spielraumW   float64 // aktiver Spielraum ueber der Loxone-Empfehlung
	lastObsTime  time.Time
	opMode       int
	opModeKnown  bool
	plugged      bool // Auto steckt; Offline und Fehler aendern daran nichts
	plugKnown    bool
	powerW       float64
	powerOld     bool // seit der Trennung von Easee keine neue Ladeleistung
	sessionKWh   float64
	totalKWh     float64
	dynCurrent   float64
	maxCurrent   float64
	outputPhase  int
	phaseCurrent [3]float64 // T3, T4, T5 = L1..L3

	// Quellen
	grid, batSoC, batPower, carSoC, loxSurplus, loxRec sample
	batteryFirst                                       bool
	avg                                                *avgWindow
	surplusNow, surplusAvg, batteryShare               float64
	surplusValid                                       bool
	surplusReason                                      string
	// surplusHeld: Messwert fehlt, der letzte Ueberschuss (goodW/goodAt)
	// gilt noch (robust.go).
	surplusHeld bool
	goodW       float64
	goodAt      time.Time

	// Testueberschuss (cmd/test_surplus), nie gespeichert.
	testW     float64
	testUntil time.Time
	testEnded bool // im naechsten Takt pausieren, wenn der echte nicht reicht

	// Warnung "laedt nicht" (state/warning), "" = keine
	warning   string
	warnSince time.Time

	// PV-Anteil der aktuellen Ladung (Naeherung aus Netz-/Batterieleistung)
	sessPVWh, sessTotalWh float64
	// Energie seit dem Anstecken, aus der Ladeleistung gerechnet. Ersatz,
	// solange die Box keinen oder einen zu kleinen Sitzungswert meldet.
	sessOwnWh   float64
	sessionOver bool // Auto war weg: beim naechsten Anstecken neu zaehlen
	// session.json (session.go): zuletzt geschrieben, Zeitpunkt, beim Start
	// uebernommen
	sessSaved    sessionFile
	sessSavedAt  time.Time
	sessRestored bool
	// Ladeenergie je Tag (energy.go)
	energy        energyFile
	energyDirty   bool
	energySavedAt time.Time
	energyStart   time.Time // ab hier ist die eigene Zaehlung lueckenlos bekannt
	energyHist    []energyStep
	// Ladeverlauf 24 h (history.go)
	history     []historyPoint
	histSlot    historySlot
	histChanged bool
	histSavedAt time.Time
	// recGuard: Ueberschuss aus der Empfehlung ist gerade durch Netzbezug
	// oder Akku-Entladung begrenzt (regInput.GuardNow)
	recGuard bool
	lastTick time.Time

	// Regler
	reg *regulator
	// Entscheidungsprotokoll: eigene Sperre, unabhaengig von e.mu.
	logMu    sync.Mutex
	lastTrim time.Time
	// shadow: Trockenlauf der Phasenautomatik (control.phase_auto = dry).
	// Rechnet mit denselben Werten, schaltet aber nichts.
	shadow       *regulator
	shadowTarget Target
	target       Target
	sent         sentState
	control      EaseeControl

	// Box-Werte fuer Phasentest und Anzeige
	phaseMode    int
	circuitDyn   [3]float64  // Observation 111-113
	circuitSeen  [3]bool     // 111-113 schon empfangen
	circuitMem   circuitFile // eigene Umschaltung (circuit.go)
	circuitKnown bool        // circuit.json gelesen oder geschrieben
	dynKnown     bool        // Observation 48 schon empfangen
	signalrSince time.Time   // letzter Wechsel der SignalR-Verbindung

	// Nicht uebernommene Befehle wiederholen, Sendefehler mit Abstand.
	circuitAt                    time.Time // Stromkreis zuletzt gesendet
	currentResend, circuitResend resender
	currentFail, circuitFail     backoff

	reasonNoCurr  int
	outputCurrent float64

	// Regler live: Stromkreis-Phasen (0 = unveraendert), Sitzung hat
	// schon geladen (dann darf nach einer Pause Start gesendet werden).
	circuitPhases  int
	sessionCharged bool
	// sessionReady: Box meldete in dieser Sitzung "dynamischer Strom zu
	// niedrig" (Grund 52) - sie ist freigeschaltet und wartet nur auf
	// unsere Vorgabe. Dann duerfen Start/Fortsetzen auch vor der ersten
	// Ladung gesendet werden (Zielladung nachts).
	sessionReady bool
	lastKick     time.Time
	kicks        int
	waitingSince time.Time // Box wartet auf Start seit

	// Loxone-Wecker (Zielladung): Verbindungszustand und naechstes Ziel.
	alarmConnected bool
	alarmStatus    string
	alarmPlan      alarmPlan
	alarmPlanOK    bool
	alarmEntries   []loxone.AlarmEntry
	alarmNextID    string // naechster Eintrag laut Miniserver
	alarmNextSecs  float64
	alarmNextText  string // zuletzt protokolliert

	forecast livePlan // Prognose der Zielladung (nur Anzeige)

	client          mqtt.Client
	mqttState       string
	published       map[string]string
	lastFullPublish time.Time
	done            chan struct{}
	closeOnce       sync.Once
}

func New(cfg *config.Config, paths Paths) *Engine {
	e := &Engine{
		cfg:          cfg,
		paths:        paths,
		settings:     loadSettings(paths.State, cfg),
		obs:          map[int]rawObs{},
		easeeState:   "nicht gestartet",
		signalr:      "disconnected",
		batteryFirst: true,
		avg:          newAvgWindow(cfg.Control.AverageS / cfg.Control.LoopS),
		reg:          newRegulator(cfg.Control, cfg.Charging),
		shadow:       newRegulator(cfg.Control, cfg.Charging),
		mqttState:    "nicht verbunden",
		alarmStatus:  "aus",
		alarmEntries: loadAlarm(paths.State),
		published:    map[string]string{},
		done:         make(chan struct{}),
	}
	e.circuitMem, e.circuitKnown = loadCircuit(paths.State)
	e.restoreSessionLocked(time.Now())
	e.energy = loadEnergy(paths.State, cfg.Easee.ChargerID, time.Now())
	e.energyStart = time.Now()
	e.history, e.histSavedAt = loadHistory(paths, time.Now()), time.Now()
	e.histChanged = len(e.history) > 0
	if e.sessRestored {
		log.Printf("Diese Ladung nach Neustart uebernommen: %.2f kWh (eigene Rechnung %.2f kWh, PV %.0f von %.0f Wh)",
			e.sessionKWh, e.sessOwnWh/1000, e.sessPVWh, e.sessTotalWh)
	}
	return e
}

func (e *Engine) topic(s string) string { return e.cfg.MQTT.TopicPrefix + s }

// phaseSetting: Phasenvorgabe fuer den Regler. Mit Phasenautomatik live
// entscheidet der Regler selbst (0), sonst gilt set/phases; "automatisch"
// (0) heisst ohne Live-Automatik fest 3 Phasen.
func (e *Engine) phaseSetting() int {
	if e.cfg.Control.PhaseAuto == "live" {
		return 0
	}
	if p := e.settings.Phases; p == 1 || p == 3 {
		return p
	}
	return 3
}

// ── MQTT ────────────────────────────────────────────────────────────────

// Connect baut die MQTT-Verbindung auf (Last Will auf bridge/status) und
// abonniert Einstellungen und Quellen. Kehrt sofort zurueck, paho versucht
// es im Hintergrund weiter, falls der Broker noch nicht erreichbar ist.
func (e *Engine) Connect() {
	statusTopic := e.topic("bridge/status")
	opts := mqtt.NewClientOptions()
	opts.AddBroker(fmt.Sprintf("tcp://%s:%d", e.cfg.MQTT.Host, e.cfg.MQTT.Port))
	opts.SetClientID(e.cfg.MQTT.ClientID)
	if e.cfg.MQTT.Username != "" {
		opts.SetUsername(e.cfg.MQTT.Username)
		opts.SetPassword(e.cfg.MQTT.Password)
	}
	opts.SetWill(statusTopic, "0", 1, true)
	opts.SetAutoReconnect(true)
	opts.SetConnectRetry(true)
	opts.SetConnectRetryInterval(5 * time.Second)
	opts.SetOnConnectHandler(func(c mqtt.Client) {
		log.Printf("mqtt: verbunden (%s:%d)", e.cfg.MQTT.Host, e.cfg.MQTT.Port)
		e.mu.Lock()
		e.mqttState = "verbunden"
		e.published = map[string]string{} // nach Reconnect alles neu senden
		e.mu.Unlock()
		c.Publish(statusTopic, 1, true, "1")
		e.subscribe(c)
		e.publishAll()
		e.publishHeartbeat()
	})
	opts.SetConnectionLostHandler(func(c mqtt.Client, err error) {
		log.Printf("mqtt: Verbindung verloren: %v", err)
		e.mu.Lock()
		e.mqttState = "getrennt: " + err.Error()
		e.mu.Unlock()
	})
	e.client = mqtt.NewClient(opts)
	e.client.Connect() // mit ConnectRetry blockiert das nicht dauerhaft
}

func (e *Engine) subscribe(c mqtt.Client) {
	// Je Topic ein Abo: Zwei Quellen duerfen dasselbe Topic nutzen (z. B. ein
	// JSON mit Netz- und Speicherleistung), paho kennt aber nur einen
	// Empfaenger je Topic.
	handlers := map[string][]mqtt.MessageHandler{}
	var order []string
	sub := func(t string, h mqtt.MessageHandler) {
		if handlers[t] == nil {
			order = append(order, t)
		}
		handlers[t] = append(handlers[t], h)
	}
	defer func() {
		for _, t := range order {
			hs := handlers[t]
			h := func(c mqtt.Client, msg mqtt.Message) {
				for _, f := range hs {
					f(c, msg)
				}
			}
			if tok := c.Subscribe(t, 1, h); tok.WaitTimeout(5*time.Second) && tok.Error() != nil {
				log.Printf("mqtt: Abonnieren von %s fehlgeschlagen: %v", t, tok.Error())
			}
		}
	}()
	sub(e.topic("set/mode"), e.setHandler("mode"))
	sub(e.topic("set/min_current"), e.setHandler("min_current"))
	sub(e.topic("set/manual_current"), e.setHandler("manual_current"))
	sub(e.topic("set/manual_kw"), e.setHandler("manual_kw"))
	sub(e.topic("set/battery_priority"), e.setHandler("battery_priority"))
	sub(e.topic("set/allow"), e.setHandler("allow"))
	sub(e.topic("set/battery_soc_threshold"), e.setHandler("battery_soc_threshold"))
	sub(e.topic("set/battery_boost_w"), e.setHandler("battery_boost_w"))
	sub(e.topic("set/battery_boost_soc"), e.setHandler("battery_boost_soc"))
	sub(e.topic("set/tolerance_w"), e.setHandler("tolerance_w"))
	sub(e.topic("set/phases"), e.setHandler("phases"))
	sub(e.topic("set/target_soc"), e.setHandler("target_soc"))
	sub(e.topic("set/target_time"), e.setHandler("target_time"))
	sub(e.topic("cmd/phasetest"), e.phaseTestHandler)
	sub(e.topic("cmd/test_surplus"), e.testSurplusHandler)

	s := e.cfg.Sources
	if s.SurplusMode == "loxone" {
		sub(e.topic("in/surplus_w"), e.sourceHandler(&e.loxSurplus, config.Source{Factor: 1}))
	} else {
		e.subSource(sub, s.GridPower, "in/grid_w", &e.grid)
	}
	if s.SurplusMode == "recommend" {
		// Empfehlung des Loxone-Energiemanagers fuer die Wallbox in kW.
		sub(e.topic("in/recommend_kw"), e.sourceHandler(&e.loxRec, config.Source{Factor: 1}))
	}
	// Leeres Topic: der Wert kommt von Loxone ueber <prefix>in/...
	e.subSource(sub, s.BatterySoC, "in/battery_soc", &e.batSoC)
	e.subSource(sub, s.BatteryPower, "in/battery_w", &e.batPower)
	switch s.CarSoCMode {
	case "loxone":
		sub(e.topic("in/car_soc"), e.sourceHandler(&e.carSoC, config.Source{Factor: 1}))
	case "topic":
		if s.CarSoC.Enabled() {
			sub(s.CarSoC.Topic, e.sourceHandler(&e.carSoC, s.CarSoC))
		}
	}
}

// subSource abonniert das eingestellte Topic oder, wenn keins eingetragen
// ist, den Loxone-Eingang <prefix><loxIn> (Wert direkt, Faktor 1).
func (e *Engine) subSource(sub func(string, mqtt.MessageHandler), src config.Source, loxIn string, dst *sample) {
	if src.Enabled() {
		sub(src.Topic, e.sourceHandler(dst, src))
		return
	}
	sub(e.topic(loxIn), e.sourceHandler(dst, config.Source{Factor: 1}))
}

// sourceTopic liefert das tatsaechlich genutzte Topic einer Quelle.
func (e *Engine) sourceTopic(src config.Source, loxIn string) string {
	if src.Enabled() {
		return src.Topic
	}
	return e.topic(loxIn)
}

func (e *Engine) sourceHandler(dst *sample, src config.Source) mqtt.MessageHandler {
	return func(_ mqtt.Client, msg mqtt.Message) {
		raw := string(msg.Payload())
		if len(raw) > 200 {
			raw = raw[:200] + "…"
		}
		v, err := parseSource(src, msg.Payload())
		e.mu.Lock()
		defer e.mu.Unlock()
		dst.raw = raw
		dst.t = time.Now()
		if err != nil {
			if dst.err == "" {
				log.Printf("quelle %s: %v", msg.Topic(), err)
			}
			dst.err = err.Error()
			return
		}
		dst.err = ""
		dst.v = v
	}
}

// setHandler verarbeitet <prefix>set/<name>. Gueltige Werte werden
// uebernommen, in state.json gespeichert und protokolliert.
func (e *Engine) setHandler(name string) mqtt.MessageHandler {
	return func(_ mqtt.Client, msg mqtt.Message) {
		payload := strings.TrimSpace(string(msg.Payload()))
		if name == "target_time" {
			// "07:30" oder Stunden als Zahl (7,5) aus einem Loxone-Regler
			if m, ok := parseClock(payload); ok {
				payload = strconv.Itoa(m)
			} else {
				log.Printf("set/%s: %q ist keine Uhrzeit", name, payload)
				return
			}
		}
		f, err := parseNumber(payload)
		if err != nil {
			log.Printf("set/%s: %q ist keine Zahl", name, payload)
			return
		}
		v := int(math.Round(f))
		e.mu.Lock()
		old := e.settings
		s := e.settings
		ch := e.cfg.Charging
		var problem string
		switch name {
		case "mode":
			// Der Loxone-Wallbox-Baustein meldet den manuellen Modus
			// am Ausgang "Modus" als 99, nicht als 4.
			if v == 99 {
				v = config.ModeManual
			}
			if config.ValidMode(v) {
				s.Mode = v
			} else {
				problem = "Modus muss 1-5 oder 99 sein"
			}
		case "min_current":
			if v >= ch.MinCurrent && v <= ch.MaxCurrent3P {
				s.MinCurrent = v
			} else {
				problem = fmt.Sprintf("erlaubt %d-%d A", ch.MinCurrent, ch.MaxCurrent3P)
			}
		case "manual_current":
			// 0 = Pause im Modus Manuell.
			if v == 0 || (v >= ch.MinCurrent && v <= ch.MaxCurrent3P) {
				s.ManualCurrent = float64(v)
			} else {
				problem = fmt.Sprintf("erlaubt %d-%d A", ch.MinCurrent, ch.MaxCurrent3P)
			}
		case "manual_kw":
			// Leistung aus dem Loxone-Wallbox-Baustein (kW) in Ampere
			// umrechnen, mit der eingestellten Phasenzahl (automatisch = 3).
			p := s.Phases
			if p != 1 {
				p = 3
			}
			// Feste Vorgabe: auf ganze A gerundet. Test 14.12.: Easee nimmt
			// 7.5 A ohne Fehler an, setzt die Box aber auf 8 A (Observation 48)
			// - die Box kennt nur ganze Ampere.
			a := math.Round(f * 1000 / float64(ch.Voltage*p))
			if f > 0 && a < float64(ch.MinCurrent) {
				a = float64(ch.MinCurrent)
			}
			if f <= 0.05 && f > -0.05 {
				// 0 kW aus Loxone = Laden unterbrechen.
				s.ManualCurrent = 0
			} else if a >= float64(ch.MinCurrent) && a <= 32 {
				if p == 1 && a > float64(ch.MaxCurrent1P) {
					a = float64(ch.MaxCurrent1P)
				} else if p == 3 && a > float64(ch.MaxCurrent3P) {
					a = float64(ch.MaxCurrent3P)
				}
				s.ManualCurrent = a
			} else {
				problem = "Leistung außerhalb des Bereichs"
			}
		case "battery_priority":
			s.BatteryPriority = v != 0
		case "allow":
			// Test 17.12.: der Baustein nimmt "Laden erlaubt" ohne Auto
			// nach 2 s selbst wieder auf 0. Nur mit angestecktem Auto
			// auswerten; beim Anstecken wird der Stopp aufgehoben.
			if v == 0 && !e.plugged {
				problem = "ohne angestecktes Fahrzeug ignoriert"
			} else {
				s.Stopped = v == 0
			}
		case "tolerance_w":
			if v >= 0 && v <= 2000 {
				s.ToleranceW = v
			} else {
				problem = "erlaubt 0-2000 W"
			}
		case "battery_boost_soc":
			if v >= 50 && v <= 100 {
				s.BatteryBoostSoC = v
			} else {
				problem = "erlaubt 50-100 %"
			}
		case "battery_boost_w":
			if v >= 0 && v <= 3000 {
				s.BatteryBoostW = v
			} else {
				problem = "erlaubt 0-3000 W"
			}
		case "battery_soc_threshold":
			if v >= 80 && v <= 100 {
				s.BatterySoCThreshold = v
			} else {
				problem = "erlaubt 80-100 %"
			}
		case "phases":
			if v == 0 || v == 1 || v == 3 {
				s.Phases = v
			} else {
				problem = "erlaubt 0, 1 oder 3"
			}
		case "target_soc":
			if v >= 10 && v <= 100 {
				s.TargetSoC = v
			} else {
				problem = "erlaubt 10-100 %"
			}
		case "target_time":
			s.TargetMin = v
		}
		if problem != "" {
			e.mu.Unlock()
			log.Printf("set/%s = %q verworfen: %s", name, payload, problem)
			return
		}
		e.settings = s
		changed := s != old
		e.mu.Unlock()
		if !changed {
			return
		}
		if err := saveSettings(e.paths.State, s); err != nil {
			log.Printf("state.json konnte nicht gespeichert werden: %v", err)
		}
		e.decision(settingText(name, old, s))
		e.publishAll()
		e.writeLive(time.Now())
	}
}

func settingText(name string, o, n Settings) string {
	switch name {
	case "mode":
		return fmt.Sprintf("Modus %s → %s", config.ModeNames[o.Mode], config.ModeNames[n.Mode])
	case "min_current":
		return fmt.Sprintf("Mindeststrom %d → %d A", o.MinCurrent, n.MinCurrent)
	case "manual_current", "manual_kw":
		if n.ManualCurrent == 0 {
			return fmt.Sprintf("Strom Manuell %s → 0 A (Pause)", fmtA(o.ManualCurrent))
		}
		return fmt.Sprintf("Strom Manuell %s → %s A", fmtA(o.ManualCurrent), fmtA(n.ManualCurrent))
	case "battery_priority":
		return fmt.Sprintf("Hausspeicher-Vorrang %s", onOff(n.BatteryPriority))
	case "allow":
		if n.Stopped {
			return "Loxone: Laden nicht erlaubt (Stopp) → Pause"
		}
		return "Loxone: Laden wieder erlaubt"
	case "tolerance_w":
		return fmt.Sprintf("Spielraum %d → %d W", o.ToleranceW, n.ToleranceW)
	case "battery_boost_w":
		return fmt.Sprintf("Hausspeicher-Zuschuss %d → %d W", o.BatteryBoostW, n.BatteryBoostW)
	case "battery_boost_soc":
		return fmt.Sprintf("Hausspeicher-Zuschuss ab %d → %d %%", o.BatteryBoostSoC, n.BatteryBoostSoC)
	case "battery_soc_threshold":
		return fmt.Sprintf("SoC-Schwelle Hausspeicher %d → %d %%", o.BatterySoCThreshold, n.BatterySoCThreshold)
	case "phases":
		return fmt.Sprintf("Phasen %s → %s", phasesText(o.Phases), phasesText(n.Phases))
	case "target_soc":
		return fmt.Sprintf("Zielladung: Ziel %d → %d %%", o.TargetSoC, n.TargetSoC)
	case "target_time":
		return fmt.Sprintf("Zielladung: Uhrzeit %s → %s", clockText(o.TargetMin), clockText(n.TargetMin))
	}
	return name
}

func targetLabel(soc, min int) string {
	if soc >= 100 {
		return "Ziel Max " + clockText(min)
	}
	return fmt.Sprintf("Ziel%3d%% %s", soc, clockText(min))
}

// whenText: "07:30" (heute), "morgen 07:30" oder "Mo 07:30".
func whenText(now, at time.Time) string {
	y, m, d := now.Date()
	ay, am, ad := at.Date()
	switch {
	case y == ay && m == am && d == ad:
		return at.Format("15:04")
	case time.Date(y, m, d+1, 0, 0, 0, 0, now.Location()).Equal(time.Date(ay, am, ad, 0, 0, 0, 0, now.Location())):
		return "morgen " + at.Format("15:04")
	}
	return weekdayDE[at.Weekday()] + " " + at.Format("15:04")
}

// alarmActiveLocked: Ziel und Uhrzeit kommen aus dem Loxone-Wecker (Wecker
// eingeschaltet und mindestens einmal gelesen).
func (e *Engine) alarmActiveLocked() bool {
	return e.cfg.Loxone.AlarmEnabled && e.alarmEntries != nil
}

// SetAlarmEntries: neue Eintraege des Loxone-Weckers.
func (e *Engine) SetAlarmEntries(entries []loxone.AlarmEntry) {
	e.setAlarmEntries(time.Now(), entries)
}

// SetAlarmNext: naechster Eintrag laut Miniserver (nextEntry, nextEntryTime).
func (e *Engine) SetAlarmNext(id string, secs float64) {
	e.mu.Lock()
	e.alarmNextID, e.alarmNextSecs = id, secs
	e.mu.Unlock()
}

// alarmNextLocked wertet die Meldung aus. Der Text ist fuers Protokoll.
func (e *Engine) alarmNextLocked(now time.Time) (*alarmNext, string) {
	if e.alarmNextID == "" {
		return nil, ""
	}
	if e.alarmNextSecs <= 0 {
		return nil, "keine"
	}
	n, ok := resolveNext(e.alarmEntries, e.alarmNextID, e.alarmNextSecs, now.Location())
	if !ok {
		return nil, fmt.Sprintf("nicht auswertbar (Eintrag %s, Wert %.0f)", e.alarmNextID, e.alarmNextSecs)
	}
	return &n, fmt.Sprintf("%s, %s (%s)", n.At.Format("02.01. 15:04"), strings.TrimSpace(n.Entry.Name), daysText(n.Entry))
}

// LogAlarmRaw protokolliert, was der Miniserver geschickt hat.
func (e *Engine) LogAlarmRaw(entryList, modes string) {
	if r := []rune(entryList); len(r) > 3000 {
		entryList = string(r[:3000]) + " …"
	}
	if modes != "" {
		modes = " (Betriebsmodi: " + modes + ")"
	}
	e.decision("Loxone-Wecker, Rohdaten: " + strings.Join(strings.Fields(entryList), " ") + modes)
}

func (e *Engine) setAlarmEntries(now time.Time, entries []loxone.AlarmEntry) {
	e.mu.Lock()
	entries = fixOnce(now, e.alarmEntries, entries)
	changed := !sameEntries(e.alarmEntries, entries)
	e.alarmEntries = entries
	if changed {
		_ = saveAlarm(e.paths.State, entries)
	}
	e.mu.Unlock()
	if changed {
		e.decision("Loxone-Wecker: " + entriesText(entries))
	}
}

// SetAlarmStatus: Verbindung zum Miniserver (fuer Oberflaeche und Protokoll).
func (e *Engine) SetAlarmStatus(connected bool, text string) {
	e.mu.Lock()
	changed := e.alarmConnected != connected
	e.alarmConnected, e.alarmStatus = connected, text
	e.mu.Unlock()
	if changed {
		e.decision("Loxone-Wecker: " + text)
	}
}

func sameEntries(a, b []loxone.AlarmEntry) bool {
	if (a == nil) != (b == nil) || len(a) != len(b) {
		return false
	}
	return entriesText(a) == entriesText(b)
}

// entriesText: "Pendeln 30% 07:30 Mo-Fr (aktiv); ..." sortiert.
func entriesText(entries []loxone.AlarmEntry) string {
	if len(entries) == 0 {
		return "keine Einträge"
	}
	parts := make([]string, 0, len(entries))
	for _, en := range entries {
		state := "aus"
		if en.Active {
			state = "aktiv"
		}
		parts = append(parts, fmt.Sprintf("%s %s %s (%s)", strings.TrimSpace(en.Name), clockText(en.TimeS/60), daysText(en), state))
	}
	sort.Strings(parts)
	return strings.Join(parts, "; ")
}

// daysText: wann der Eintrag gilt ("Mo-Fr", "täglich", "einmalig 30.12.").
func daysText(en loxone.AlarmEntry) string {
	switch {
	case isOnce(en) && en.OnceAt > 0:
		return "einmalig " + time.Unix(en.OnceAt, 0).Format("02.01.")
	case isOnce(en):
		return "einmalig"
	case len(en.Modes) == 0:
		return "täglich"
	}
	return modesText(en.Modes)
}

// modesText: Wochentage und Betriebsarten als Text (Mo-Fr, Mo,Mi, Freier Tag).
func modesText(modes []int) string {
	var days [7]bool
	for _, m := range modes {
		if m >= 3 && m <= 9 {
			days[m-3] = true
		}
	}
	names := [7]string{"Mo", "Di", "Mi", "Do", "Fr", "Sa", "So"}
	var parts []string
	for i := 0; i < 7; {
		if !days[i] {
			i++
			continue
		}
		j := i
		for j+1 < 7 && days[j+1] {
			j++
		}
		switch {
		case j == i:
			parts = append(parts, names[i])
		case j == i+1:
			parts = append(parts, names[i], names[j])
		default:
			parts = append(parts, names[i]+"-"+names[j])
		}
		i = j + 1
	}
	for _, m := range modes {
		switch {
		case m == 0:
			parts = append(parts, "Feiertag")
		case m == 1:
			parts = append(parts, "Urlaub")
		case m == 2:
			parts = append(parts, "Freier Tag")
		case m < 0 || m > 9:
			parts = append(parts, "Betriebsart "+strconv.Itoa(m))
		}
	}
	return strings.Join(parts, ",")
}

func clockText(min int) string { return fmt.Sprintf("%02d:%02d", min/60, min%60) }

// parseClock liest "7:30", "07:30" oder Stunden als Zahl ("7,5", "7.5").
// Ergebnis: Minuten nach Mitternacht (0-1439).
func parseClock(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if h, m, ok := strings.Cut(s, ":"); ok {
		hh, err1 := strconv.Atoi(strings.TrimSpace(h))
		mm, err2 := strconv.Atoi(strings.TrimSpace(m))
		if err1 != nil || err2 != nil || hh < 0 || hh > 24 || mm < 0 || mm > 59 {
			return 0, false
		}
		return (hh*60 + mm) % (24 * 60), true
	}
	f, err := parseNumber(s)
	if err != nil || f < 0 || f > 24 {
		return 0, false
	}
	return int(math.Round(f*60)) % (24 * 60), true
}

func onOff(b bool) string {
	if b {
		return "an"
	}
	return "aus"
}

func phasesText(p int) string {
	if p == 0 {
		return "automatisch"
	}
	return fmt.Sprintf("fest %d", p)
}

// decisionKeep: so lange bleibt das Entscheidungsprotokoll erhalten. Es
// liegt im Datenordner des Plugins und ueberlebt so einen Neustart.
const decisionKeep = 14 * 24 * time.Hour

// decision schreibt eine Zeile ins Entscheidungsprotokoll (Seite Protokoll)
// und ins Dienst-Log.
func (e *Engine) decision(text string) {
	log.Printf("protokoll: %s", text)
	if e.paths.Decisions == "" {
		return
	}
	now := time.Now()
	e.logMu.Lock()
	defer e.logMu.Unlock()
	if now.Sub(e.lastTrim) > time.Hour {
		e.lastTrim = now
		trimDecisions(e.paths.Decisions, now.Add(-decisionKeep))
	}
	f, err := os.OpenFile(e.paths.Decisions, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", now.Format("2006-01-02 15:04:05"), text)
}

// trimDecisions entfernt Zeilen, die aelter als cutoff sind. Zeilen ohne
// lesbares Datum bleiben stehen.
func trimDecisions(path string, cutoff time.Time) {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return
	}
	lines := strings.SplitAfter(string(data), "\n")
	keep := 0
	for keep < len(lines) {
		l := lines[keep]
		if len(l) < 19 {
			break
		}
		t, err := time.ParseInLocation("2006-01-02 15:04:05", l[:19], time.Local)
		if err != nil || !t.Before(cutoff) {
			break
		}
		keep++
	}
	if keep == 0 {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, []byte(strings.Join(lines[keep:], "")), 0o644) == nil {
		_ = os.Rename(tmp, path)
	}
}

// ── Easee ───────────────────────────────────────────────────────────────

// SetEaseeState meldet den Zustand von Login/Verbindung fuer die Oberflaeche.
func (e *Engine) SetEaseeState(s string) {
	e.mu.Lock()
	e.easeeState = s
	e.mu.Unlock()
}

// HandleSignalRState wird bei jedem Wechsel der SignalR-Verbindung gerufen.
func (e *Engine) HandleSignalRState(connected bool) {
	st := "disconnected"
	if connected {
		st = "connected"
	}
	e.mu.Lock()
	changed := e.signalr != st
	e.signalr = st
	if changed {
		e.signalrSince = time.Now()
		if !connected {
			e.powerOld = true
		}
	}
	if connected {
		e.easeeState = "verbunden"
	}
	e.mu.Unlock()
	if changed {
		log.Printf("easee: SignalR %s", st)
		e.publish("bridge/signalr", st)
	}
}

// HandleObservation nimmt einen SignalR-Wert der Wallbox entgegen.
func (e *Engine) HandleObservation(o easee.Observation) {
	if e.cfg.Easee.ChargerID != "" && o.ChargerID != "" && !strings.EqualFold(o.ChargerID, e.cfg.Easee.ChargerID) {
		return
	}
	name, ok := observationNames[o.ID]
	if !ok {
		name = "id_" + strconv.Itoa(o.ID)
	}
	f, numErr := parseNumber(o.Value)
	e.mu.Lock()
	e.lastObsTime = o.Timestamp
	if !sensitiveObservations[o.ID] {
		e.obs[o.ID] = rawObs{Name: name, Value: o.Value, Time: o.Timestamp}
	}
	var event string
	if numErr == nil {
		switch o.ID {
		case obsOpMode:
			e.opMode, e.opModeKnown = int(f), true
			// Nur Status 1 heisst abgesteckt. Offline (0) und Fehler (5)
			// sagen nichts ueber das Kabel, es gilt der letzte Stand.
			if in := carConnected(e.opMode); in || e.opMode == 1 {
				if e.plugKnown && in != e.plugged {
					event = "Fahrzeug abgesteckt"
					if in {
						event = "Fahrzeug angesteckt"
						if e.settings.Stopped {
							e.settings.Stopped = false
							_ = saveSettings(e.paths.State, e.settings)
							event += ", Loxone-Stopp aufgehoben (neue Sitzung)"
						}
					}
				}
				e.plugged, e.plugKnown = in, true
			}
			// Neue Ladung beginnt mit dem Anstecken. "Offline" (0) zaehlt
			// nicht als abgesteckt.
			if e.opMode == 1 {
				e.sessionOver = true
			} else if e.sessionOver && carConnected(e.opMode) {
				e.sessionOver = false
				e.sessionKWh, e.sessOwnWh, e.sessPVWh, e.sessTotalWh = 0, 0, 0, 0
			}
		case obsTotalPowerKW:
			e.powerW, e.powerOld = f*1000, false
		case obsSessionKWh:
			// Easee schickt zwischendurch 0 (evcc ignoriert das ebenso) und
			// zaehlt nach einer Pause evtl. neu. Zurueckgesetzt wird nur
			// beim Anstecken, siehe obsOpMode.
			e.sessionKWh = math.Max(e.sessionKWh, f)
		case obsLifetimeKWh:
			e.totalKWh = f
			e.energyMeterLocked(time.Now(), o.Measured, f)
		case obsDynamicCurrent:
			e.dynCurrent, e.dynKnown = f, true
		case obsMaxCurrent:
			e.maxCurrent = f
		case obsOutputPhase:
			e.outputPhase = int(f)
		case obsPhaseMode:
			e.phaseMode = int(f)
		case obsDynCircuitP1:
			e.circuitDyn[0], e.circuitSeen[0] = f, true
		case obsDynCircuitP2:
			e.circuitDyn[1], e.circuitSeen[1] = f, true
		case obsDynCircuitP3:
			e.circuitDyn[2], e.circuitSeen[2] = f, true
		case obsReasonNoCurrent:
			e.reasonNoCurr = int(f)
		case obsOutputCurrent:
			e.outputCurrent = f
		case obsCurrentT3:
			e.phaseCurrent[0] = f
		case obsCurrentT4:
			e.phaseCurrent[1] = f
		case obsCurrentT5:
			e.phaseCurrent[2] = f
		}
	}
	publishRaw := e.cfg.MQTT.PublishRaw && !sensitiveObservations[o.ID]
	e.mu.Unlock()

	if event != "" {
		e.decision(event)
	}
	if publishRaw {
		e.publish("raw/"+name, o.Value)
	}
	switch o.ID {
	case obsOpMode, obsTotalPowerKW, obsSessionKWh, obsLifetimeKWh, obsDynamicCurrent, obsOutputPhase,
		obsDynCircuitP1, obsDynCircuitP2, obsDynCircuitP3, obsCurrentT3, obsCurrentT4, obsCurrentT5, obsPhaseMode:
		e.publishAll()
	}
}

// ── Takt ────────────────────────────────────────────────────────────────

// Run rechnet im Reglertakt den Ueberschuss, publiziert die Statuswerte und
// schreibt live.json, bis done geschlossen wird.
func (e *Engine) Run(stop <-chan struct{}) {
	loop := time.NewTicker(time.Duration(e.cfg.Control.LoopS) * time.Second)
	hb := time.NewTicker(60 * time.Second)
	defer loop.Stop()
	defer hb.Stop()
	e.tick(time.Now())
	for {
		select {
		case <-stop:
			return
		case <-e.done:
			return
		case now := <-loop.C:
			e.tick(now)
		case <-hb.C:
			e.publishHeartbeat()
		}
	}
}

func (e *Engine) tick(now time.Time) {
	e.mu.Lock()
	boxW := e.boxPowerLocked()
	stale := time.Duration(e.cfg.Sources.StaleAfterS) * time.Second
	in := SurplusInput{
		WallboxW: boxW,
		ReserveW: float64(e.cfg.Charging.ReserveW),
	}
	if e.batPower.fresh(now, socStale(stale)) {
		in.BatteryW, in.BatteryValid = e.batPower.v, true
	}
	if e.batSoC.fresh(now, socStale(stale)) {
		in.BatterySoC, in.SoCValid = e.batSoC.v, true
	}
	pol := BatteryPolicy{
		Priority:   e.settings.BatteryPriority,
		Threshold:  float64(e.settings.BatterySoCThreshold),
		Hysteresis: float64(e.cfg.Charging.BatteryHysteresis),
	}
	prevFirst := e.batteryFirst
	e.batteryFirst = batteryFirst(pol, in.BatterySoC, in.SoCValid, e.batteryFirst)
	firstChanged := prevFirst != e.batteryFirst
	// Hausspeicher-Zuschuss: eigene Schwelle, gleiche Hysterese wie der Vorrang.
	// Ohne gueltigen SoC nie.
	if !in.SoCValid || e.settings.BatteryBoostW <= 0 {
		e.boostOn = false
	} else if e.boostOn {
		e.boostOn = in.BatterySoC >= float64(e.settings.BatteryBoostSoC)-pol.Hysteresis
	} else {
		e.boostOn = in.BatterySoC >= float64(e.settings.BatteryBoostSoC)
	}
	e.boostW = 0
	if e.boostOn {
		e.boostW = float64(e.settings.BatteryBoostW)
	}
	in.BoostW = e.boostW

	e.surplusReason, e.surplusHeld = "", false
	e.spielraumW = 0
	switch {
	case e.cfg.Sources.SurplusMode == "recommend":
		// Loxone-Empfehlung + Spielraum. Batterievorrang macht Loxone,
		// ab der Zuschuss-Schwelle gilt der erhoehte Spielraum.
		e.batteryFirst, firstChanged = false, false
		spiel := float64(e.settings.ToleranceW)
		if e.boostOn {
			spiel = e.boostW
		}
		e.spielraumW = spiel
		in.BoostW = 0
		e.recGuard = false
		// Loxone sendet die Empfehlung nur bei Aenderung (retained). Mit
		// aktueller Netzmessung greift die Sicherung unten, dann gilt der
		// letzte Wert unbegrenzt; ohne Netzmessung nur, solange er frisch ist.
		gridOK := e.grid.fresh(now, stale)
		if e.loxRec.t.IsZero() || e.loxRec.err != "" {
			e.surplusValid, e.surplusReason = false, "noch keine Empfehlung von Loxone (in/recommend_kw)"
			break
		}
		avail := e.loxRec.v*1000 + spiel
		e.batteryShare = 0
		if !gridOK && e.holdSurplusLocked(now, e.grid, stale, avail) {
			e.surplusReason = "Netzleistung ohne aktuellen Wert"
			e.boostW = 0
			break
		}
		recAge := stale
		if e.grid.t.IsZero() && recAge < recommendHold {
			recAge = recommendHold // gar keine Netzquelle
		}
		if !gridOK && !e.loxRec.fresh(now, recAge) {
			e.surplusValid, e.surplusReason = false, "Empfehlung veraltet und keine aktuelle Netzleistung"
			break
		}
		if gridOK {
			// Sicherung: Netzbezug plus Akku-Entladung duerfen den
			// Spielraum nicht uebersteigen, sonst sofort absenken.
			in.GridW, in.ReserveW = e.grid.v, 0
			own, share := Surplus(in, false)
			e.batteryShare = share
			if own+spiel < avail {
				avail = own + spiel
				// Sofort absenken nur bei echtem Bezug (Netz plus Akku-
				// Entladung) ueber dem Spielraum; sonst wartet der Regler
				// recDownHold wie bei einer kleineren Empfehlung.
				imp := math.Max(e.grid.v, 0)
				if in.BatteryValid && in.BatteryW < 0 {
					imp -= in.BatteryW
				}
				e.recGuard = imp > spiel
			}
		}
		e.surplusNow, e.surplusValid = avail, true
		e.boostW = 0
	case e.cfg.Sources.SurplusMode == "loxone":
		if e.loxSurplus.fresh(now, stale) {
			e.surplusNow, e.batteryShare, e.surplusValid = e.loxSurplus.v, 0, true
		} else {
			e.surplusReason = "kein aktueller Wert auf in/surplus_w"
			e.surplusValid = e.holdSurplusLocked(now, e.loxSurplus, stale, math.Inf(1))
		}
	case e.grid.t.IsZero():
		e.surplusValid, e.surplusReason = false, "noch keine Netzleistung auf "+e.sourceTopic(e.cfg.Sources.GridPower, "in/grid_w")
	case !e.grid.fresh(now, stale):
		e.surplusReason = "Netzleistung ohne aktuellen Wert"
		e.surplusValid = e.holdSurplusLocked(now, e.grid, stale, math.Inf(1))
	default:
		in.GridW = e.grid.v
		e.surplusNow, e.batteryShare = Surplus(in, e.batteryFirst)
		e.surplusValid = true
	}
	if e.surplusValid && !e.surplusHeld {
		e.goodW, e.goodAt = e.surplusNow, now
	}
	testEvent := e.applyTestLocked(now)
	if e.surplusValid {
		e.avg.add(e.surplusNow)
		e.surplusAvg, _ = e.avg.mean()
	} else {
		e.avg.reset()
	}

	if dtH := now.Sub(e.lastTick).Hours(); !e.lastTick.IsZero() && e.signalr == "connected" && dtH > 0 && dtH < 0.1 {
		e.sessOwnWh += boxW * dtH
		e.energyTickLocked(now, boxW*dtH/1000)
		e.historyTickLocked(now, boxW, dtH*3600, e.phasesLocked())
	}
	// PV-Anteil: was die Wallbox zieht, minus Netzbezug und Batterie-
	// Entladung, ist PV. Naeherung, solange keine eigenen Messwerte vorliegen.
	if !e.lastTick.IsZero() && boxW > 50 && e.grid.fresh(now, stale) {
		dtH := now.Sub(e.lastTick).Hours()
		if dtH > 0 && dtH < 0.1 {
			pv := boxW - math.Max(e.grid.v, 0)
			if in.BatteryValid && in.BatteryW < 0 {
				pv += in.BatteryW
			}
			pv = math.Max(0, math.Min(pv, boxW))
			e.sessPVWh += pv * dtH
			e.sessTotalWh += boxW * dtH
		}
	}
	e.lastTick = now
	e.saveSessionLocked(now, false)
	first := e.batteryFirst
	events, act := e.regulateLocked(now)
	e.testEnded = false
	warnEvent := e.warnLocked(now)
	e.mu.Unlock()

	if testEvent != "" {
		e.decision(testEvent)
	}

	if firstChanged {
		if first {
			e.decision("Hausspeicher-Vorrang aktiv: Hausspeicher lädt zuerst")
		} else {
			e.decision("Hausspeicher-Vorrang aufgehoben: Wallbox darf die Hausspeicher-Ladeleistung nutzen")
		}
	}
	prefix := ""
	if e.cfg.Control.Mode == "dry" {
		prefix = "Trockenlauf: "
	}
	for _, ev := range events {
		e.decision(prefix + ev)
	}
	if warnEvent != "" {
		e.decision(warnEvent)
	}
	e.execute(now, act)
	e.publishAll()
	e.writeLive(now)
	e.writeHistory(now, false)
}

// SetControl setzt die Verbindung, ueber die Befehle an die Wallbox gehen
// (Regler im Live-Betrieb und Phasentest).
func (e *Engine) SetControl(c EaseeControl) {
	e.mu.Lock()
	e.control = c
	e.currentFail, e.circuitFail = backoff{}, backoff{}
	e.mu.Unlock()
}

// canSwitchLocked: Phasenwechsel ueber die Stromkreis-Grenzen; live nur, wenn
// die Box auf "automatisch" steht (Phasentest 13.12. bestanden).
func (e *Engine) canSwitchLocked() bool {
	return e.cfg.Control.Mode == "dry" ||
		(e.cfg.Control.Mode == "live" && e.cfg.Control.PhaseSwitchMethod == "circuit" && e.phaseMode == 2)
}

// regulateLocked rechnet den Regler und entscheidet, was an die Wallbox
// geht. Rueckgabe: Protokollzeilen und die Befehle (nur live gefuellt).
func (e *Engine) regulateLocked(now time.Time) ([]string, actions) {
	var act actions
	mode := e.cfg.Control.Mode
	if mode == "off" {
		e.target = Target{Reason: "Regler aus"}
		e.forecast = livePlan{State: planOff}
		return nil, act
	}
	live := mode == "live"
	verb := "würde senden"
	if live {
		verb = "sende"
	}
	connected := e.opModeKnown && carConnected(e.opMode)
	boxCharging := e.opModeKnown && e.opMode == 3
	canSwitch := e.canSwitchLocked()
	in := regInput{
		Now:          now,
		Mode:         e.settings.Mode,
		MinCurrent:   e.settings.MinCurrent,
		Manual:       e.settings.ManualCurrent,
		PhaseSetting: e.phaseSetting(),
		Stopped:      e.settings.Stopped,
		CarConnected: connected,
		SurplusValid: e.surplusValid,
		SurplusHeld:  e.surplusHeld,
		SurplusWhy:   e.surplusReason,
		TestSurplus:  e.testW > 0,
		TestEnded:    e.testEnded,
		ManualPhases: e.settings.Phases,
		Surplus:      e.surplusAvg,
		SurplusNow:   e.surplusNow,
		BoostW:       e.boostW,
		Recommend:    e.cfg.Sources.SurplusMode == "recommend" && e.testW <= 0,
		GuardNow:     e.recGuard,
		BoxPhases:    e.phasesLocked(),
		BoxMaxA:      int(e.maxCurrent),
		BoxCharging:  boxCharging,
		CanSwitch:    canSwitch,
		TargetSoC:    e.settings.TargetSoC,
		TargetMin:    e.settings.TargetMin,
		CarSoC:       e.carSoC.v,
		CarSoCValid:  !e.carSoC.t.IsZero() && e.carSoC.err == "",
	}
	alarmEvent := ""
	if e.alarmActiveLocked() {
		next, text := e.alarmNextLocked(now)
		if text != e.alarmNextText {
			e.alarmNextText = text
			alarmEvent = "Loxone-Wecker: nächste Weckzeit laut Miniserver: " + text
		}
		in.Targets = alarmTargets(now, e.alarmEntries, e.cfg.Charging.DefaultTargetSoC, next)
		in.TargetNone = len(in.Targets) == 0
	}
	old := e.target
	t, events := e.reg.step(in)
	if alarmEvent != "" {
		events = append([]string{alarmEvent}, events...)
	}
	if e.alarmPlanOK = len(in.Targets) > 0; e.alarmPlanOK {
		e.alarmPlan, _ = e.reg.pickTarget(in) // fuer die Anzeige, in jedem Modus
	}
	e.forecast = e.reg.forecast(in)
	e.target = t
	if e.cfg.Control.PhaseAuto == "dry" {
		// Was wuerde die Automatik tun? Nur protokollieren.
		sin := in
		sin.PhaseSetting = 0
		sin.CanSwitch = mode == "dry" || (e.cfg.Control.PhaseSwitchMethod == "circuit" && e.phaseMode == 2)
		st, sev := e.shadow.step(sin)
		prev := e.shadowTarget
		e.shadowTarget = st
		for _, ev := range sev {
			if strings.HasPrefix(ev, "Phasenwechsel") {
				events = append(events, "Trockenlauf Phasenautomatik: würde "+ev+fmt.Sprintf(" (dann %s A)", fmtA(st.Current)))
			}
		}
		if (st.Charge != prev.Charge || st.Phases != prev.Phases) && (st.Charge != t.Charge || (st.Charge && st.Phases != t.Phases)) {
			if st.Charge {
				events = append(events, fmt.Sprintf("Trockenlauf Phasenautomatik: würde %d-phasig mit %s A laden (%s)", st.Phases, fmtA(st.Current), st.Reason))
			} else {
				events = append(events, "Trockenlauf Phasenautomatik: würde pausieren ("+st.Reason+")")
			}
		}
	} else {
		e.shadowTarget = Target{}
	}
	if live {
		e.circuitTrackLocked(now)
	}
	if !connected {
		e.sent = sentState{}
		e.sessionCharged, e.sessionReady, e.kicks, e.lastKick, e.waitingSince = false, false, 0, time.Time{}, time.Time{}
		if !e.opModeKnown || e.opMode != 1 {
			return events, act // offline, Fehler: nicht sicher abgesteckt
		}
		if live && e.circuitPhases == 1 && e.feedbackLocked(now) && now.Sub(e.circuitAt) >= verifyCircuitAfter &&
			e.circuitAllSeenLocked() && !e.circuitOursLocked() {
			// Die Grenzen sind inzwischen von anderer Seite gesetzt.
			e.circuitPhases, e.circuitMem = 0, circuitFile{}
			e.saveCircuitLocked()
		}
		lost := live && e.circuitPhases == 3 && e.circuitOursLocked() && e.circuitLostLocked(now)
		if lost {
			e.circuitResend.mark(now)
		}
		if (e.circuitPhases == 1 || lost) && !e.circuitFail.blocked(now) {
			// Fuer die naechste Sitzung wieder 3 Phasen freigeben.
			c := e.circuitSwitchLocked(now, 3, live)
			events = append(events, fmt.Sprintf("%s: Stromkreis %d/%d/%d A (Fahrzeug abgesteckt, wieder 3 Phasen frei)", verb, c[0], c[1], c[2]))
			if live {
				act.circuit = &c
			}
		}
		return events, act
	}
	if boxCharging {
		e.sessionCharged, e.kicks = true, 0
	}
	if e.reasonNoCurr == 52 {
		e.sessionReady = true
	}
	if old.Charge != t.Charge && t.Charge && len(events) == 0 {
		events = append(events, "Laden: "+t.Reason)
	}

	// Phasen ueber den Stromkreis
	stuck3 := false // Umschalten auf 1 Phase steht noch aus
	if canSwitch && t.Charge && !(live && e.circuitForeignLocked(now)) {
		cur := e.circuitPhases
		if cur == 0 {
			cur = 3 // eigene 1-phasige Grenze erkennt circuitTrackLocked
		}
		if t.Phases != cur && e.circuitFail.blocked(now) {
			stuck3 = t.Phases == 1
		} else if t.Phases != cur {
			c := e.circuitSwitchLocked(now, t.Phases, live)
			events = append(events, fmt.Sprintf("%s: Stromkreis %d/%d/%d A (%d-phasig)", verb, c[0], c[1], c[2], t.Phases))
			e.circuitResend = resender{}
			if live {
				act.circuit = &c
			}
		} else if live && e.circuitLostLocked(now) && !e.circuitFail.blocked(now) {
			c := e.circuitSwitchLocked(now, t.Phases, true)
			d := e.circuitDyn
			events = append(events, fmt.Sprintf("%s: Stromkreis %d/%d/%d A erneut, Box meldet %s/%s/%s A", verb, c[0], c[1], c[2], fmtA(d[0]), fmtA(d[1]), fmtA(d[2])))
			e.circuitResend.mark(now)
			act.circuit = &c
		}
	}

	// Nach einer Pause (oder einem Phasenwechsel) wartet die Box auf Start.
	// Nur wenn in dieser Sitzung schon geladen wurde (Freischaltung per
	// Karte bleibt beim Nutzer). Erst 30 s warten, dann abwechselnd
	// Fortsetzen und Start: 4 mal alle 2 min, danach alle 15 min weiter.
	if !t.Charge {
		e.kicks = 0
	}
	if e.opMode == 2 {
		if e.waitingSince.IsZero() {
			e.waitingSince = now
		}
	} else {
		e.waitingSince = time.Time{}
	}
	if t.Charge && e.opMode == 2 && (e.sessionCharged || e.sessionReady) &&
		now.Sub(e.waitingSince) >= 30*time.Second && now.Sub(e.lastKick) >= retryInterval(e.kicks, kicksFast) {
		e.kicks++
		e.lastKick = now
		if e.kicks%2 == 1 {
			events = append(events, verb+": Fortsetzen (Box wartet auf Start)")
			act.resume = live
		} else {
			events = append(events, verb+": Startbefehl (Box wartet auf Start)")
			act.start = live
		}
	}

	want := 0.0
	if t.Charge {
		want = t.Current
		if stuck3 {
			// Laeuft noch 3-phasig: nicht den 1-phasigen Strom vorgeben.
			want = math.Min(want, float64(e.cfg.Charging.MinCurrent))
		}
	}
	// Nach einem Sendefehler warten; nur eine neue Pause darf sofort raus.
	if e.currentFail.blocked(now) && !(want == 0 && e.sent.Amps != 0) {
		return events, act
	}
	interval := time.Duration(e.cfg.Control.SendIntervalS) * time.Second
	switch {
	case !e.sent.Known, want < e.sent.Amps, t.Phases != e.sent.Phases && want != e.sent.Amps:
		// erster Wert, Absenken und Pause gehen sofort raus
	case want == e.sent.Amps:
		e.sent.Pending = false
		if live && e.currentLostLocked(now) {
			events = append(events, fmt.Sprintf("%s: Ladestrom %s A erneut, Box meldet %s A", verb, fmtA(want), fmtA(e.dynCurrent)))
			e.sent.At = now
			e.currentResend.mark(now)
			act.current = &want
		}
		return events, act
	case now.Sub(e.sent.At) < interval && !e.reg.Boosting():
		e.sent.Pending = true
		return events, act
	}
	prev := e.sent
	e.sent = sentState{Known: true, Amps: want, Phases: t.Phases, At: now}
	e.currentResend = resender{}
	if !prev.Known || math.Abs(want-prev.Amps) >= 2 || (want == 0) != (prev.Amps == 0) {
		if want == 0 {
			events = append(events, verb+": Ladestrom 0 A (Pause)")
		} else {
			events = append(events, fmt.Sprintf("%s: Ladestrom %s A auf %d Phase(n), %s", verb, fmtA(want), t.Phases, t.Reason))
		}
	}
	if live {
		act.current = &want
	}
	return events, act
}

// execute schickt die Befehle eines Takts: erst Stromkreis, dann
// Ladestrom, dann Start.
func (e *Engine) execute(now time.Time, a actions) {
	if a.current == nil && a.circuit == nil && !a.start && !a.resume {
		return
	}
	e.mu.Lock()
	ctl := e.control
	e.mu.Unlock()
	if ctl == nil {
		e.mu.Lock()
		e.sent.Error = "Easee nicht verbunden"
		if a.current != nil {
			e.sent.Known = false
			e.currentFail.fail(now)
		}
		if a.circuit != nil {
			e.circuitPhases = 0
			e.circuitFail.fail(now)
		}
		e.mu.Unlock()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if c := a.circuit; c != nil {
		err := ctl.SetCircuitCurrent(ctx, c[0], c[1], c[2])
		e.mu.Lock()
		if err != nil {
			e.circuitPhases = 0 // spaeter erneut versuchen
			e.circuitFail.fail(now)
			if lim := float64(e.cfg.Charging.MinCurrent); c[1] == 0 && a.current != nil && *a.current > lim {
				// Box bleibt 3-phasig: 1-phasigen Strom nicht freigeben.
				a.current = &lim
				e.sent.Amps = lim
			}
		} else {
			e.circuitFail = backoff{}
		}
		e.mu.Unlock()
		if err != nil {
			e.decision(fmt.Sprintf("Fehler beim Setzen des Stromkreises %d/%d/%d A: %v", c[0], c[1], c[2], err))
		}
	}
	if a.current != nil {
		amps := *a.current
		err := ctl.SetChargerCurrent(ctx, amps)
		if err != nil && amps != math.Round(amps) {
			// Falls Easee Nachkommastellen ablehnt: ganzzahlig nachschieben.
			e.decision(fmt.Sprintf("Easee lehnt %s A ab (%v), sende %s A", fmtA(amps), err, fmtA(math.Round(amps))))
			amps = math.Round(amps)
			err = ctl.SetChargerCurrent(ctx, amps)
		}
		e.mu.Lock()
		if err != nil {
			e.sent.Error = err.Error()
			e.sent.Known = false // spaeter erneut versuchen
			e.currentFail.fail(now)
		} else {
			e.currentFail = backoff{}
		}
		e.mu.Unlock()
		if err != nil {
			e.decision(fmt.Sprintf("Fehler beim Senden von %s A: %v", fmtA(amps), err))
		}
	}
	if a.resume {
		if err := ctl.ResumeCharging(ctx); err != nil {
			e.decision("Fehler beim Fortsetzen: " + err.Error())
		}
	}
	if a.start {
		if err := ctl.StartCharging(ctx); err != nil {
			e.decision("Fehler beim Startbefehl: " + err.Error())
		}
	}
}

func abs(i int) int {
	if i < 0 {
		return -i
	}
	return i
}

// ── Ausgabe ─────────────────────────────────────────────────────────────

// status leitet den Anzeige-Status aus dem Easee-Betriebszustand ab.
// Codes: 0 kein Auto, 1 wartet, 2 laedt PV, 3 laedt Netz, 4 pausiert,
// 5 Phasenwechsel, 6 fertig, 9 Fehler/offline. 4 und 5 setzt erst der Regler.
func (e *Engine) statusLocked() (int, string) {
	if !e.opModeKnown {
		return 9, "keine Daten von der Box"
	}
	if e.cfg.Control.Mode == "live" && carConnected(e.opMode) && e.opMode != 3 && e.opMode != 4 && e.target.Reason != "" && !e.target.Charge {
		return 4, "pausiert"
	}
	switch e.opMode {
	case 1:
		return 0, "kein Fahrzeug"
	case 3:
		boxW := e.boxPowerLocked()
		if e.grid.t.IsZero() || boxW <= 0 {
			return 2, "lädt"
		}
		if math.Max(e.grid.v, 0) > boxW/2 {
			return 3, "lädt Netz"
		}
		return 2, "lädt PV"
	case 2, 6, 7, 8:
		return 1, "wartet"
	case 4:
		return 6, "fertig"
	}
	return 9, "Fehler"
}

func (e *Engine) phasesLocked() int {
	if p := e.outputPhase / 10; p >= 1 && p <= 3 {
		return p
	}
	n := 0
	for _, c := range e.phaseCurrent {
		if c > 1 {
			n++
		}
	}
	return n
}

func (e *Engine) pvShareLocked() (float64, bool) {
	if e.sessTotalWh < 1 {
		return 0, false
	}
	return 100 * e.sessPVWh / e.sessTotalWh, true
}

func controlText(m string) string {
	switch m {
	case "live":
		return "aktiv"
	case "dry":
		return "trockenlauf"
	}
	return "aus"
}

func itoa(i int) string { return strconv.Itoa(i) }

// atoa1: Ampere auf 0,1 gerundet, ganze Werte ohne Nachkommastelle (7 / 7.5).
func atoa1(f float64) string {
	return strconv.FormatFloat(math.Round(f*10)/10, 'f', -1, 64)
}

func targetKW(t Target, voltage int) float64 {
	if !t.Charge {
		return 0
	}
	p := t.Phases
	if p != 1 {
		p = 3
	}
	return t.Current * float64(p*voltage) / 1000
}

func ftoa(f float64, prec int) string {
	return strconv.FormatFloat(f, 'f', prec, 64)
}
func btoa(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// stateValues liefert alle Statuswerte, die unter <prefix>state/ landen.
func (e *Engine) stateValues() map[string]string {
	e.mu.Lock()
	defer e.mu.Unlock()
	code, text := e.statusLocked()
	s := e.settings
	tSoC, tMin, tLabel, tWhen := s.TargetSoC, s.TargetMin, targetLabel(s.TargetSoC, s.TargetMin), clockText(s.TargetMin)
	if e.alarmActiveLocked() {
		if e.alarmPlanOK {
			tSoC, tMin = e.alarmPlan.SoC, e.alarmPlan.At.Hour()*60+e.alarmPlan.At.Minute()
			tLabel = targetLabel(tSoC, tMin)
			tWhen = whenText(time.Now(), e.alarmPlan.At)
		} else {
			tSoC, tLabel, tWhen = 0, "Ziel: kein", "-"
		}
	}
	v := map[string]string{
		"mode":             itoa(s.Mode),
		"mode_name":        config.ModeNames[s.Mode],
		"status":           text,
		"status_code":      itoa(code),
		"control":          controlText(e.cfg.Control.Mode),
		"control_reason":   e.target.Reason,
		"target_charge":    btoa(e.target.Charge),
		"target_current_a": atoa1(e.target.Current),
		"target_phases":    itoa(e.target.Phases),
		// Freigabe (kW) fuer den Loxone-Wallbox-Baustein (Eingang Modus-
		// Wert PV), nie unter der Mindestleistung (blockKW). release_kw ist
		// der echte Reglerwert, 0 in einer Pause.
		"target_kw":               ftoa(blockKW(e.target, e.cfg.Charging), 2),
		"release_kw":              ftoa(targetKW(e.target, e.cfg.Charging.Voltage), 2),
		"test_surplus_w":          ftoa(e.testW, 0),
		"min_current":             itoa(s.MinCurrent),
		"manual_current":          atoa1(s.ManualCurrent),
		"battery_priority":        btoa(s.BatteryPriority),
		"battery_soc_threshold":   itoa(s.BatterySoCThreshold),
		"battery_boost_w":         itoa(s.BatteryBoostW),
		"battery_boost_soc":       itoa(s.BatteryBoostSoC),
		"tolerance_w":             itoa(s.ToleranceW),
		"spielraum_w":             ftoa(e.spielraumW, 0),
		"battery_boost_active":    btoa(e.boostOn),
		"phases_setting":          itoa(s.Phases),
		"battery_priority_active": btoa(e.batteryFirst),
		"phase_switches_today":    itoa(e.reg.SwitchesToday(time.Now())),
		"phase_auto":              e.cfg.Control.PhaseAuto,
		"allow":                   btoa(!s.Stopped),
		"target_soc":              itoa(tSoC),
		"target_time":             clockText(tMin),
		// Fester Text fuer Loxone/KNX (DPT 16 = 14 Zeichen): "Ziel 80% 07:30"
		"target_label": tLabel,
		"target_when":  tWhen,
		"alarm_status": e.alarmStatus,
		// Errechneter Start mit voller Leistung (Zielladung), sonst leer.
		"target_start": func() string {
			if s.Mode == config.ModeTarget && !e.reg.TargetStart.IsZero() {
				return e.reg.TargetStart.Format("15:04")
			}
			return "-"
		}(),
	}
	v["warning"] = noWarning
	if e.warning != "" {
		v["warning"] = e.warning
	}
	if e.opModeKnown {
		v["car_connected"] = btoa(e.plugged)
		boxW := e.boxPowerLocked()
		v["power_w"] = ftoa(math.Round(boxW), 0)
		v["power_kw"] = ftoa(boxW/1000, 3) // fuer den Loxone-Wallbox-Baustein
		v["op_mode"] = itoa(e.opMode)      // Easee-Betriebszustand 1-6 wie bisher easee_home
		v["current_a"] = atoa1(e.dynCurrent)
		v["phases"] = itoa(e.phasesLocked())
		v["session_kwh"] = ftoa(math.Max(e.sessionKWh, e.sessOwnWh/1000), 2)
		v["total_kwh"] = ftoa(e.totalKWh, 1)
	}
	if share, ok := e.pvShareLocked(); ok {
		v["session_pv_share"] = ftoa(math.Round(share), 0)
	}
	if e.surplusValid {
		v["surplus_w"] = ftoa(math.Round(e.surplusAvg), 0)
		v["surplus_now_w"] = ftoa(math.Round(e.surplusNow), 0)
		v["battery_share_w"] = ftoa(math.Round(e.batteryShare), 0)
	}
	now := time.Now()
	stale := time.Duration(e.cfg.Sources.StaleAfterS) * time.Second
	if e.grid.fresh(now, stale) {
		v["grid_w"] = ftoa(math.Round(e.grid.v), 0)
	}
	if e.batSoC.fresh(now, socStale(stale)) {
		v["battery_soc"] = ftoa(e.batSoC.v, 0)
	}
	if e.batPower.fresh(now, socStale(stale)) {
		v["battery_w"] = ftoa(math.Round(e.batPower.v), 0)
	}
	if !e.carSoC.t.IsZero() && e.carSoC.err == "" {
		// Auto-SoC aendert sich selten - kein Ablauf wie bei den Leistungen
		v["car_soc"] = ftoa(e.carSoC.v, 0)
	}
	return v
}

// publishAll sendet alle geaenderten Statuswerte (retained).
// fullRepublish: so oft gehen alle Werte erneut raus, auch unveraendert.
// Nach einem Neustart des Miniservers (Config laden) stehen die virtuellen
// Eingaenge sonst auf 0, bis sich ein Wert aendert.
const fullRepublish = time.Minute

func (e *Engine) publishAll() {
	e.mu.Lock()
	if time.Since(e.lastFullPublish) >= fullRepublish {
		e.published = map[string]string{}
		e.lastFullPublish = time.Now()
	}
	e.mu.Unlock()
	for k, val := range e.stateValues() {
		e.publish("state/"+k, val)
	}
}

// publish sendet nur, wenn sich der Wert seit dem letzten Senden geaendert hat.
func (e *Engine) publish(suffix, val string) {
	if e.client == nil || !e.client.IsConnected() {
		return
	}
	t := e.topic(suffix)
	e.mu.Lock()
	if e.published[t] == val {
		e.mu.Unlock()
		return
	}
	e.published[t] = val
	e.mu.Unlock()
	e.client.Publish(t, 0, true, val)
}

func (e *Engine) publishHeartbeat() {
	if e.client != nil && e.client.IsConnected() {
		e.client.Publish(e.topic("bridge/heartbeat"), 0, false, strconv.FormatInt(time.Now().Unix(), 10))
		// Status jede Minute bestaetigen: Loxone startet nach dem Laden der
		// Config mit 0 (= offline) und meldet sonst faelschlich einen Ausfall.
		e.client.Publish(e.topic("bridge/status"), 1, true, "1")
	}
}

// Live ist der Inhalt von live.json.
type Live struct {
	Time       time.Time             `json:"time"`
	Configured bool                  `json:"configured"`
	Missing    []string              `json:"missing"`
	Easee      string                `json:"easee"`
	SignalR    string                `json:"signalr"`
	MQTT       string                `json:"mqtt"`
	LastObs    *time.Time            `json:"last_observation,omitempty"`
	OpMode     *int                  `json:"op_mode,omitempty"`
	OpModeText string                `json:"op_mode_text"`
	State      map[string]string     `json:"state"`
	Settings   Settings              `json:"settings"`
	Surplus    liveSurplus           `json:"surplus"`
	Control    liveControl           `json:"control"`
	Plan       livePlan              `json:"plan"`
	Energy     liveEnergy            `json:"energy"`
	Box        liveBox               `json:"box"`
	Sources    map[string]liveSource `json:"sources"`
	Raw        []liveRaw             `json:"raw"`
}

type liveBox struct {
	PhaseMode       int        `json:"phase_mode"`
	OutputPhase     int        `json:"output_phase"`
	Phases          int        `json:"phases"`
	Currents        [3]float64 `json:"currents"`
	CircuitDynamic  [3]float64 `json:"circuit_dynamic"`
	ChargerDynamic  float64    `json:"charger_dynamic"`
	MaxCurrent      float64    `json:"max_current"`
	PowerW          float64    `json:"power_w"`
	ReasonNoCurrent int        `json:"reason_no_current"`
	CircuitSaved    *[3]int    `json:"circuit_saved,omitempty"`
}

type liveControl struct {
	Mode      string    `json:"mode"`
	Target    Target    `json:"target"`
	Sent      sentState `json:"sent"`
	PhaseAuto string    `json:"phase_auto"`
	// Shadow: Ergebnis der Phasenautomatik im Trockenlauf.
	Shadow *Target `json:"phase_auto_dry,omitempty"`
}

func shadowPtr(t Target, mode string) *Target {
	if mode != "dry" {
		return nil
	}
	return &t
}

type liveSurplus struct {
	Valid        bool    `json:"valid"`
	Reason       string  `json:"reason,omitempty"`
	Held         bool    `json:"held,omitempty"` // letzter Wert, Messung fehlt
	NowW         float64 `json:"now_w"`
	AvgW         float64 `json:"avg_w"`
	BatteryW     float64 `json:"battery_share_w"`
	BatteryFirst bool    `json:"battery_first"`
}

type liveSource struct {
	Topic string   `json:"topic"`
	Value *float64 `json:"value,omitempty"`
	Raw   string   `json:"raw"`
	AgeS  *int     `json:"age_s,omitempty"`
	Error string   `json:"error,omitempty"`
	Fresh bool     `json:"fresh"`
}

type liveRaw struct {
	ID    int       `json:"id"`
	Name  string    `json:"name"`
	Value string    `json:"value"`
	Time  time.Time `json:"time"`
}

// socStale: Ladezustaende und die Batterieleistung werden oft nur bei
// Aenderung gesendet (SMASHM: 0 W in Ruhe kommt nur einmal), deshalb gelten
// sie mindestens 30 Minuten.
func socStale(stale time.Duration) time.Duration {
	if stale < 30*time.Minute {
		return 30 * time.Minute
	}
	return stale
}

func (e *Engine) writeLive(now time.Time) {
	if e.paths.Live == "" {
		return
	}
	state := e.stateValues()
	e.mu.Lock()
	stale := time.Duration(e.cfg.Sources.StaleAfterS) * time.Second
	var srcAge func(topic string, s sample, stale time.Duration) liveSource
	src := func(topic string, s sample) liveSource {
		return srcAge(topic, s, stale)
	}
	srcAge = func(topic string, s sample, stale time.Duration) liveSource {
		ls := liveSource{Topic: topic, Raw: s.raw, Error: s.err, Fresh: s.fresh(now, stale)}
		if !s.t.IsZero() {
			age := int(now.Sub(s.t).Seconds())
			ls.AgeS = &age
			if s.err == "" {
				v := s.v
				ls.Value = &v
			}
		}
		return ls
	}
	s := e.cfg.Sources
	carTopic := ""
	switch s.CarSoCMode {
	case "loxone":
		carTopic = e.topic("in/car_soc")
	case "topic":
		carTopic = s.CarSoC.Topic
	}
	l := Live{
		Time:       now,
		Configured: len(e.cfg.Missing()) == 0,
		Missing:    e.cfg.Missing(),
		Easee:      e.easeeState,
		SignalR:    e.signalr,
		MQTT:       e.mqttState,
		State:      state,
		Settings:   e.settings,
		Control:    liveControl{Mode: e.cfg.Control.Mode, Target: e.target, Sent: e.sent, PhaseAuto: e.cfg.Control.PhaseAuto, Shadow: shadowPtr(e.shadowTarget, e.cfg.Control.PhaseAuto)},
		Plan:       e.forecast,
		Energy:     e.energyLiveLocked(time.Now()),
		Box: liveBox{
			PhaseMode: e.phaseMode, OutputPhase: e.outputPhase, Phases: e.phasesLocked(),
			Currents: e.phaseCurrent, CircuitDynamic: e.circuitDyn, ChargerDynamic: e.dynCurrent,
			MaxCurrent: e.maxCurrent, PowerW: math.Round(e.boxPowerLocked()), ReasonNoCurrent: e.reasonNoCurr,
			CircuitSaved: e.circuitMem.Before,
		},
		Surplus: liveSurplus{
			Valid: e.surplusValid, Reason: e.surplusReason, Held: e.surplusHeld,
			NowW: math.Round(e.surplusNow), AvgW: math.Round(e.surplusAvg),
			BatteryW: math.Round(e.batteryShare), BatteryFirst: e.batteryFirst,
		},
		Sources: map[string]liveSource{
			"grid_power":    src(e.sourceTopic(s.GridPower, "in/grid_w"), e.grid),
			"battery_soc":   srcAge(e.sourceTopic(s.BatterySoC, "in/battery_soc"), e.batSoC, socStale(stale)),
			"battery_power": srcAge(e.sourceTopic(s.BatteryPower, "in/battery_w"), e.batPower, socStale(stale)),
			"car_soc":       srcAge(carTopic, e.carSoC, socStale(stale)),
			"surplus":       src(e.topic("in/surplus_w"), e.loxSurplus),
			"recommend":     srcAge(e.topic("in/recommend_kw"), e.loxRec, max(stale, recommendHold)),
		},
	}
	if !e.lastObsTime.IsZero() {
		t := e.lastObsTime
		l.LastObs = &t
	}
	if e.opModeKnown {
		m := e.opMode
		l.OpMode = &m
		l.OpModeText = opModeText[m]
	}
	for id, o := range e.obs {
		l.Raw = append(l.Raw, liveRaw{ID: id, Name: o.Name, Value: o.Value, Time: o.Time})
	}
	e.mu.Unlock()
	sort.Slice(l.Raw, func(i, j int) bool { return l.Raw[i].ID < l.Raw[j].ID })
	if err := writeFileAtomic(e.paths.Live, mustJSON(l, false)); err != nil {
		log.Printf("live.json konnte nicht geschrieben werden: %v", err)
	}
}

// Close beendet den Takt und trennt MQTT geordnet.
func (e *Engine) Close() {
	e.closeOnce.Do(func() {
		close(e.done)
		e.mu.Lock()
		e.saveSessionLocked(time.Now(), true)
		e.saveEnergyLocked(time.Now(), true)
		e.mu.Unlock()
		e.writeHistory(time.Now(), true)
		if e.client != nil && e.client.IsConnected() {
			e.client.Publish(e.topic("bridge/signalr"), 1, true, "disconnected").WaitTimeout(time.Second)
			e.client.Publish(e.topic("bridge/status"), 1, true, "0").WaitTimeout(time.Second)
			e.client.Disconnect(250)
		}
	})
}
