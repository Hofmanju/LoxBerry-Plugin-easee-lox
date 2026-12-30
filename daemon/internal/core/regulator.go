package core

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"easeelox/internal/config"
)

// Der Regler entscheidet in jedem Takt, ob, mit wie viel Strom und mit wie
// vielen Phasen geladen werden soll. Er rechnet nur; ob das Ergebnis an die
// Wallbox geht (live) oder nur angezeigt und protokolliert wird
// (Trockenlauf), entscheidet die Engine.

// Ziel ist das Ergebnis eines Reglertakts.
type Target struct {
	Charge  bool    `json:"charge"`
	Current float64 `json:"current_a"` // 0 wenn Charge false
	Phases  int     `json:"phases"`    // 1 oder 3
	Reason  string  `json:"reason"`
}

// regInput sind die Werte, die der Regler pro Takt braucht.
type regInput struct {
	Now          time.Time
	Mode         int
	MinCurrent   int     // Vorgabe "Min. Ladeleistung" (state.json)
	Manual       float64 // Vorgabe "Manuell" in A, 0,1-A-Schritte (state.json)
	PhaseSetting int     // 0 automatisch, 1, 3
	Stopped      bool    // Loxone: Laden nicht erlaubt (set/allow = 0)
	CarConnected bool
	SurplusValid bool
	SurplusHeld  bool    // Messwert fehlt, letzter Ueberschuss gilt noch
	SurplusWhy   string  // warum der Ueberschuss ungueltig oder gehalten ist
	TestSurplus  bool    // Testueberschuss statt Messwert
	TestEnded    bool    // Testueberschuss eben beendet: ohne Ueberschuss sofort pausieren
	ManualPhases int     // set/phases fuer den Modus Manuell (1 = 1-phasig umgerechnet)
	Surplus      float64 // gemittelter Ueberschuss in W (inkl. aktueller Ladeleistung)
	SurplusNow   float64 // aktueller Wert; faellt er unter den Mittelwert, wird sofort abgesenkt
	BoostW       float64 // Hausspeicher-Zuschuss: so viel darf zur naechsten Ampere-Stufe fehlen
	// Recommend: Ueberschuss ist die Loxone-Empfehlung (+ Spielraum).
	// GuardNow: SurplusNow ist durch echten Netzbezug/Akku-Entladung
	// begrenzt (nicht nur durch eine kleinere Empfehlung).
	Recommend   bool
	GuardNow    bool
	BoxPhases   int  // von der Box gemeldet, 0 = unbekannt
	BoxMaxA     int  // Maximalstrom der Box (Observation 47), 0 = unbekannt
	BoxCharging bool // Box meldet "laedt" (opMode 3)
	// CanSwitch: Phasenwechsel moeglich. Im Live-Betrieb erst nach dem
	// Phasentest; im Trockenlauf wird er simuliert.
	CanSwitch bool

	// Zielladung (Modus 5)
	TargetSoC int // %
	TargetMin int // Uhrzeit in Minuten nach Mitternacht
	// Targets: Ladeziele aus dem Loxone-Wecker, nach Zeit sortiert (leer =
	// TargetSoC/TargetMin). TargetNone: Wecker ohne aktiven Eintrag.
	Targets     []alarmPlan
	TargetNone  bool
	CarSoC      float64 // %
	CarSoCValid bool
}

