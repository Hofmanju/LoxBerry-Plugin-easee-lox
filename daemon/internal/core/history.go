package core

import (
	"encoding/json"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"
)

// Ladeverlauf der letzten 24 Stunden fuer das Dashboard: mittlere
// Ladeleistung und Phasenzahl je 30 s. Nur Anzeige, der Regler liest hier
// nichts.
//
// history.json liegt neben live.json (Log-Ordner, beim LoxBerry im RAM) und
// wird nach jedem Abschnitt geschrieben. Damit der Verlauf einen Neustart
// uebersteht, ohne die SD-Karte dauernd zu beschreiben, kommt eine Kopie neben
// state.json: jede Stunde und beim Beenden. Ohne Verbindung zur Easee-Cloud
// entsteht kein Eintrag, im Diagramm bleibt dann eine Luecke.

const (
	historyStep      = 30 // Sekunden je Abschnitt
	historyKeep      = 24 * time.Hour
	historySaveEvery = time.Hour
	historyMinW      = 50 // darunter gilt die Box als nicht ladend
)

// historyPoint: [Beginn als Unix-Zeit, Watt im Mittel, Phasen (0 = laedt nicht)]
type historyPoint [3]int64

type historyFile struct {
	Step   int            `json:"step"`
	Points []historyPoint `json:"points"`
}

// historySlot sammelt den laufenden Abschnitt.
type historySlot struct {
	start  int64
	secs   float64
	wattS  float64
	phaseS [4]float64 // Energie je Phasenzahl, die groesste gilt
}

func historyCopyPath(statePath string) string {
	return filepath.Join(filepath.Dir(statePath), "history.json")
}

func historyLivePath(livePath string) string {
	return filepath.Join(filepath.Dir(livePath), "history.json")
}

// loadHistory nimmt die neuere der beiden Dateien.
func loadHistory(paths Paths, now time.Time) []historyPoint {
	var best []historyPoint
	read := func(path string) {
		var f historyFile
		data, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(data, &f) != nil || f.Step != historyStep || len(f.Points) == 0 {
			return
		}
		if len(best) == 0 || f.Points[len(f.Points)-1][0] > best[len(best)-1][0] {
			best = f.Points
		}
	}
	if paths.Live != "" {
		read(historyLivePath(paths.Live))
	}
	if paths.State != "" {
		read(historyCopyPath(paths.State))
	}
	// Nur Zeitpunkte vor dem Start, aufsteigend (Uhr war evtl. verstellt).
	var out []historyPoint
	for _, p := range best {
		if p[0] < now.Unix() && (len(out) == 0 || p[0] > out[len(out)-1][0]) {
			out = append(out, p)
		}
	}
	return trimHistory(out, now)
}

func trimHistory(p []historyPoint, now time.Time) []historyPoint {
	oldest := now.Add(-historyKeep).Unix() - historyStep
	i := 0
	for i < len(p) && p[i][0] < oldest {
		i++
	}
	return p[i:]
}

// historyTickLocked verbucht die Leistung seit dem letzten Takt.
func (e *Engine) historyTickLocked(now time.Time, watt, secs float64, phases int) {
	start := now.Unix() - now.Unix()%historyStep
	s := &e.histSlot
	if s.start != start {
		e.closeHistorySlotLocked(now)
		*s = historySlot{start: start}
	}
	s.secs += secs
	s.wattS += watt * secs
	if watt >= historyMinW && phases >= 0 && phases <= 3 {
		s.phaseS[phases] += watt * secs
	}
}

func (e *Engine) closeHistorySlotLocked(now time.Time) {
	s := e.histSlot
	e.histSlot = historySlot{}
	if s.secs <= 0 {
		return
	}
	// Nach dem Zurueckstellen der Uhr: erst weiter, wenn die Zeit wieder passt.
	if n := len(e.history); n > 0 && e.history[n-1][0] >= s.start {
		return
	}
	w, phases := math.Round(s.wattS/s.secs), 0
	for i, v := range s.phaseS {
		if v > 0 && v >= s.phaseS[phases] {
			phases = i
		}
	}
	if w < historyMinW && phases == 0 {
		w = 0
	}
	e.history = trimHistory(append(e.history, historyPoint{s.start, int64(w), int64(phases)}), now)
	e.histChanged = true
}

// writeHistory schreibt die Datei fuer das Dashboard nach jedem neuen
// Abschnitt und die Kopie stuendlich (final: beides, beim Beenden).
func (e *Engine) writeHistory(now time.Time, final bool) {
	e.mu.Lock()
	if final {
		e.closeHistorySlotLocked(now)
	}
	if !e.histChanged && !final {
		e.mu.Unlock()
		return
	}
	e.histChanged = false
	keep := final || now.Sub(e.histSavedAt) >= historySaveEvery
	if keep {
		e.histSavedAt = now
	}
	data := mustJSON(historyFile{Step: historyStep, Points: append([]historyPoint{}, e.history...)}, false)
	e.mu.Unlock()
	if e.paths.Live != "" {
		if err := writeFileAtomic(historyLivePath(e.paths.Live), data); err != nil {
			log.Printf("history.json konnte nicht geschrieben werden: %v", err)
		}
	}
	if keep && e.paths.State != "" && filepath.Dir(e.paths.State) != filepath.Dir(e.paths.Live) {
		if err := writeFileAtomic(historyCopyPath(e.paths.State), data); err != nil {
			log.Printf("Kopie von history.json konnte nicht geschrieben werden: %v", err)
		}
	}
}
