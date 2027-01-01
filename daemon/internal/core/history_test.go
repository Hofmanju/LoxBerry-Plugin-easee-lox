package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func histRun(e *Engine, from time.Time, d time.Duration, watt float64, phases int) time.Time {
	t := from
	for end := from.Add(d); t.Before(end); t = t.Add(5 * time.Second) {
		e.mu.Lock()
		e.historyTickLocked(t, watt, 5, phases)
		e.mu.Unlock()
	}
	return t
}

// Mittelwert und Phasen je Abschnitt, Luecke ohne Eintrag.
func TestHistorySlots(t *testing.T) {
	e, _ := testEngine(t)
	t0 := time.Unix(1798700400, 0)
	n := histRun(e, t0, time.Minute, 3000, 1)
	n = histRun(e, n, 30*time.Second, 9000, 3)
	n = histRun(e, n, 30*time.Second, 2, 1) // Pause, Phasen der Box stehen noch
	n = histRun(e, n.Add(10*time.Minute), 15*time.Second, 3000, 1)
	n = histRun(e, n, 15*time.Second, 9000, 3)
	e.writeHistory(n, true)
	want := []historyPoint{{0, 3000, 1}, {30, 3000, 1}, {60, 9000, 3}, {90, 0, 0}, {720, 6000, 3}}
	if len(e.history) != len(want) {
		t.Fatalf("%v", e.history)
	}
	for i, w := range want {
		w[0] += t0.Unix()
		if e.history[i] != w {
			t.Errorf("%d: %v, want %v", i, e.history[i], w)
		}
	}
}

// Hoechstens 24 h bleiben, auch nach dem Laden; die neuere Datei gilt.
func TestHistoryKeepAndReload(t *testing.T) {
	e, p := testEngine(t)
	p.Live = filepath.Join(t.TempDir(), "live.json")
	e.paths = p
	now := time.Now()
	old := now.Add(-30*time.Hour).Unix() / 30 * 30
	for i := int64(0); i < 30*120-2; i++ {
		e.history = append(e.history, historyPoint{old + i*30, 3000, 1})
	}
	histRun(e, now.Add(-25*time.Second), 10*time.Second, 3000, 1)
	e.writeHistory(now, true)
	if n := len(e.history); n < 2878 || n > 2883 {
		t.Errorf("%d Abschnitte", n)
	}
	last := e.history[len(e.history)-1]
	e.Close()
	// Log-Ordner (RAM) nach einem Neustart des LoxBerry leer: Kopie gilt.
	os.Remove(historyLivePath(p.Live))
	cfg := *e.cfg
	e2 := New(&cfg, p)
	if n := len(e2.history); n < 2878 || e2.history[n-1] != last {
		t.Errorf("nach Neustart %d Abschnitte", n)
	}
	// Beschaedigte Datei stoert nicht.
	os.WriteFile(historyLivePath(p.Live), []byte("{kaputt"), 0o644)
	if e3 := New(&cfg, p); len(e3.history) != len(e2.history) {
		t.Errorf("mit beschaedigter Datei %d Abschnitte", len(e3.history))
	}
}
