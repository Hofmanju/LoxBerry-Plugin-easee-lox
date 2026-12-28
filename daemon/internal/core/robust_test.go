package core

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"easeelox/internal/config"
	"easeelox/internal/easee"
)

// simBox stellt Wallbox, Auto und Hausanschluss nach. Die Uhr ist simuliert;
// die Box meldet Werte wie die echte ueber HandleObservation zurueck.
type simBox struct {
	t     *testing.T
	e     *Engine
	paths Paths
	now   time.Time

	op        int // 1 kein Auto, 2 wartet, 3 laedt
	dyn       float64
	circuit   [3]int
	fail      error // Sendefehler der Easee-Cloud
	deaf      bool  // nimmt Befehle an, ohne sie umzusetzen
	noStart   bool  // Auto startet nicht
	needsKick bool  // wartet nach 0 A auf Start/Fortsetzen
	kicked    bool

	pv, house float64 // W
	gridOn    bool

	kicks, sends, circuits, tries int
	maxPower                      float64
}

func (b *simBox) ResumeCharging(context.Context) error { return b.kick() }
func (b *simBox) StartCharging(context.Context) error  { return b.kick() }
func (b *simBox) kick() error {
	b.tries++
	if b.fail != nil {
		return b.fail
	}
	b.kicks++
	b.kicked = true
	return nil
}
func (b *simBox) SetChargerCurrent(_ context.Context, a float64) error {
	b.tries++
	if b.fail != nil {
		return b.fail
	}
	b.sends++
	if !b.deaf {
		b.dyn = a
	}
	return nil
}
func (b *simBox) SetCircuitCurrent(_ context.Context, p1, p2, p3 int) error {
	b.tries++
	if b.fail != nil {
		return b.fail
	}
	b.circuits++
	if !b.deaf {
		b.circuit = [3]int{p1, p2, p3}
	}
	return nil
}

// newSimBox: UvH8 nachgestellt (Quelle Empfehlung, Phasenautomatik live).
func newSimBox(t *testing.T) *simBox {
	e, p := testEngine(t)
	b := &simBox{t: t, e: e, paths: p, now: time.Now(), op: 2, circuit: [3]int{40, 40, 40}, dyn: 0, gridOn: true, needsKick: true}
	e.cfg.Control.Mode, e.cfg.Control.PhaseAuto = "live", "live"
	e.cfg.Sources.SurplusMode = "recommend"
	e.settings.Mode, e.settings.ToleranceW = config.ModePV, 0
	e.signalr = "connected"
	e.sessionCharged = true // Box ist in dieser Sitzung freigeschaltet
	e.SetControl(b)
	b.obs(obsPhaseMode, 2)
	b.report()
	return b
}

func (b *simBox) obs(id int, v float64) {
	b.e.HandleObservation(easee.Observation{ChargerID: "EH123", ID: id, Value: fmt.Sprint(v), Timestamp: b.now})
}

func (b *simBox) report() {
	b.obs(obsOpMode, float64(b.op))
	b.obs(obsDynamicCurrent, b.dyn)
	for i, id := range []int{obsDynCircuitP1, obsDynCircuitP2, obsDynCircuitP3} {
		b.obs(id, float64(b.circuit[i]))
	}
	b.obs(obsTotalPowerKW, b.power()/1000)
}

func (b *simBox) power() float64 {
	if b.op != 3 {
		return 0
	}
	w := 0.0
	for _, c := range b.circuit {
		if c > 0 {
			w += 230 * math.Min(b.dyn, 16)
		}
	}
	return w
}

func (b *simBox) recommend(kw float64) {
	b.e.loxRec = sample{v: kw, t: b.now}
}

// run laesst d vergehen: Box reagiert, Netzwert kommt, Regler rechnet.
func (b *simBox) run(d time.Duration) {
	for end := b.now.Add(d); b.now.Before(end); {
		b.now = b.now.Add(10 * time.Second)
		switch {
		case b.op == 3 && b.dyn < 6:
			b.op, b.kicked = 2, false
		case b.op == 2 && b.dyn >= 6 && !b.noStart && (b.kicked || !b.needsKick):
			b.op = 3
		}
		b.report()
		if b.gridOn {
			b.e.grid = sample{v: b.house + b.power() - b.pv, t: b.now}
		}
		b.maxPower = math.Max(b.maxPower, b.power())
		b.e.tick(b.now)
	}
}

