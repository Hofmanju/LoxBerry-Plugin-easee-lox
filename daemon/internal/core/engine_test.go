package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"easeelox/internal/config"
	"easeelox/internal/easee"
)

type fakeMsg struct {
	topic   string
	payload string
}

func (m fakeMsg) Duplicate() bool   { return false }
func (m fakeMsg) Qos() byte         { return 0 }
func (m fakeMsg) Retained() bool    { return false }
func (m fakeMsg) Topic() string     { return m.topic }
func (m fakeMsg) MessageID() uint16 { return 0 }
func (m fakeMsg) Payload() []byte   { return []byte(m.payload) }
func (m fakeMsg) Ack()              {}

func testEngine(t *testing.T) (*Engine, Paths) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.Easee = config.EaseeConfig{Username: "u", Password: "p", ChargerID: "EH123"}
	cfg.MQTT.Host = "localhost"
	cfg.Sources.GridPower.Topic = "smartmeter/grid"
	cfg.Sources.BatterySoC.Topic = "byd/soc"
	cfg.Sources.BatteryPower.Topic = "byd/power"
	cfg.Charging.BatteryBoostW = 0 // eigener Test
	p := Paths{
		State:     filepath.Join(dir, "state.json"),
		Live:      filepath.Join(dir, "live.json"),
		Decisions: filepath.Join(dir, "decisions.log"),
	}
	return New(&cfg, p), p
}

func TestEngineFlow(t *testing.T) {
	e, p := testEngine(t)
	s := e.cfg.Sources

	e.sourceHandler(&e.grid, s.GridPower)(nil, fakeMsg{"smartmeter/grid", "-3000"})
	e.sourceHandler(&e.batSoC, s.BatterySoC)(nil, fakeMsg{"byd/soc", "95"})
	e.sourceHandler(&e.batPower, s.BatteryPower)(nil, fakeMsg{"byd/power", "1000"})

	now := time.Now()
	for _, o := range []easee.Observation{
		{ChargerID: "EH123", ID: obsOpMode, Value: "3", Timestamp: now},
		{ChargerID: "EH123", ID: obsTotalPowerKW, Value: "1.4", Timestamp: now},
		{ChargerID: "EH123", ID: obsOutputPhase, Value: "10", Timestamp: now},
		{ChargerID: "EH123", ID: obsDynamicCurrent, Value: "6", Timestamp: now},
		{ChargerID: "OTHER", ID: obsTotalPowerKW, Value: "9", Timestamp: now}, // fremde Box
		{ChargerID: "EH123", ID: 128, Value: "geheim", Timestamp: now},        // personenbezogen
	} {
		e.HandleObservation(o)
	}

	e.tick(now)
	v := e.stateValues()
	// SoC 95 >= 90: kein Vorrang -> 3000 + 1400 + 1000 - 200 = 5200
	if v["surplus_now_w"] != "5200" {
		t.Errorf("surplus_now_w = %q, want 5200", v["surplus_now_w"])
	}
	if v["battery_priority_active"] != "0" {
		t.Errorf("battery_priority_active = %q", v["battery_priority_active"])
	}
	if v["power_w"] != "1400" || v["phases"] != "1" || v["car_connected"] != "1" || v["current_a"] != "6" {
		t.Errorf("Wallbox-Werte falsch: %v", v)
	}
	if v["status"] != "lädt PV" {
		t.Errorf("status = %q", v["status"])
	}

	// Modus und Schwelle setzen, ungueltige Werte verwerfen.
	e.setHandler("mode")(nil, fakeMsg{"easeelox/set/mode", "99"})
	if e.settings.Mode != 4 {
		t.Fatalf("99 (Loxone manuell) sollte Modus 4 sein, ist %d", e.settings.Mode)
	}
	e.setHandler("mode")(nil, fakeMsg{"easeelox/set/mode", "3"})
	e.setHandler("mode")(nil, fakeMsg{"easeelox/set/mode", "7"})
	e.setHandler("battery_soc_threshold")(nil, fakeMsg{"x", "100"})
	e.setHandler("battery_soc_threshold")(nil, fakeMsg{"x", "50"})
	if e.settings.Mode != 3 || e.settings.BatterySoCThreshold != 100 {
		t.Fatalf("settings = %+v", e.settings)
	}
	// Schwelle 100, SoC 95 < 100-3: jetzt hat die Batterie Vorrang -> 3000+1400-200
	e.tick(now.Add(10 * time.Second))
	if v := e.stateValues(); v["surplus_now_w"] != "4200" || v["battery_priority_active"] != "1" {
		t.Errorf("nach Schwelle 100: %v / %v", v["surplus_now_w"], v["battery_priority_active"])
	}

	// state.json ueberlebt einen Neustart.
	e2 := New(e.cfg, p)
	if e2.settings.Mode != 3 || e2.settings.BatterySoCThreshold != 100 {
		t.Errorf("nach Neustart: %+v", e2.settings)
	}

	// live.json ist lesbar und enthaelt keine personenbezogenen Rohwerte.
	data, err := os.ReadFile(p.Live)
	if err != nil {
		t.Fatal(err)
	}
	var l Live
	if err := json.Unmarshal(data, &l); err != nil {
		t.Fatal(err)
	}
	if !l.Configured || l.Sources["grid_power"].Value == nil || *l.Sources["grid_power"].Value != -3000 {
		t.Errorf("live.json unerwartet: %+v", l)
	}
	if strings.Contains(string(data), "geheim") {
		t.Error("personenbezogener Wert in live.json")
	}

	log, _ := os.ReadFile(p.Decisions)
	if !strings.Contains(string(log), "Modus Manuell → Max. Ladeleistung") {
		t.Errorf("Protokoll: %s", log)
	}
}

