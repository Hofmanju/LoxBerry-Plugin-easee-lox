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
	Surplus      float64 // gemittelter Ueberschuss in W (inkl. aktueller Ladeleistung)
	SurplusNow   float64 // aktueller Wert; faellt er unter den Mittelwert, wird sofort abgesenkt
	BoostW       float64 // Hausspeicher-Zuschuss: so viel darf zur naechsten Ampere-Stufe fehlen
	BoxPhases    int     // von der Box gemeldet, 0 = unbekannt
	BoxMaxA      int     // Maximalstrom der Box (Observation 47), 0 = unbekannt
	BoxCharging  bool    // Box meldet "laedt" (opMode 3)
	// CanSwitch: Phasenwechsel moeglich. Im Live-Betrieb erst nach dem
	// Phasentest; im Trockenlauf wird er simuliert.
	CanSwitch bool
}

type regulator struct {
	ctl config.ControlConfig
	ch  config.ChargingConfig

	boxMax int // aus regInput, begrenzt maxCurrent

	active   bool // Auto war angesteckt, Zustand gueltig
	charging bool
	phases   int

	enoughSince, lackSince time.Time // Start/Pause im Modus PV
	upSince, downSince     time.Time // Phasenwechsel
	lastStop               time.Time
	// Startschub: Ladung beginnt mit vollem Strom (boostStart gesetzt),
	// bis die Box 30 s laedt oder StartBoostS um ist.
	boostStart, boostOK time.Time
	lastSwitch    time.Time
	switchDay     string
	switchesToday int
	// lastMode: Modus im letzten Takt. Beim Wechsel in PV ohne Ueberschuss
	// sofort pausieren (die Pausen-Verzoegerung ist fuer Wolken gedacht).
	lastMode int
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

func (r *regulator) switchAllowed(now time.Time) (bool, string) {
	if day := now.Format("2006-01-02"); day != r.switchDay {
		r.switchDay, r.switchesToday = day, 0
	}
	if r.ctl.PhaseSwitchMaxDay > 0 && r.switchesToday >= r.ctl.PhaseSwitchMaxDay {
		return false, fmt.Sprintf("heute schon %d Phasenwechsel", r.switchesToday)
	}
	if !r.lastSwitch.IsZero() && now.Sub(r.lastSwitch) < secs(r.ctl.PhaseSwitchLockS) {
		return false, "Sperre nach letztem Phasenwechsel"
	}
	return true, ""
}

func (r *regulator) doSwitch(now time.Time, to int) {
	r.phases = to
	r.lastSwitch = now
	r.switchesToday++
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
		r.enoughSince, r.lackSince = time.Time{}, time.Time{}
		return Target{Phases: r.phases, Reason: "Loxone: Laden nicht erlaubt (Stopp)"}, ev
	}

	fixed := in.PhaseSetting == 1 || in.PhaseSetting == 3
	if fixed && r.phases != in.PhaseSetting {
		r.phases = in.PhaseSetting
		ev = append(ev, fmt.Sprintf("Phasen fest auf %d (Vorgabe)", in.PhaseSetting))
	}

	switch in.Mode {
	case config.ModeMax:
		if !fixed && r.phases != 3 && in.CanSwitch {
			r.doSwitch(in.Now, 3)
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
		r.charging = true
		c := math.Min(math.Max(in.Manual, float64(r.ch.MinCurrent)), float64(r.maxCurrent(r.phases)))
		return Target{Charge: true, Current: c, Phases: r.phases, Reason: fmt.Sprintf("Manuell %s A", fmtA(c))}, ev
	}

	// Modus 1 (PV) und 2 (Min + PV)
	surplus, reason := in.Surplus, ""
	if !in.SurplusValid {
		surplus, reason = 0, "kein gültiger Überschuss"
	} else {
		// Hausspeicher-Zuschuss: der Heimspeicher gibt bis BoostW dazu.
		surplus += in.BoostW
	}

	// Phasenautomatik nur im Modus PV. Min. Ladeleistung bleibt 3-phasig
	// (Mindestleistung wie in Loxone eingestellt). Seit dem Test 16.12.
	// klappen beide Richtungen auch mitten in der Ladung.
	if !fixed && in.CanSwitch && in.Mode == config.ModeMin && r.phases != 3 {
		r.doSwitch(in.Now, 3)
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
	pvW := surplus
	if in.SurplusValid && in.SurplusNow+in.BoostW < pvW {
		pvW = in.SurplusNow + in.BoostW
	}
	pvA := r.ampsFor(pvW, p)

	if in.Mode == config.ModeMin {
		r.charging = true
		c := clampInt(pvA, in.MinCurrent, maxA)
		if !in.SurplusValid && strings.HasPrefix(reason, "kein gültiger") {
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
		need = r.wattsFor(r.ch.MinCurrent, 1)
	}
	enough := surplus >= need
	if !r.charging {
		r.lackSince = time.Time{}
		locked := !r.lastStop.IsZero() && in.Now.Sub(r.lastStop) < secs(r.ctl.RestartLockS)
		if held(enough, &r.enoughSince, in.Now, secs(r.ctl.StartDelayS)) && !locked {
			r.charging = true
			r.enoughSince = time.Time{}
			ev = append(ev, fmt.Sprintf("Start: Überschuss %.0f W reicht für %d A auf %d Phase(n)", surplus, r.ch.MinCurrent, p))
		} else {
			if reason == "" {
				switch {
				case !enough:
					reason = fmt.Sprintf("wartet auf Überschuss (%.0f von %.0f W)", surplus, need)
				case locked:
					reason = "Neustart-Sperre nach Pause"
				default:
					reason = fmt.Sprintf("Überschuss reicht, Start nach %d s", r.ctl.StartDelayS)
				}
			}
			return Target{Charge: false, Phases: p, Reason: reason}, ev
		}
	} else {
		r.enoughSince = time.Time{}
		if (modeChanged && !enough) || held(!enough, &r.lackSince, in.Now, secs(r.ctl.StopDelayS)) {
			r.charging = false
			r.lastStop = in.Now
			r.lackSince = time.Time{}
			if modeChanged {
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