func (b *simBox) log() string {
	data, _ := os.ReadFile(b.paths.Decisions)
	return string(data)
}

func (b *simBox) mustLog(want string) {
	b.t.Helper()
	if l := b.log(); !strings.Contains(l, want) {
		b.t.Fatalf("Protokoll ohne %q:\n%s", want, l)
	}
}

// Lage am 28.12. vor 14:49: Empfehlung einmal gesendet, keine Netzquelle.
func TestRecommendOnceWithoutGrid(t *testing.T) {
	b := newSimBox(t)
	b.gridOn = false
	b.recommend(2.0)
	b.run(3 * time.Minute)
	if b.e.target.Charge {
		t.Fatal("Start vor Ablauf der Wartezeit")
	}
	b.run(time.Minute)
	if tg := b.e.target; !tg.Charge || tg.Phases != 1 {
		t.Fatalf("1-phasiger Start erwartet: %+v", tg)
	}
	if b.circuit != [3]int{16, 0, 0} {
		t.Fatalf("Stromkreis: %v", b.circuit)
	}
	b.run(25 * time.Minute)
	if !b.e.surplusValid {
		t.Fatal("Empfehlung muss 30 min gelten")
	}
	b.run(2 * time.Minute)
	if b.e.surplusValid {
		t.Fatal("nach 30 min ungueltig")
	}
}

func TestGridGap(t *testing.T) {
	b := newSimBox(t)
	b.pv = 2300
	b.recommend(5)
	b.run(100 * time.Second)
	b.gridOn = false // Luecke vor dem Start
	b.run(2 * time.Minute)
	if !b.e.target.Charge {
		t.Fatalf("Start trotz Luecke erwartet: %+v", b.e.target)
	}
	if !strings.Contains(b.e.target.Reason, "letzter Wert, Netzleistung") {
		t.Fatalf("Luecke nicht angezeigt: %s", b.e.target.Reason)
	}
	// Waehrend der Luecke laedt das Auto: Ueberschuss darf nicht wachsen.
	b.run(2 * time.Minute)
	if b.power() == 0 || b.e.surplusNow > 2300 {
		t.Fatalf("hochgeschaukelt: %v W bei %v W Ladeleistung", b.e.surplusNow, b.power())
	}
	b.run(3 * time.Minute)
	if b.e.surplusValid || !strings.Contains(b.e.target.Reason, "kein gültiger Überschuss: Empfehlung veraltet") {
		t.Fatalf("nach 6 min ungueltig mit Grund erwartet: %v %s", b.e.surplusValid, b.e.target.Reason)
	}
	b.run(6 * time.Minute)
	if b.e.target.Charge || b.power() != 0 {
		t.Fatalf("Pause erwartet: %+v", b.e.target)
	}
}

func TestGridGapAllSources(t *testing.T) {
	for _, mode := range []string{"grid", "loxone"} {
		e, _ := testEngine(t)
		e.cfg.Sources.SurplusMode = mode
		src := &e.grid
		if mode == "loxone" {
			src = &e.loxSurplus
		}
		now := time.Now()
		*src = sample{v: -2000, t: now}
		e.tick(now)
		e.tick(now.Add(4 * time.Minute))
		if !e.surplusValid || !e.surplusHeld {
			t.Fatalf("%s: Wert muss 4 min gelten", mode)
		}
		e.tick(now.Add(7 * time.Minute))
		if e.surplusValid {
			t.Fatalf("%s: nach 7 min ungueltig", mode)
		}
	}
}

// Ein kurzer Einbruch verzoegert den Start, setzt ihn aber nicht zurueck.
func TestStartTimerDip(t *testing.T) {
	s := newSim(t, config.ModePV)
	s.run(2000, 150*time.Second)
	s.run(500, 20*time.Second)
	if tg := s.run(2000, 30*time.Second); tg.Charge {
		t.Fatalf("Einbruch muss verzoegern: %+v", tg)
	}
	if tg := s.run(2000, 60*time.Second); !tg.Charge {
		t.Fatalf("Start nach kurzem Einbruch erwartet: %+v", tg)
	}
	// Nie starten, solange der Wert im selben Takt fehlt.
	s = newSim(t, config.ModePV)
	s.run(2000, 170*time.Second)
	s.in.SurplusValid = false
	if tg := s.run(0, 4*time.Minute); tg.Charge {
		t.Fatal("Start ohne gueltigen Wert")
	}
	s.in.SurplusValid = true
	if tg := s.run(2000, 30*time.Second); !tg.Charge {
		t.Fatalf("Zaehler muss in der Luecke stehen bleiben: %+v", tg)
	}
	s = newSim(t, config.ModePV)
	s.run(2000, 170*time.Second)
	s.in.SurplusValid = false
	s.run(0, 6*time.Minute)
	s.in.SurplusValid = true
	if tg := s.run(2000, 2*time.Minute); tg.Charge {
		t.Fatal("nach 5 min ohne Wert von vorn")
	}
}

