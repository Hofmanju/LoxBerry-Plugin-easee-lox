package core

import (
	"math"
	"time"

	"easeelox/internal/config"
)

// Prognose der Zielladung fuer das Dashboard. Reine Anzeige: liest den
// Zustand des Reglers und aendert nichts daran.

const (
	planOff     = "off"     // Regler aus
	planNone    = "none"    // kein aktiver Weckeintrag
	planNoSoC   = "no_soc"  // Fahrzeug-SoC unbekannt, Start nicht planbar
	planReached = "reached" // Ziel schon erreicht
	planPlanned = "planned" // Start mit voller Leistung liegt fest
	planRunning = "running" // volle Leistung laeuft
)

// livePlan: naechstes Ladeziel und errechneter Start mit voller Leistung.
// Auch in anderen Modi und ohne Fahrzeug gefuellt; ob es gilt, zeigen Modus
// und car_connected.
type livePlan struct {
	State string `json:"state"`
	SoC   int    `json:"soc,omitempty"`
	At    string `json:"at,omitempty"`    // "07:30", "morgen 07:30", "Mo 07:30"
	Start string `json:"start,omitempty"` // ebenso
	// StartInMin: Minuten bis zum Start, 0 oder kleiner = faellig.
	StartInMin *int `json:"start_in_min,omitempty"`
}

func (r *regulator) forecast(in regInput) livePlan {
	if in.TargetNone {
		return livePlan{State: planNone}
	}
	plan, start := r.pickTarget(in)
	p := livePlan{SoC: plan.SoC, At: whenText(in.Now, plan.At)}
	switch {
	case !in.CarSoCValid:
		p.State = planNoSoC
		return p
	case in.CarSoC >= float64(plan.SoC) || start.IsZero():
		p.State = planReached
		return p
	}
	p.State = planPlanned
	if r.targetFull && in.Mode == config.ModeTarget {
		p.State = planRunning
	}
	p.Start = whenText(in.Now, start)
	if start.Before(in.Now) {
		p.Start = start.Format("15:04")
	}
	m := int(math.Ceil(start.Sub(in.Now).Round(time.Second).Minutes()))
	p.StartInMin = &m
	return p
}