type regulator struct {
	ctl config.ControlConfig
	ch  config.ChargingConfig

	boxMax int // aus regInput, begrenzt maxCurrent

	active   bool // Auto war angesteckt, Zustand gueltig
	charging bool
	phases   int

	lackSince          time.Time // Pause im Modus PV
	recDownSince       time.Time // Empfehlung kleiner als der Strom (recDownHold)
	start              startTimer
	upSince, downSince time.Time // Phasenwechsel
	lastStop           time.Time
	// Startschub: Ladung beginnt mit vollem Strom (boostStart gesetzt),
	// bis die Box 30 s laedt oder StartBoostS um ist.
	boostStart, boostOK time.Time
	lastSwitch          time.Time
	switchDay           string
	switchesToday       int
	// lastMode: Modus im letzten Takt. Beim Wechsel in PV ohne Ueberschuss
	// sofort pausieren (die Pausen-Verzoegerung ist fuer Wolken gedacht).
	lastMode int

	// Zielladung: volle Leistung laeuft fuer targetNow (bis Ziel oder
	// Zielzeit) und der zuletzt errechnete Startzeitpunkt (fuer
	// Anzeige/Loxone).
	targetFull  bool
	targetNow   alarmPlan
	TargetStart time.Time
}

func newRegulator(ctl config.ControlConfig, ch config.ChargingConfig) *regulator {
	return &regulator{ctl: ctl, ch: ch}
}

func secs(n int) time.Duration { return time.Duration(n) * time.Second }

// held meldet, ob eine Bedingung seit mindestens d ununterbrochen gilt.
// since wird beim ersten Zutreffen gesetzt und beim Wegfall geloescht.
func held(cond bool, since *time.Time, now time.Time, d time.Duration) bool {
	if !cond {
		*since = time.Time{}
		return false
	}
	if since.IsZero() {
		*since = now
	}
	return now.Sub(*since) >= d
}

func (r *regulator) maxCurrent(p int) int {
	m := r.ch.MaxCurrent3P
	if p == 1 {
		m = r.ch.MaxCurrent1P
	}
	if r.boxMax >= r.ch.MinCurrent && r.boxMax < m {
		m = r.boxMax // mehr laesst die Box ohnehin nicht zu
	}
	return m
}

// wattsFor: Leistung bei a Ampere auf p Phasen.
func (r *regulator) wattsFor(a, p int) float64 {
	return float64(a * p * r.ch.Voltage)
}