func TestTargetKWNeverLocks(t *testing.T) {
	b := newSimBox(t)
	check := func(when, release string) {
		t.Helper()
		v := b.e.stateValues()
		if v["target_kw"] != "4.20" || v["release_kw"] != release {
			t.Fatalf("%s: target_kw=%s release_kw=%s", when, v["target_kw"], v["release_kw"])
		}
	}
	b.recommend(0)
	b.run(time.Minute)
	check("Pause", "0.00")
	b.pv = 1500
	b.recommend(1.5)
	b.run(8 * time.Minute)
	check("1-phasig", "1.38")
	b.e.settings.Stopped = true
	b.run(20 * time.Second)
	check("Stopp", "0.00")
	b.e.settings.Stopped, b.e.settings.Mode = false, config.ModeMax
	b.run(20 * time.Second)
	if v := b.e.stateValues()["target_kw"]; v != "11.04" {
		t.Fatalf("Max: %s", v)
	}
}

func TestKicksContinue(t *testing.T) {
	b := newSimBox(t)
	b.pv, b.noStart = 3000, true
	b.recommend(3)
	b.run(12 * time.Minute)
	if b.kicks != 4 {
		t.Fatalf("4 schnelle Versuche erwartet: %d", b.kicks)
	}
	b.mustLog("Warnung (seit 10 min): lädt trotz Einspeisung nicht: Wallbox startet nicht (wartet auf Start)")
	b.run(31 * time.Minute)
	if b.kicks != 6 {
		t.Fatalf("danach alle 15 min: %d", b.kicks)
	}
	b.noStart = false
	b.run(16 * time.Minute)
	if b.op != 3 {
		t.Fatal("Auto muss am Ende laden")
	}
	b.mustLog("Warnung beendet: Fahrzeug lädt")
	if v := b.e.stateValues()["warning"]; v != "-" {
		t.Fatalf("warning = %q", v)
	}
}

func TestBoxRebootRestoresLimits(t *testing.T) {
	b := newSimBox(t)
	b.pv = 2000
	b.recommend(2)
	b.run(12 * time.Minute)
	if b.op != 3 || b.circuit != [3]int{16, 0, 0} || b.dyn != 8 {
		t.Fatalf("1-phasig 8 A erwartet: op=%d %v %v", b.op, b.circuit, b.dyn)
	}
	// Box vergisst die fluechtigen Grenzen, Sonne passend zur Freigabe:
	// Der Regler will weiter 8 A, sendet also von sich aus nichts.
	b.dyn, b.circuit = 32, [3]int{40, 40, 40}
	b.run(20 * time.Second)
	if b.circuit != [3]int{16, 0, 0} || b.dyn > 16 {
		t.Fatalf("Grenzen nicht wiederhergestellt: %v %v", b.circuit, b.dyn)
	}
	b.mustLog("Stromkreis 16/0/0 A erneut, Box meldet 40/40/40 A")

	// In der Pause: 0 A muss ebenfalls wiederhergestellt werden.
	b.pv = 0
	b.recommend(0)
	b.run(10 * time.Minute)
	b.dyn = 32
	b.run(20 * time.Second)
	if b.dyn != 0 {
		t.Fatalf("Pause nicht wiederhergestellt: %v", b.dyn)
	}
	b.mustLog("Ladestrom 0 A erneut, Box meldet 32 A")

	// Box setzt nichts um: 5 schnelle Wiederholungen, dann alle 15 min.
	b.deaf, b.dyn = true, 32
	n := b.sends
	b.run(12 * time.Minute)
	if got := b.sends - n; got != 5 {
		t.Fatalf("5 Wiederholungen erwartet: %d", got)
	}
	b.run(30 * time.Minute)
	if got := b.sends - n; got < 6 || got > 7 {
		t.Fatalf("danach alle 15 min: %d", got)
	}

	// Ohne SignalR sind die Werte veraltet: nichts wiederholen.
	b.e.signalr = "disconnected"
	n = b.sends
	b.run(30 * time.Minute)
	if b.sends != n {
		t.Fatal("ohne Rueckmeldung nicht wiederholen")
	}
}