func TestStaleGrid(t *testing.T) {
	e, _ := testEngine(t)
	e.sourceHandler(&e.grid, e.cfg.Sources.GridPower)(nil, fakeMsg{"smartmeter/grid", "-2000"})
	e.tick(time.Now().Add(2 * time.Minute))
	if e.surplusValid {
		t.Error("veralteter Netzwert darf keinen Ueberschuss liefern")
	}
	if _, ok := e.stateValues()["surplus_w"]; ok {
		t.Error("surplus_w darf ohne gueltigen Wert nicht gesetzt sein")
	}
}

func TestEngineDryRunSendsNothing(t *testing.T) {
	e, p := testEngine(t)
	fc := &fakeControl{}
	e.SetControl(fc)
	e.settings.Mode = config.ModeMax
	now := time.Now()
	e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsOpMode, Value: "2", Timestamp: now})
	e.sourceHandler(&e.grid, e.cfg.Sources.GridPower)(nil, fakeMsg{"smartmeter/grid", "500"})
	e.tick(now)
	v := e.stateValues()
	if v["control"] != "trockenlauf" || v["target_charge"] != "1" || v["target_current_a"] != "16" || v["target_phases"] != "3" {
		t.Fatalf("Trockenlauf-Werte: %v", v)
	}
	if fc.calls != 0 {
		t.Fatalf("Trockenlauf hat %d mal gesendet", fc.calls)
	}
	log, _ := os.ReadFile(p.Decisions)
	if !strings.Contains(string(log), "Trockenlauf: würde senden: Ladestrom 16 A auf 3 Phase(n)") {
		t.Errorf("Protokoll: %s", log)
	}

	// Live: derselbe Wert geht einmal raus
	e.cfg.Control.Mode = "live"
	e.sent = sentState{}
	e.tick(now.Add(10 * time.Second))
	e.tick(now.Add(20 * time.Second))
	if fc.calls != 1 {
		t.Fatalf("live: %d Sendungen, erwartet 1", fc.calls)
	}
}

type fakeControl struct {
	calls   int
	starts  int
	resumes int
	circuit [][3]int
}

func (f *fakeControl) ResumeCharging(_ context.Context) error               { f.resumes++; return nil }
func (f *fakeControl) StartCharging(_ context.Context) error                { f.starts++; return nil }
func (f *fakeControl) SetChargerCurrent(_ context.Context, _ float64) error { f.calls++; return nil }
func (f *fakeControl) SetCircuitCurrent(_ context.Context, p1, p2, p3 int) error {
	f.circuit = append(f.circuit, [3]int{p1, p2, p3})
	return nil
}

