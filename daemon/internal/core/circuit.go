package core

import (
	"encoding/json"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"
)

// Stromkreis-Grenzen (Observation 111-113). Der Regler setzt sie nur, um auf
// 1 Phase zu schalten und danach wieder zurueck. Auch ein Betreiber oder ein
// Lastmanagement kann sie setzen; solche Grenzen fasst das Plugin nicht an.
//
// circuit.json (neben state.json) merkt sich die eigene Umschaltung und die
// Werte davor, damit sie auch nach einem Neustart zurueckgenommen wird.

type circuitFile struct {
	Own    bool    `json:"own"`    // die 1-phasige Grenze stammt vom Plugin
	L1     int     `json:"l1"`     // Grenze auf L1, die wir gesetzt haben (A)
	Echo   bool    `json:"echo"`   // L1 ist der von der Box gemeldete Wert
	Before *[3]int `json:"before"` // Grenzen vor dem Umschalten, nil = unbekannt
}

func circuitPath(statePath string) string {
	return filepath.Join(filepath.Dir(statePath), "circuit.json")
}

// loadCircuit: ok = false, wenn es die Datei noch nicht gibt (erster Start
// nach einem Update von 0.3.42 oder aelter).
func loadCircuit(statePath string) (c circuitFile, ok bool) {
	if statePath == "" {
		return c, false
	}
	data, err := os.ReadFile(circuitPath(statePath))
	if err != nil || json.Unmarshal(data, &c) != nil {
		return circuitFile{}, false
	}
	return c, true
}

func (e *Engine) saveCircuitLocked() {
	e.circuitKnown = true
	if e.paths.State == "" {
		return
	}
	if err := writeFileAtomic(circuitPath(e.paths.State), mustJSON(e.circuitMem, false)); err != nil {
		log.Printf("circuit.json konnte nicht geschrieben werden: %v", err)
	}
}

func (e *Engine) circuitAllSeenLocked() bool {
	return e.circuitSeen[0] && e.circuitSeen[1] && e.circuitSeen[2]
}

// circuitIsOneLocked: Die Box meldet a/0/0 A.
func (e *Engine) circuitIsOneLocked(a int) bool {
	return e.circuitShowsLocked() == 1 && math.Abs(e.circuitDyn[0]-float64(a)) < verifyDiffA
}

// circuitOursLocked: Die Box steht auf der 1-phasigen Grenze, die das Plugin
// gesetzt hat.
func (e *Engine) circuitOursLocked() bool {
	return e.circuitMem.Own && e.circuitIsOneLocked(e.circuitMem.L1)
}

// circuitForeignLocked: Jemand anderes hat mindestens eine Phase gesperrt.
// Direkt nach einem eigenen Befehl zaehlt das nicht, die drei Werte treffen
// einzeln ein.
func (e *Engine) circuitForeignLocked(now time.Time) bool {
	return e.circuitAllSeenLocked() && e.circuitShowsLocked() != 3 && !e.circuitOursLocked() &&
		!(e.circuitMem.Own && now.Sub(e.circuitAt) < verifyCircuitAfter)
}

// circuitTrackLocked gleicht das Gemerkte mit der Meldung der Box ab.
func (e *Engine) circuitTrackLocked(now time.Time) {
	if !e.circuitAllSeenLocked() {
		return
	}
	m := &e.circuitMem
	if !e.circuitKnown {
		// Bis 0.3.42 wurde nichts gespeichert. Genau unsere Grenze auf L1:
		// vor dem Update selbst umgeschaltet.
		l1 := e.cfg.Charging.MaxCurrent1P
		if f, err := parseNumber(e.obs[obsCircuitMaxP1].Value); err == nil && f >= 6 && int(f) < l1 {
			l1 = int(f)
		}
		if e.circuitIsOneLocked(l1) {
			*m = circuitFile{Own: true, L1: l1, Echo: true}
		}
		e.saveCircuitLocked()
	}
	if !m.Own {
		return
	}
	shows := e.circuitShowsLocked()
	if !m.Echo && shows == 1 && e.circuitPhases == 1 && e.circuitDyn[0] <= float64(m.L1)+verifyDiffA {
		// Die Box begrenzt evtl. selbst (Absicherung): ihr Wert zaehlt.
		m.L1, m.Echo = int(math.Round(e.circuitDyn[0])), true
		e.saveCircuitLocked()
	}
	if e.circuitPhases == 0 && e.circuitOursLocked() {
		e.circuitPhases = 1 // nach einem Neustart
	}
	if shows == 3 && e.circuitPhases != 1 && e.feedbackLocked(now) && now.Sub(e.circuitAt) >= verifyCircuitAfter {
		// Zurueckgenommen und von der Box bestaetigt.
		*m = circuitFile{}
		e.saveCircuitLocked()
	}
}

// circuitSwitchLocked merkt sich die Umschaltung auf n Phasen und liefert die
// Grenzen dafuer. real: der Befehl geht wirklich an die Box.
func (e *Engine) circuitSwitchLocked(now time.Time, n int, real bool) [3]int {
	if real && n == 1 {
		m := &e.circuitMem
		if e.circuitShowsLocked() == 3 {
			d := e.circuitDyn
			m.Before = &[3]int{int(d[0]), int(d[1]), int(d[2])}
		} else if !m.Own {
			m.Before = nil
		}
		c := e.circuitValuesLocked(1)
		if !m.Own || m.L1 > c[0] || !m.Echo {
			m.L1, m.Echo = c[0], false
		}
		m.Own = true
		e.saveCircuitLocked()
	}
	if real && n == 3 && !e.circuitMem.Own && e.circuitShowsLocked() == 3 {
		// Nichts umgeschaltet: was jetzt gilt, bleibt.
		d := e.circuitDyn
		e.circuitPhases, e.circuitAt = n, now
		return [3]int{int(d[0]), int(d[1]), int(d[2])}
	}
	e.circuitPhases, e.circuitAt = n, now
	return e.circuitValuesLocked(n)
}

// circuitValuesLocked: Stromkreis-Grenzen fuer 1 oder 3 Phasen. 3 Phasen =
// Werte vor dem Umschalten, sonst die 1-phasige Grenze auf allen. 1 Phase
// hebt eine kleinere Grenze auf L1 nie an.
func (e *Engine) circuitValuesLocked(n int) [3]int {
	limit := e.cfg.Charging.MaxCurrent1P
	b := e.circuitMem.Before
	if b != nil && (b[0] <= 0 || b[1] <= 0 || b[2] <= 0) {
		b = nil
	}
	if n == 1 {
		if b != nil {
			limit = min(limit, b[0])
		}
		return [3]int{limit, 0, 0}
	}
	if b != nil {
		return *b
	}
	return [3]int{limit, limit, limit}
}