func TestSendErrorsBackOff(t *testing.T) {
	b := newSimBox(t)
	b.pv = 9000
	b.recommend(9)
	b.run(30 * time.Minute)
	if b.op != 3 || b.e.target.Phases != 3 {
		t.Fatalf("3-phasig erwartet: %+v", b.e.target)
	}
	b.fail = errors.New("HTTP 429")
	b.pv = 2000
	b.recommend(2)
	n := b.tries
	b.run(30 * time.Minute)
	if got := b.tries - n; got > 40 {
		t.Fatalf("zu viele Aufrufe bei Fehlern: %d in 30 min", got)
	}
	b.fail = nil
	b.run(6 * time.Minute)
	if b.dyn != 8 || b.circuit != [3]int{16, 0, 0} {
		t.Fatalf("nach dem Fehler 1-phasig 8 A erwartet: %v %v", b.dyn, b.circuit)
	}
}

// Schlaegt nur das Umschalten auf 1 Phase fehl, darf die Box den hoeheren
// 1-phasigen Strom nicht 3-phasig ziehen.
func TestCircuitErrorKeepsCurrentLow(t *testing.T) {
	b := newSimBox(t)
	e := b.e
	e.SetControl(&circuitFails{b})
	b.pv = 3500
	b.recommend(3.5)
	b.run(15 * time.Minute)
	if b.op != 3 || b.dyn > 6 || b.maxPower > 4140 {
		t.Fatalf("Stromkreis noch 3-phasig, aber %v A freigegeben (max. %v W)", b.dyn, b.maxPower)
	}
	e.SetControl(b)
	b.run(2 * time.Minute)
	if b.circuit != [3]int{16, 0, 0} || b.dyn != 15 {
		t.Fatalf("danach 15 A 1-phasig erwartet: %v %v", b.circuit, b.dyn)
	}
}

type circuitFails struct{ *simBox }

func (circuitFails) SetCircuitCurrent(context.Context, int, int, int) error {
	return errors.New("HTTP 500")
}

func TestDayLimitPausesThreePhase(t *testing.T) {
	s := newSim(t, config.ModePV)
	s.r.ctl.PhaseSwitchMaxDay = 1
	s.run(2500, 4*time.Minute)
	if tg := s.run(6000, 12*time.Minute); tg.Phases != 3 {
		t.Fatalf("3 Phasen erwartet: %+v", tg)
	}
	if tg := s.run(2500, 4*time.Minute); !tg.Charge || tg.Phases != 3 {
		t.Fatalf("bis zur Pause weiterladen: %+v", tg)
	}
	if tg := s.run(2500, 2*time.Minute); tg.Charge {
		t.Fatalf("Pause statt 4,1 kW aus dem Netz erwartet: %+v", tg)
	}
	if tg := s.run(2500, 6*time.Minute); !tg.Charge || tg.Phases != 1 {
		t.Fatalf("Neustart 1-phasig erwartet: %+v", tg)
	}
}

func TestModeSwitchesDoNotCount(t *testing.T) {
	s := newSim(t, config.ModePV)
	for i := 0; i < 8; i++ {
		s.in.Mode = config.ModePV
		s.run(2500, 15*time.Minute)
		if s.r.phases != 1 {
			t.Fatalf("Runde %d: 1 Phase im Modus PV erwartet", i)
		}
		s.in.Mode = config.ModeMax
		if tg := s.run(2500, time.Minute); tg.Phases != 3 {
			t.Fatalf("Max 3-phasig: %+v", tg)
		}
	}
	// Runden 2-7 schalten je einmal automatisch 3 -> 1, Max zaehlt nicht.
	if n := s.r.SwitchesToday(s.now); n > 7 {
		t.Fatalf("Moduswechsel gezaehlt: %d", n)
	}
}