func TestPhaseTest(t *testing.T) {
	e, p := testEngine(t)
	fc := &fakeControl{}
	e.SetControl(fc)
	now := time.Now()
	for id, v := range map[int]string{obsDynCircuitP1: "40", obsDynCircuitP2: "40", obsDynCircuitP3: "40"} {
		e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: id, Value: v, Timestamp: now})
	}
	e.runPhaseTest("phases:1")
	e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsDynCircuitP2, Value: "0", Timestamp: now})
	e.runPhaseTest("phases:3")
	e.runPhaseTest("current:6")
	e.runPhaseTest("current:99")
	if len(fc.circuit) != 2 || fc.circuit[0] != [3]int{16, 0, 0} || fc.circuit[1] != [3]int{40, 40, 40} || fc.calls != 1 {
		t.Fatalf("Befehle: %+v calls=%d", fc.circuit, fc.calls)
	}
	log, _ := os.ReadFile(p.Decisions)
	if !strings.Contains(string(log), "Phasentest: gesendet Stromkreis 16/0/0 A") || !strings.Contains(string(log), "unbekannter Befehl") {
		t.Errorf("Protokoll: %s", log)
	}
}

func TestEngineLivePhasesAndStart(t *testing.T) {
	e, p := testEngine(t)
	fc := &fakeControl{}
	e.SetControl(fc)
	e.cfg.Control.Mode = "live"
	e.cfg.Control.StartBoostS = 0
	e.reg.ctl.StartBoostS = 0
	e.cfg.Control.PhaseAuto = "live"
	e.settings.Mode, e.settings.BatteryPriority = config.ModePV, false
	now := time.Now()
	obs := func(id int, v string) {
		e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: id, Value: v, Timestamp: now})
	}
	for id, v := range map[int]string{obsPhaseMode: "2", obsDynCircuitP1: "40", obsDynCircuitP2: "40", obsDynCircuitP3: "40", obsOpMode: "3"} {
		obs(id, v)
	}
	grid := e.sourceHandler(&e.grid, e.cfg.Sources.GridPower)
	for i := 0; i < 80; i++ { // 2 kW Ueberschuss -> nach 5 min auf 1 Phase
		now = now.Add(10 * time.Second)
		grid(nil, fakeMsg{"smartmeter/grid", "-2000"})
		e.grid.t = now // simulierte Uhr
		e.tick(now)
	}
	if len(fc.circuit) != 1 || fc.circuit[0] != [3]int{16, 0, 0} {
		t.Fatalf("Stromkreis 1-phasig erwartet: %+v", fc.circuit)
	}
	// Pause: Box wartet auf Start -> nach 30 s Fortsetzen, 2 min spaeter Start
	obs(obsOpMode, "2")
	now = now.Add(10 * time.Second)
	e.tick(now)
	if fc.resumes != 0 {
		t.Fatalf("zu frueh fortgesetzt")
	}
	e.tick(now.Add(30 * time.Second))
	e.tick(now.Add(60 * time.Second))
	if fc.resumes != 1 || fc.starts != 0 {
		t.Fatalf("1 Fortsetzen erwartet: resumes=%d starts=%d", fc.resumes, fc.starts)
	}
	e.tick(now.Add(160 * time.Second))
	if fc.starts != 1 {
		t.Fatalf("danach 1 Startbefehl erwartet, %d", fc.starts)
	}
	// Abstecken -> Stromkreis wieder wie vorher
	obs(obsOpMode, "1")
	e.tick(now.Add(4 * time.Minute))
	if len(fc.circuit) != 2 || fc.circuit[1] != [3]int{40, 40, 40} {
		t.Fatalf("Stromkreis 40/40/40 erwartet: %+v", fc.circuit)
	}
	// Neue Sitzung, Box wartet auf Freischaltung: kein Startbefehl
	obs(obsOpMode, "2")
	e.tick(now.Add(8 * time.Minute))
	e.tick(now.Add(9 * time.Minute))
	if fc.starts != 1 || fc.resumes != 1 {
		t.Fatalf("ohne vorheriges Laden kein Start: %d", fc.starts)
	}
	log, _ := os.ReadFile(p.Decisions)
	if !strings.Contains(string(log), "sende: Fortsetzen") {
		t.Errorf("Protokoll: %s", log)
	}
}

