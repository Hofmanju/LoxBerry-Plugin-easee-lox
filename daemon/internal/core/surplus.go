package core

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"easeelox/internal/config"
)

// parseSource liest einen Zahlenwert aus einem MQTT-Payload. Ohne JSONKey
// muss der Payload selbst eine Zahl sein (Komma als Dezimaltrenner wird
// akzeptiert), mit JSONKey wird der Pfad (Punkte trennen Ebenen) in einem
// JSON-Objekt gesucht. Danach Factor und Invert anwenden.
func parseSource(src config.Source, payload []byte) (float64, error) {
	var v float64
	key := strings.TrimSpace(src.JSONKey)
	if key == "" {
		f, err := parseNumber(strings.TrimSpace(string(payload)))
		if err != nil {
			return 0, err
		}
		v = f
	} else {
		var doc any
		if err := json.Unmarshal(payload, &doc); err != nil {
			return 0, fmt.Errorf("kein JSON: %w", err)
		}
		cur := doc
		for _, part := range strings.Split(key, ".") {
			m, ok := cur.(map[string]any)
			if !ok {
				return 0, fmt.Errorf("JSON-Feld %q nicht gefunden", key)
			}
			if cur, ok = m[part]; !ok {
				return 0, fmt.Errorf("JSON-Feld %q nicht gefunden", key)
			}
		}
		switch t := cur.(type) {
		case float64:
			v = t
		case string:
			f, err := parseNumber(t)
			if err != nil {
				return 0, err
			}
			v = f
		case bool:
			if t {
				v = 1
			}
		default:
			return 0, fmt.Errorf("JSON-Feld %q ist keine Zahl", key)
		}
	}
	f := src.Factor
	if f == 0 {
		f = 1
	}
	v *= f
	if src.Invert {
		v = -v
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("ungueltiger Wert")
	}
	return v, nil
}

func parseNumber(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("leerer Wert")
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f, nil
	}
	if f, err := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64); err == nil {
		return f, nil
	}
	switch strings.ToLower(s) {
	case "true", "on":
		return 1, nil
	case "false", "off":
		return 0, nil
	}
	return 0, fmt.Errorf("%q ist keine Zahl", s)
}

// SurplusInput sind die Messwerte fuer eine Ueberschussberechnung. Die
// Vorzeichen sind bereits normiert: GridW > 0 = Bezug, BatteryW > 0 = Laden.
type SurplusInput struct {
	GridW        float64
	WallboxW     float64
	BatteryW     float64
	BatteryValid bool // Batterieleistung vorhanden und aktuell
	BatterySoC   float64
	SoCValid     bool
	ReserveW     float64
	// BoostW: Akku-Zuschuss (nur ueber der Zuschuss-Schwelle gesetzt). Eine
	// Entladung bis zu dieser Hoehe zaehlt nicht als fehlender Ueberschuss,
	// die Reserve entfaellt.
	BoostW float64
}

// BatteryPolicy: Vorrang-Schalter, Schwelle und Hysterese in %.
type BatteryPolicy struct {
	Priority   bool
	Threshold  float64
	Hysteresis float64
}

// batteryFirst entscheidet mit Hysterese, ob die Batterie gerade Vorrang hat.
// prev ist die letzte Entscheidung. Ohne gueltigen SoC gilt der Vorrang als
// aktiv (Konzept: "Batteriewerte fehlen -> Vorrang gilt als aktiv").
func batteryFirst(p BatteryPolicy, soc float64, socValid, prev bool) bool {
	if !p.Priority {
		return false
	}
	if !socValid {
		return true
	}
	if prev {
		return soc < p.Threshold
	}
	return soc < p.Threshold-p.Hysteresis
}

// Surplus rechnet: verfuegbar = -Netz + Wallbox + Batterieanteil - Reserve.
//   - Batterie entlaedt: Entladeleistung wird abgezogen (Anteil negativ),
//     die Batterie wird nie fuer das Auto entladen.
//   - Batterie laedt und hat Vorrang: Anteil 0, sie laedt zuerst.
//   - Batterie laedt ohne Vorrang: ihre Ladeleistung zaehlt als verfuegbar.
//   - Batteriewerte fehlen: Anteil 0 (vorsichtig).
func Surplus(in SurplusInput, first bool) (availableW, batteryShareW float64) {
	reserve := in.ReserveW
	boost := 0.0
	if in.BoostW > 0 {
		boost, reserve = in.BoostW, 0
	}
	if in.BatteryValid {
		switch {
		case in.BatteryW < 0:
			batteryShareW = math.Min(0, in.BatteryW+boost)
		case !first:
			batteryShareW = in.BatteryW
		}
	}
	availableW = -in.GridW + in.WallboxW + batteryShareW - reserve
	return availableW, batteryShareW
}

// avgWindow ist ein gleitender Mittelwert ueber die letzten n Werte.
type avgWindow struct {
	vals []float64
	n    int
}

func newAvgWindow(n int) *avgWindow {
	if n < 1 {
		n = 1
	}
	return &avgWindow{n: n}
}

func (a *avgWindow) add(v float64) {
	a.vals = append(a.vals, v)
	if len(a.vals) > a.n {
		a.vals = a.vals[len(a.vals)-a.n:]
	}
}

func (a *avgWindow) reset() { a.vals = a.vals[:0] }

func (a *avgWindow) mean() (float64, bool) {
	if len(a.vals) == 0 {
		return 0, false
	}
	s := 0.0
	for _, v := range a.vals {
		s += v
	}
	return s / float64(len(a.vals)), true
}