func TestManualPhases(t *testing.T) {
	s := newSim(t, config.ModePV)
	s.run(2500, 4*time.Minute)
	s.in.Mode = config.ModeManual
	if tg := s.run(0, 0); tg.Phases != 3 || tg.Current != 10 || s.r.SwitchesToday(s.now) != 0 {
		t.Fatalf("Manuell 3-phasig, nicht gezaehlt: %+v", tg)
	}
	s.in.ManualPhases = 1 // set/phases = 1: kW wurden 1-phasig umgerechnet
	if tg := s.run(0, 0); tg.Phases != 1 {
		t.Fatalf("Manuell 1-phasig: %+v", tg)
	}
	s.in.ManualPhases, s.in.CanSwitch = 0, false
	if tg := s.run(0, 0); tg.Phases != 1 {
		t.Fatalf("ohne Umschaltung bleibt die Phasenzahl: %+v", tg)
	}
}

type retainedMsg struct{ fakeMsg }

func (retainedMsg) Retained() bool { return true }

func TestTestSurplus(t *testing.T) {
	b := newSimBox(t)
	b.house = 400
	b.recommend(0)
	for _, m := range []string{"300", "12000", "abc", "-5"} {
		b.e.testSurplusHandler(nil, fakeMsg{"x", m})
	}
	b.e.testSurplusHandler(nil, retainedMsg{fakeMsg{"x", "2000"}})
	if b.e.testW != 0 {
		t.Fatal("ungueltige oder retained Nachricht angenommen")
	}
	b.run(2 * time.Minute)
	b.e.setTestSurplus(b.now, 2000)
	b.run(5 * time.Minute)
	if b.op != 3 || b.circuit != [3]int{16, 0, 0} || !strings.HasPrefix(b.e.target.Reason, "Testüberschuss: ") {
		t.Fatalf("Test muss 1-phasig laden: op=%d %v %+v", b.op, b.circuit, b.e.target)
	}
	if v := b.e.stateValues(); v["test_surplus_w"] != "2000" || v["surplus_w"] != "2000" {
		t.Fatalf("Anzeige: %v %v", v["test_surplus_w"], v["surplus_w"])
	}
	b.run(9 * time.Minute)
	if b.op != 3 {
		t.Fatal("Test laeuft 15 min")
	}
	b.run(80 * time.Second)
	if b.e.target.Charge || b.dyn != 0 || b.e.testW != 0 {
		t.Fatalf("nach Ablauf sofort Pause: %+v", b.e.target)
	}
	b.mustLog("Testüberschuss abgelaufen")
	b.mustLog("Pause: Testüberschuss beendet")

	// Von Hand beendet, echter Ueberschuss reicht: laedt weiter.
	b.run(6 * time.Minute)
	b.pv = 3000
	b.recommend(3)
	b.e.setTestSurplus(b.now, 2000)
	b.run(5 * time.Minute)
	b.e.testSurplusHandler(nil, fakeMsg{"x", "0"})
	b.run(time.Minute)
	if !b.e.target.Charge || b.op != 3 {
		t.Fatalf("mit echtem Ueberschuss weiterladen: %+v", b.e.target)
	}
	if data, _ := os.ReadFile(b.paths.State); strings.Contains(string(data), "2000") {
		t.Fatal("Testueberschuss gespeichert")
	}
}

func TestWarning(t *testing.T) {
	b := newSimBox(t)
	b.pv = 3000
	b.recommend(3)
	b.e.settings.Stopped = true
	b.run(9 * time.Minute)
	if b.e.warning != "" {
		t.Fatal("Warnung zu frueh")
	}
	b.run(2 * time.Minute)
	if w := b.e.stateValues()["warning"]; w != "lädt trotz Einspeisung nicht: Loxone: Laden nicht erlaubt (Stopp)" {
		t.Fatalf("warning = %q", w)
	}
	b.e.settings.Stopped = false
	b.run(6 * time.Minute)
	if b.op != 3 || b.e.warning != "" {
		t.Fatalf("laedt wieder: op=%d %q", b.op, b.e.warning)
	}
	if n := strings.Count(b.log(), "Warnung"); n != 2 {
		t.Fatalf("je eine Zeile zu Beginn und Ende erwartet:\n%s", b.log())
	}
	// Kein Messwert
	b2 := newSimBox(t)
	b2.gridOn = false
	b2.run(11 * time.Minute)
	if !strings.Contains(b2.e.warning, "kein gültiger Überschuss: noch keine Empfehlung") {
		t.Fatalf("warning = %q", b2.e.warning)
	}
	// Nachts ohne Ueberschuss ist alles in Ordnung
	b3 := newSimBox(t)
	b3.house = 300
	b3.recommend(0)
	b3.run(30 * time.Minute)
	if b3.e.warning != "" {
		t.Fatalf("grundlose Warnung: %q", b3.e.warning)
	}
}