func TestSetManualKW(t *testing.T) {
	e, _ := testEngine(t)
	for _, c := range []struct {
		kw   string
		want float64
	}{
		{"4.2", 6},  // 4200 W / 690 = 6,09 A
		{"5,2", 8},  // 7,54 A: Box kennt nur ganze A
		{"8,3", 12}, // 12,03 A
		{"22", 16},  // auf Maximum begrenzen
		{"0", 0},    // 0 kW = Pause
		{"1.5", 6},  // unter Mindeststrom: 6 A
	} {
		e.setHandler("manual_kw")(nil, fakeMsg{"x", c.kw})
		if e.settings.ManualCurrent != c.want {
			t.Fatalf("%s kW: erwartet %v A, ist %v", c.kw, c.want, e.settings.ManualCurrent)
		}
	}
}

func TestEngineBoostThreshold(t *testing.T) {
	e, _ := testEngine(t)
	e.settings.BatteryBoostW, e.settings.BatteryBoostSoC = 700, 90
	s := e.cfg.Sources
	e.sourceHandler(&e.grid, s.GridPower)(nil, fakeMsg{"smartmeter/grid", "0"})
	e.sourceHandler(&e.batPower, s.BatteryPower)(nil, fakeMsg{"byd/power", "0"})
	for _, c := range []struct {
		soc  string
		want bool
	}{{"89", false}, {"90", true}, {"88", true}, {"86", false}, {"89", false}, {"95", true}} {
		e.sourceHandler(&e.batSoC, s.BatterySoC)(nil, fakeMsg{"byd/soc", c.soc})
		e.tick(time.Now())
		if (e.boostW > 0) != c.want {
			t.Fatalf("SoC %s: Zuschuss %v, erwartet %v", c.soc, e.boostW, c.want)
		}
	}
}

func TestEngineRecommend(t *testing.T) {
	e, _ := testEngine(t)
	e.cfg.Sources.SurplusMode = "recommend"
	e.settings.ToleranceW, e.settings.BatteryBoostW, e.settings.BatteryBoostSoC = 200, 700, 90
	s := e.cfg.Sources
	e.sourceHandler(&e.grid, s.GridPower)(nil, fakeMsg{"smartmeter/grid", "-500"})
	e.sourceHandler(&e.batPower, s.BatteryPower)(nil, fakeMsg{"byd/power", "0"})
	e.sourceHandler(&e.batSoC, s.BatterySoC)(nil, fakeMsg{"byd/soc", "80"})
	e.sourceHandler(&e.loxRec, config.Source{Factor: 1})(nil, fakeMsg{"x", "5,3"})
	e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsTotalPowerKW, Value: "5", Timestamp: time.Now()})
	e.tick(time.Now())
	// SoC 80: Spielraum 200 -> 5300 + 200 (eigene Messung 500 + 5000 + 200 = 5700 hoeher)
	if e.surplusNow != 5500 || e.spielraumW != 200 {
		t.Fatalf("Empfehlung + 200: %v / %v", e.surplusNow, e.spielraumW)
	}
	e.sourceHandler(&e.batSoC, s.BatterySoC)(nil, fakeMsg{"byd/soc", "95"})
	e.tick(time.Now())
	if e.surplusNow != 6000 || e.spielraumW != 700 {
		t.Fatalf("ueber Schwelle: 5300 + 700 erwartet, ist %v / %v", e.surplusNow, e.spielraumW)
	}
	// Netzbezug 1000 W: Sicherung senkt sofort ab
	e.sourceHandler(&e.grid, s.GridPower)(nil, fakeMsg{"smartmeter/grid", "1000"})
	e.tick(time.Now())
	if e.surplusNow != 4700 || !e.recGuard {
		t.Fatalf("Netzbezug: %v, guard %v", e.surplusNow, e.recGuard)
	}
	// 500 W Bezug liegt im Spielraum (700): begrenzt, aber nicht sofort
	e.sourceHandler(&e.grid, s.GridPower)(nil, fakeMsg{"smartmeter/grid", "500"})
	e.tick(time.Now())
	if e.surplusNow != 5200 || e.recGuard {
		t.Fatalf("Bezug im Spielraum: %v, guard %v", e.surplusNow, e.recGuard)
	}
	e.sourceHandler(&e.grid, s.GridPower)(nil, fakeMsg{"smartmeter/grid", "1000"})
	e.tick(time.Now())
	// Empfehlung alt (Loxone sendet nur bei Aenderung): gilt weiter, solange Netz frisch
	e.loxRec.t = time.Now().Add(-time.Hour)
	e.tick(time.Now())
	if !e.surplusValid || e.surplusNow != 4700 {
		t.Fatalf("alte Empfehlung mit Netz: %v %v", e.surplusValid, e.surplusNow)
	}
	e.grid.t = time.Now().Add(-time.Hour)
	e.tick(time.Now())
	if e.surplusValid {
		t.Fatal("alte Empfehlung ohne Netz muss ungueltig sein")
	}
}