func (r *regulator) ampsFor(w float64, p int) int {
	return int(math.Floor(w / float64(p*r.ch.Voltage)))
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// startTimer zaehlt die Wartezeit vor dem Start. Ein kurzer Einbruch zaehlt
// herunter, statt von vorn zu beginnen; ohne gueltigen Wert steht der Zaehler
// und verfaellt nach surplusHold.
type startTimer struct {
	have         time.Duration
	last         time.Time
	state        int // im letzten Takt: 1 genug, -1 zu wenig, 0 ungueltig
	invalidSince time.Time
}

func (s *startTimer) step(now time.Time, valid, enough bool, limit time.Duration) {
	if !s.last.IsZero() {
		dt := max(0, min(now.Sub(s.last), time.Minute))
		s.have = max(0, min(s.have+time.Duration(s.state)*dt, limit))
	}
	s.last = now
	expired := held(!valid, &s.invalidSince, now, surplusHold)
	switch {
	case expired:
		s.state, s.have = 0, 0
	case !valid:
		s.state = 0
	case enough:
		s.state = 1
	default:
		s.state = -1
	}
}

// dayLimit: heute sind keine automatischen Phasenwechsel mehr erlaubt.
func (r *regulator) dayLimit(now time.Time) bool {
	return r.ctl.PhaseSwitchMaxDay > 0 && r.SwitchesToday(now) >= r.ctl.PhaseSwitchMaxDay
}

func (r *regulator) switchAllowed(now time.Time) (bool, string) {
	if day := now.Format("2006-01-02"); day != r.switchDay {
		r.switchDay, r.switchesToday = day, 0
	}
	if r.dayLimit(now) {
		return false, fmt.Sprintf("heute schon %d Phasenwechsel", r.switchesToday)
	}
	if !r.lastSwitch.IsZero() && now.Sub(r.lastSwitch) < secs(r.ctl.PhaseSwitchLockS) {
		return false, "Sperre nach letztem Phasenwechsel"
	}
	return true, ""
}

// doSwitch: Wechsel der Phasenautomatik, zaehlt fuer Sperre und Tagesgrenze.
func (r *regulator) doSwitch(now time.Time, to int) {
	r.modeSwitch(to)
	r.lastSwitch = now
	r.switchesToday++
}

// modeSwitch: Wechsel, den der Lademodus verlangt. Er zaehlt nicht, sonst
// fehlen der Automatik nach einigen Moduswechseln die Phasenwechsel.
func (r *regulator) modeSwitch(to int) {
	r.phases = to
	r.upSince, r.downSince = time.Time{}, time.Time{}
}

// SwitchesToday fuer state/phase_switches_today.
func (r *regulator) SwitchesToday(now time.Time) int {
	if now.Format("2006-01-02") != r.switchDay {
		return 0
	}
	return r.switchesToday
}

// boostHold: so lange muss die Box laden, bis der Startschub endet.
const boostHold = 30 * time.Second

// step rechnet einen Takt. events sind Zeilen fuer das Protokoll.
func (r *regulator) step(in regInput) (Target, []string) {
	was := r.charging
	t, ev := r.decide(in)
	if t.Charge {
		r.start = startTimer{}
	}
	usesSurplus := in.Mode != config.ModeMax && in.Mode != config.ModeManual && !r.targetFull
	if usesSurplus && in.CarConnected && !in.Stopped {
		if in.SurplusHeld {
			t.Reason += " (letzter Wert, " + in.SurplusWhy + ")"
		}
		if in.TestSurplus {
			t.Reason = "Testüberschuss: " + t.Reason
		}
	}
	if !t.Charge {
		r.boostStart, r.boostOK = time.Time{}, time.Time{}
	} else {
		if !was && r.ctl.StartBoostS > 0 && !in.BoxCharging {
			r.boostStart, r.boostOK = in.Now, time.Time{}
		}
		if !r.boostStart.IsZero() {
			done := held(in.BoxCharging, &r.boostOK, in.Now, boostHold) ||
				in.Now.Sub(r.boostStart) >= secs(r.ctl.StartBoostS)
			if done {
				r.boostStart, r.boostOK = time.Time{}, time.Time{}
				ev = append(ev, "Startschub beendet, regle auf "+t.Reason)
			} else if m := float64(r.maxCurrent(t.Phases)); t.Current < m {
				t.Current = m
				t.Reason = "Startschub mit vollem Strom, bis das Fahrzeug lädt (dann " + t.Reason + ")"
			}
		}
	}
	return t, ev
}

const noSurplusText = "kein gültiger Überschuss"

const (
	// recDownHold: so lange muss die Loxone-Empfehlung kleiner bleiben,
	// bevor der Strom deswegen sinkt.
	recDownHold = 20 * time.Second
	// recRestartStable: nach einer Pause muss die Empfehlung so lange
	// ohne Einbruch reichen, bevor wieder gestartet wird.
	recRestartStable = 2 * time.Minute
)

// Boosting meldet, ob gerade der Startschub laeuft.
func (r *regulator) Boosting() bool { return !r.boostStart.IsZero() }

func (r *regulator) decide(in regInput) (Target, []string) {
	var ev []string
	r.boxMax = in.BoxMaxA
	if !in.CarConnected {
		if r.active {
			r.reset()
		}
		return Target{Phases: r.startPhases(in), Reason: "kein Fahrzeug angesteckt"}, nil
	}
	if !r.active {
		r.active = true
		r.phases = r.startPhases(in)
		if in.BoxCharging && in.BoxPhases == 1 && in.PhaseSetting != 3 {
			// Dienst mitten in einer 1-phasigen Ladung gestartet: dabei bleiben.
			r.phases = 1
		}
	}

	modeChanged := r.lastMode != 0 && r.lastMode != in.Mode
	r.lastMode = in.Mode

	if in.Stopped {
		// Stopp-Knopf oder App-Pause im Loxone-Wallbox-Baustein: in jedem
		// Modus sofort unterbrechen. Startet danach wie eine neue Ladung.
		r.charging = false
		r.start, r.lackSince = startTimer{}, time.Time{}
		return Target{Phases: r.phases, Reason: "Loxone: Laden nicht erlaubt (Stopp)"}, ev
	}

	fixed := in.PhaseSetting == 1 || in.PhaseSetting == 3
	if fixed && r.phases != in.PhaseSetting {
		r.phases = in.PhaseSetting
		ev = append(ev, fmt.Sprintf("Phasen fest auf %d (Vorgabe)", in.PhaseSetting))
	}

	if in.Mode == config.ModeTarget {
		return r.decideTarget(in, fixed, modeChanged, ev)
	}
	r.targetFull = false
	return r.decideMode(in, fixed, modeChanged, ev)
}

func (r *regulator) decideMode(in regInput, fixed, modeChanged bool, ev []string) (Target, []string) {
	switch in.Mode {
	case config.ModeMax:
		if !fixed && r.phases != 3 && in.CanSwitch {
			r.modeSwitch(3)
			ev = append(ev, "Phasenwechsel 1 → 3 (Max. Ladeleistung)")
		}
		r.charging = true
		c := float64(r.maxCurrent(r.phases))
		return Target{Charge: true, Current: c, Phases: r.phases, Reason: "Max. Ladeleistung"}, ev

	case config.ModeManual:
		if in.Manual <= 0 {
			// Loxone gibt 0 kW vor: sofort unterbrechen.
			r.charging = false
			return Target{Phases: r.phases, Reason: "Manuell 0 kW: Pause"}, ev
		}
		// Gleiche Phasenzahl wie bei der Umrechnung von set/manual_kw.
		want := 3
		if in.ManualPhases == 1 {
			want = 1
		}
		if !fixed && in.CanSwitch && r.phases != want {
			ev = append(ev, fmt.Sprintf("Phasenwechsel %d → %d (Manuell)", r.phases, want))
			r.modeSwitch(want)
		}
		r.charging = true
		c := math.Min(math.Max(in.Manual, float64(r.ch.MinCurrent)), float64(r.maxCurrent(r.phases)))
		return Target{Charge: true, Current: c, Phases: r.phases, Reason: fmt.Sprintf("Manuell %s A", fmtA(c))}, ev
	}

	// Modus 1 (PV) und 2 (Min + PV)
	surplus, reason := in.Surplus, ""
	if !in.SurplusValid {
		surplus, reason = 0, noSurplusText
		if in.SurplusWhy != "" {
			reason += ": " + in.SurplusWhy
		}
	} else {
		// Hausspeicher-Zuschuss: der Heimspeicher gibt bis BoostW dazu.
		surplus += in.BoostW
	}

	// Phasenautomatik nur im Modus PV. Min. Ladeleistung bleibt 3-phasig
	// (Mindestleistung wie in Loxone eingestellt). Seit dem Test 16.12.
	// klappen beide Richtungen auch mitten in der Ladung.
	if !fixed && in.CanSwitch && in.Mode == config.ModeMin && r.phases != 3 {
		r.modeSwitch(3)
		ev = append(ev, "Phasenwechsel 1 → 3 (Min. Ladeleistung)")
	}
	if !fixed && in.CanSwitch && in.Mode == config.ModePV {
		if !r.charging {
			// Vor dem Start einfach die passende Phasenzahl waehlen.
			want := 1
			if surplus >= float64(r.ctl.To3PhaseW) {
				want = 3
			}
			r.phases = want
			r.upSince, r.downSince = time.Time{}, time.Time{}
		} else if r.phases == 1 {
			r.downSince = time.Time{}
			if held(surplus >= float64(r.ctl.To3PhaseW), &r.upSince, in.Now, secs(r.ctl.To3PhaseDelayS)) {
				if ok, why := r.switchAllowed(in.Now); ok {
					r.doSwitch(in.Now, 3)
					ev = append(ev, fmt.Sprintf("Phasenwechsel 1 → 3 (Überschuss %.0f W ≥ %d W seit %d s)", surplus, r.ctl.To3PhaseW, r.ctl.To3PhaseDelayS))
				} else if reason == "" {
					reason = "1 → 3 gesperrt: " + why
				}
			}
		} else {
			r.upSince = time.Time{}
			if held(surplus < float64(r.ctl.To1PhaseW), &r.downSince, in.Now, secs(r.ctl.To1PhaseDelayS)) {
				if ok, why := r.switchAllowed(in.Now); ok {
					r.doSwitch(in.Now, 1)
					ev = append(ev, fmt.Sprintf("Phasenwechsel 3 → 1 (Überschuss %.0f W < %d W seit %d s)", surplus, r.ctl.To1PhaseW, r.ctl.To1PhaseDelayS))
				} else if reason == "" {
					reason = "3 → 1 gesperrt: " + why
				}
			}
		}
	}

	p := r.phases
	maxA := r.maxCurrent(p)
	// Absenken schnell: der kleinere Wert aus Mittel und aktuellem Wert
	// bestimmt den Strom. Erhoehen nur ueber den Mittelwert.
	// Mit der Loxone-Empfehlung als Quelle zaehlt eine kleinere Empfehlung
	// erst, wenn sie recDownHold lang kleiner bleibt (sie springt oft nur
	// kurz); echter Netzbezug/Akku-Entladung (GuardNow) senkt sofort ab.
	pvW := surplus
	low := in.SurplusValid && in.SurplusNow+in.BoostW < pvW
	if in.Recommend && !in.GuardNow {
		low = held(low, &r.recDownSince, in.Now, recDownHold)
	} else {
		r.recDownSince = time.Time{}
	}
	if low {
		pvW = in.SurplusNow + in.BoostW
	}
	pvA := r.ampsFor(pvW, p)

	if in.Mode == config.ModeMin {
		r.charging = true
		c := clampInt(pvA, in.MinCurrent, maxA)
		if !in.SurplusValid && strings.HasPrefix(reason, noSurplusText) {
			reason = fmt.Sprintf("Mindeststrom %d A (ohne gültigen Überschuss)", in.MinCurrent)
		}
		if reason == "" {
			if pvA > in.MinCurrent {
				reason = fmt.Sprintf("Mindeststrom + Überschuss (%.0f W)", surplus)
			} else {
				reason = fmt.Sprintf("Mindeststrom %d A", in.MinCurrent)
			}
		}
		return Target{Charge: true, Current: float64(c), Phases: p, Reason: reason}, ev
	}

	// Modus PV-Ueberschuss
	need := r.wattsFor(r.ch.MinCurrent, p)
	if !fixed && in.CanSwitch && p == 3 && in.Mode == config.ModePV {
		// Erst auf 1 Phase zurueck (Phasenwechsel oben), nicht pausieren.
		// Beides geht nicht, wenn heute kein Wechsel mehr erlaubt ist oder
		// der Testueberschuss endet: dann Pause, Neustart 1-phasig.
		if !(r.charging && (r.dayLimit(in.Now) || in.TestEnded)) {
			need = r.wattsFor(r.ch.MinCurrent, 1)
		}
	}
	enough := surplus >= need
	if !r.charging {
		r.lackSince = time.Time{}
		locked := !r.lastStop.IsZero() && in.Now.Sub(r.lastStop) < secs(r.ctl.RestartLockS)
		delay := secs(r.ctl.StartDelayS)
		startOK := enough
		if in.Recommend && !r.lastStop.IsZero() {
			// Neustart nach einer Pause erst, wenn die Empfehlung
			// recRestartStable lang reicht; ein Einbruch beginnt von vorn.
			delay = max(delay, recRestartStable)
			startOK = enough && in.SurplusValid && in.SurplusNow >= need
		}
		r.start.step(in.Now, in.SurplusValid, startOK, delay)
		if !startOK && in.Recommend && !r.lastStop.IsZero() {
			r.start.have = 0
		}
		enough = startOK
		if in.SurplusValid && enough && r.start.have >= delay && !locked {
			r.charging = true
			ev = append(ev, fmt.Sprintf("Start: Überschuss %.0f W reicht für %d A auf %d Phase(n)", surplus, r.ch.MinCurrent, p))
		} else {
			if reason == "" {
				switch {
				case !enough:
					reason = fmt.Sprintf("wartet auf Überschuss (%.0f von %.0f W)", surplus, need)
				case locked:
					reason = "Neustart-Sperre nach Pause"
				default:
					reason = fmt.Sprintf("Überschuss reicht, Start in %.0f s", (delay - r.start.have).Seconds())
				}
			}
			return Target{Charge: false, Phases: p, Reason: reason}, ev
		}
	} else {
		atOnce := modeChanged || in.TestEnded
		if (atOnce && !enough) || held(!enough, &r.lackSince, in.Now, secs(r.ctl.StopDelayS)) {
			r.charging = false
			r.lastStop = in.Now
			r.lackSince = time.Time{}
			if in.TestEnded {
				ev = append(ev, fmt.Sprintf("Pause: Testüberschuss beendet, Überschuss %.0f W unter %.0f W", surplus, need))
			} else if modeChanged {
				ev = append(ev, fmt.Sprintf("Pause: Wechsel auf PV-Überschuss, Überschuss %.0f W unter %.0f W", surplus, need))
			} else {
				ev = append(ev, fmt.Sprintf("Pause: Überschuss %.0f W seit %d s unter %.0f W", surplus, r.ctl.StopDelayS, need))
			}
			if reason == "" {
				reason = "pausiert, zu wenig Überschuss"
			}
			return Target{Charge: false, Phases: p, Reason: reason}, ev
		}
	}
	c := clampInt(pvA, r.ch.MinCurrent, maxA)
	if reason == "" {
		if !enough {
			reason = fmt.Sprintf("Überschuss zu klein, Pause nach %d s", r.ctl.StopDelayS)
		} else {
			reason = fmt.Sprintf("PV-Überschuss %.0f W", surplus)
		}
	}
	return Target{Charge: true, Current: float64(c), Phases: p, Reason: reason}, ev
}

// nextDeadline: naechstes Auftreten der Uhrzeit (Minuten nach Mitternacht)
// nach now, in der lokalen Zeit von now.
func nextDeadline(now time.Time, min int) time.Time {
	y, m, d := now.Date()
	t := time.Date(y, m, d, min/60, min%60, 0, 0, now.Location())
	if !t.After(now) {
		t = t.AddDate(0, 0, 1)
	}
	return t
}

// planStart: wann muss mit voller Leistung (3 Phasen) begonnen werden, um
// bis deadline von soc auf target % zu kommen?
func (r *regulator) planStart(soc float64, target int, deadline time.Time) time.Time {
	needKWh := (float64(target) - soc) / 100 * r.ch.CarCapacityKWh
	if needKWh <= 0 {
		return deadline
	}
	eff := r.ch.ChargeEfficiency
	if eff <= 0.3 || eff > 1 {
		eff = 0.9
	}
	// Das Fahrzeug zieht bei 15 A Freigabe ~13,8 A (Test 14.12.), daher
	// zusaetzlich 10 % Abschlag auf die Box-Leistung.
	kw := r.wattsFor(r.maxCurrent(3), 3) / 1000 * 0.9 * eff
	if kw < 1 {
		kw = 1
	}
	h := needKWh / kw
	return deadline.Add(-time.Duration(h*float64(time.Hour)) - time.Duration(r.ch.TargetBufferMin)*time.Minute)
}

// targetGap: beginnt das naechste Ziel so bald nach dem letzten, wird ohne
// Pause mit voller Leistung weitergeladen.
const targetGap = 30 * time.Minute

// pickTarget waehlt aus allen Ladezielen das, nach dem sich die Ladung jetzt
// richtet, und nennt den spaetesten Start dafuer. Es gewinnt das offene Ziel
// mit dem fruehesten Start; damit werden auch alle anderen rechtzeitig
// erreicht. Ziele spaeterer Tage zaehlen erst, wenn ihr Start faellig ist.
// Ist nichts offen oder der SoC unbekannt: hoechstes Ziel des naechsten Tages.
func (r *regulator) pickTarget(in regInput) (alarmPlan, time.Time) {
	ts := in.Targets
	if len(ts) == 0 {
		ts = []alarmPlan{{At: nextDeadline(in.Now, in.TargetMin), SoC: in.TargetSoC}}
	}
	open := func(p alarmPlan) bool { return !in.CarSoCValid || in.CarSoC < float64(p.SoC) }
	if r.targetFull {
		for _, p := range ts {
			if p.At.Equal(r.targetNow.At) && p.SoC == r.targetNow.SoC && open(p) {
				return p, r.TargetStart
			}
		}
	}
	var best alarmPlan
	var bestStart time.Time
	if in.CarSoCValid {
		for _, p := range ts {
			if !open(p) {
				continue
			}
			start := r.planStart(in.CarSoC, p.SoC, p.At)
			if !sameDay(p.At, ts[0].At) && in.Now.Before(start) {
				continue
			}
			if best.At.IsZero() || start.Before(bestStart) || (start.Equal(bestStart) && p.SoC > best.SoC) {
				best, bestStart = p, start
			}
		}
		if !best.At.IsZero() {
			return best, bestStart
		}
	}
	best = ts[0]
	for _, p := range ts {
		if sameDay(p.At, best.At) && p.SoC > best.SoC {
			best = p
		}
	}
	return best, time.Time{}
}

// decideTarget: Zielladung. Bis zum errechneten Start laedt das Fahrzeug
// wie im Modus PV-Ueberschuss, danach mit voller Leistung (auch aus dem
// Netz), bis das Ziel oder die Zielzeit erreicht ist.
func (r *regulator) decideTarget(in regInput, fixed, modeChanged bool, ev []string) (Target, []string) {
	if in.TargetNone {
		r.targetFull = false
		r.TargetStart = time.Time{}
		pin := in
		pin.Mode = config.ModePV
		t, ev := r.decideMode(pin, fixed, modeChanged, ev)
		t.Reason = "Zielladung: kein aktiver Weckeintrag, PV: " + t.Reason
		return t, ev
	}
	// Laufende Volladung: Zielzeit oder Ziel erreicht?
	wasFull, ended := r.targetFull, ""
	if r.targetFull && !in.Now.Before(r.targetNow.At) {
		r.targetFull = false
		ended = "Zielzeit " + r.targetNow.At.Format("15:04") + " erreicht"
		if in.CarSoCValid {
			ended += fmt.Sprintf(", Fahrzeug bei %.0f %% (Ziel %d %%)", in.CarSoC, r.targetNow.SoC)
		}
	} else if r.targetFull && in.CarSoCValid && in.CarSoC >= float64(r.targetNow.SoC) {
		r.targetFull = false
		ended = fmt.Sprintf("Ziel %d %% erreicht (%.0f %%)", r.targetNow.SoC, in.CarSoC)
	}
	plan, start := r.pickTarget(in)
	clock := plan.At.Format("15:04")
	if plan.At.Sub(in.Now) > 24*time.Hour {
		clock = weekdayDE[plan.At.Weekday()] + " " + clock
	}
	goal := fmt.Sprintf("%d %% bis %s", plan.SoC, clock)
	if !in.CarSoCValid {
		// Ohne SoC laesst sich nicht planen: sicherheitshalber Mindeststrom
		// plus Ueberschuss.
		if ended != "" {
			ev = append(ev, "Zielladung: "+ended)
		}
		r.TargetStart = time.Time{}
		pin := in
		pin.Mode = config.ModeMin
		t, ev := r.decideMode(pin, fixed, modeChanged, ev)
		t.Reason = "Zielladung ohne Fahrzeug-SoC, daher " + t.Reason
		return t, ev
	}
	if in.CarSoC >= float64(plan.SoC) {
		// Alle Ziele erreicht.
		r.targetFull = false
		if ended != "" {
			ev = append(ev, "Zielladung: "+ended+", weiter nur mit PV-Überschuss")
		}
		r.TargetStart = time.Time{}
		pin := in
		pin.Mode = config.ModePV
		t, ev := r.decideMode(pin, fixed, modeChanged, ev)
		t.Reason = fmt.Sprintf("Ziel %d %% erreicht, PV: %s", plan.SoC, t.Reason)
		return t, ev
	}
	same := r.targetFull && plan.At.Equal(r.targetNow.At) && plan.SoC == r.targetNow.SoC
	if !same {
		r.TargetStart = start
		due := in.Now
		if wasFull {
			due = due.Add(targetGap)
		}
		r.targetFull = !start.After(due)
		r.targetNow = plan
		switch {
		case r.targetFull && ended != "":
			ev = append(ev, "Zielladung: "+ended+", weiter mit voller Leistung: "+goal)
		case r.targetFull && wasFull:
			ev = append(ev, "Zielladung: Ziel geändert auf "+goal)
		case r.targetFull:
			ev = append(ev, fmt.Sprintf("Zielladung: Start mit voller Leistung (Fahrzeug %.0f %%, Ziel %s)", in.CarSoC, goal))
		case ended != "":
			ev = append(ev, fmt.Sprintf("Zielladung: %s, nächstes Ziel %s, Netz ab %s", ended, goal, start.Format("15:04")))
		case wasFull:
			ev = append(ev, fmt.Sprintf("Zielladung: Ziel geändert auf %s, Netz ab %s", goal, start.Format("15:04")))
		}
	}
	if r.targetFull {
		if !fixed && r.phases != 3 && in.CanSwitch {
			r.modeSwitch(3)
			ev = append(ev, "Phasenwechsel 1 → 3 (Zielladung)")
		}
		r.charging = true
		c := float64(r.maxCurrent(r.phases))
		return Target{Charge: true, Current: c, Phases: r.phases, Reason: fmt.Sprintf("Zielladung %s: volle Leistung (Fahrzeug %.0f %%)", goal, in.CarSoC)}, ev
	}
	pin := in
	pin.Mode = config.ModePV
	t, ev := r.decideMode(pin, fixed, modeChanged, ev)
	t.Reason = fmt.Sprintf("Zielladung %s, Netz ab %s: %s", goal, start.Format("15:04"), t.Reason)
	return t, ev
}

var weekdayDE = [...]string{"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"}

// fmtA: Ampere mit hoechstens einer Nachkommastelle, deutsch (7 / 7,5).
func fmtA(a float64) string {
	s := strconv.FormatFloat(math.Round(a*10)/10, 'f', -1, 64)
	return strings.Replace(s, ".", ",", 1)
}

func (r *regulator) startPhases(in regInput) int {
	if in.PhaseSetting == 1 || in.PhaseSetting == 3 {
		return in.PhaseSetting
	}
	if in.CanSwitch {
		// Neue Sitzung: die Box kann wieder 3 Phasen (Stromkreis wird beim
		// Abstecken freigegeben). Mit 3 Phasen starten, dann herunterregeln.
		return 3
	}
	if in.BoxPhases == 1 || in.BoxPhases == 3 {
		return in.BoxPhases
	}
	if r.phases == 1 || r.phases == 3 {
		return r.phases
	}
	return 3
}

func (r *regulator) reset() {
	keepSwitch, keepDay, keepCount := r.lastSwitch, r.switchDay, r.switchesToday
	*r = regulator{ctl: r.ctl, ch: r.ch, phases: r.phases}
	r.lastSwitch, r.switchDay, r.switchesToday = keepSwitch, keepDay, keepCount
}