// Geschlossener Verlauf nach dem 28.12.: rund 2,3 kW Ueberschuss, die
// Waermepumpe (2,4 kW) springt kurz und dann lange an.
func TestDayWithHeatPump(t *testing.T) {
	b := newSimBox(t)
	b.e.cfg.Sources.SurplusMode = "grid"
	b.e.cfg.Charging.ReserveW = 0
	b.e.settings.BatteryPriority = false
	b.pv, b.house = 2700, 400
	b.run(2 * time.Minute)
	b.house = 2800 // 20 s vor dem Start
	b.run(20 * time.Second)
	b.house = 400
	b.run(4 * time.Minute)
	if b.op != 3 || b.circuit != [3]int{16, 0, 0} {
		t.Fatalf("Start trotz Einbruch erwartet: op=%d %v %s", b.op, b.circuit, b.e.target.Reason)
	}
	b.run(4 * time.Minute)
	if b.dyn != 10 {
		t.Fatalf("2,3 kW = 10 A 1-phasig, ist %v", b.dyn)
	}
	b.house = 2800
	b.run(time.Minute)
	if b.op != 3 || b.dyn != 6 {
		t.Fatalf("kurz: mit 6 A weiterladen: op=%d %v", b.op, b.dyn)
	}
	b.house = 400
	b.run(3 * time.Minute)
	if b.op != 3 || b.dyn != 10 {
		t.Fatalf("danach wieder 10 A: op=%d %v", b.op, b.dyn)
	}
	b.house = 2800
	b.run(5 * time.Minute)
	if !b.e.target.Charge {
		t.Fatal("Pause erst nach 5 min")
	}
	b.run(2 * time.Minute)
	if b.op != 2 || b.dyn != 0 {
		t.Fatalf("lang: Pause erwartet: op=%d %v", b.op, b.dyn)
	}
	b.run(13 * time.Minute)
	b.house = 400
	b.run(6 * time.Minute)
	if b.op != 3 || b.circuit != [3]int{16, 0, 0} {
		t.Fatalf("Neustart 1-phasig erwartet: op=%d %v", b.op, b.circuit)
	}
	if b.maxPower > 3700 {
		t.Fatalf("nie 3-phasig laden: %v W", b.maxPower)
	}
}

// Wie im Test vom 28.12. in UvH8: 1,8 kW fuer gut 11 min, danach Pause. Easee
// meldet die Sitzungsenergie gar nicht oder zwischendurch mit 0.
func TestSessionEnergySurvivesZero(t *testing.T) {
	kwh := func(b *simBox) float64 {
		f, _ := parseNumber(b.e.stateValues()["session_kwh"])
		return f
	}
	b := newSimBox(t)
	b.obs(obsSessionKWh, 0)
	b.e.setTestSurplus(b.now, 2000)
	b.run(20 * time.Minute)
	b.obs(obsSessionKWh, 0)
	if b.op != 2 {
		t.Fatalf("Pause erwartet: %d", b.op)
	}
	own := kwh(b)
	if own < 0.3 || own > 0.5 {
		t.Fatalf("ohne Wert der Box aus der Leistung rechnen: %v", own)
	}
	if _, ok := b.e.stateValues()["session_pv_share"]; !ok {
		t.Fatal("PV-Anteil muss erhalten bleiben")
	}
	b.obs(obsSessionKWh, 0.6)
	b.obs(obsSessionKWh, 0)
	if v := kwh(b); v != 0.6 {
		t.Fatalf("0 von Easee ignorieren: %v", v)
	}
	b.obs(obsOpMode, 0) // Box kurz offline
	b.obs(obsOpMode, 2)
	if v := kwh(b); v != 0.6 {
		t.Fatalf("offline ist kein Abstecken: %v", v)
	}
	b.obs(obsOpMode, 1)
	if v := kwh(b); v != 0.6 {
		t.Fatalf("nach dem Abstecken stehen lassen: %v", v)
	}
	b.obs(obsOpMode, 2)
	if v := kwh(b); v != 0 {
		t.Fatalf("Anstecken beginnt neue Ladung: %v", v)
	}
}