func TestEnginePhaseAutoDry(t *testing.T) {
	e, p := testEngine(t)
	fc := &fakeControl{}
	e.SetControl(fc)
	e.cfg.Control.Mode = "live"
	e.cfg.Control.PhaseAuto = "dry"
	e.cfg.Control.StartBoostS, e.reg.ctl.StartBoostS, e.shadow.ctl.StartBoostS = 0, 0, 0
	e.settings.Mode, e.settings.BatteryPriority, e.settings.Phases = config.ModePV, false, 3
	now := time.Now()
	for id, v := range map[int]string{obsPhaseMode: "2", obsDynCircuitP1: "16", obsDynCircuitP2: "16", obsDynCircuitP3: "16", obsOpMode: "2"} {
		e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: id, Value: v, Timestamp: now})
	}
	grid := e.sourceHandler(&e.grid, e.cfg.Sources.GridPower)
	for i := 0; i < 40; i++ { // 2 kW: echt zu wenig fuer 3 Phasen, Automatik wuerde 1-phasig laden
		now = now.Add(10 * time.Second)
		grid(nil, fakeMsg{"smartmeter/grid", "-2000"})
		e.grid.t = now
		e.tick(now)
	}
	if len(fc.circuit) != 0 || e.target.Charge {
		t.Fatalf("Trockenlauf darf nichts schalten: %+v %+v", fc.circuit, e.target)
	}
	if !e.shadowTarget.Charge || e.shadowTarget.Phases != 1 {
		t.Fatalf("Schatten 1-phasig erwartet: %+v", e.shadowTarget)
	}
	log, _ := os.ReadFile(p.Decisions)
	if !strings.Contains(string(log), "Trockenlauf Phasenautomatik: würde 1-phasig") {
		t.Errorf("Protokoll: %s", log)
	}
}

func TestSetAllow(t *testing.T) {
	e, _ := testEngine(t)
	e.setHandler("allow")(nil, fakeMsg{"x", "0"})
	if e.settings.Stopped {
		t.Fatal("ohne Auto ignorieren")
	}
	e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsOpMode, Value: "2", Timestamp: time.Now()})
	e.setHandler("allow")(nil, fakeMsg{"x", "0"})
	if !e.settings.Stopped || e.stateValues()["allow"] != "0" {
		t.Fatal("allow 0 muss stoppen")
	}
	e.setHandler("allow")(nil, fakeMsg{"x", "1"})
	if e.settings.Stopped {
		t.Fatal("allow 1 muss freigeben")
	}
	e.setHandler("allow")(nil, fakeMsg{"x", "0"})
	e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsOpMode, Value: "1", Timestamp: time.Now()})
	e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: obsOpMode, Value: "2", Timestamp: time.Now()})
	if e.settings.Stopped {
		t.Fatal("Anstecken muss Stopp aufheben")
	}
}

func TestTrimDecisions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.log")
	now := time.Now()
	old := now.Add(-20 * 24 * time.Hour).Format("2006-01-02 15:04:05")
	recent := now.Add(-2 * 24 * time.Hour).Format("2006-01-02 15:04:05")
	_ = os.WriteFile(path, []byte(old+" alt\n"+old+" alt2\n"+recent+" neu\n"), 0o644)
	trimDecisions(path, now.Add(-decisionKeep))
	b, _ := os.ReadFile(path)
	if string(b) != recent+" neu\n" {
		t.Fatalf("got %q", b)
	}
}
