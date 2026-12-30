package core

import (
	"context"
	"encoding/json"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"
)

// Ladeenergie je Tag, Woche, Monat und Jahr, nur fuer die Anzeige.
//
// Gezaehlt wird die Ladeleistung ueber die Zeit, je Kalendertag. Der
// Gesamtzaehler der Wallbox (Observation 124, kommt etwa stuendlich) gleicht
// ab: Was er mehr zeigt, wird nachgetragen, z. B. nach einer Pause des
// Dienstes. Gesichert in energy.json neben state.json.
//
// Die Tage vor dem ersten Start holt der Dienst einmal aus den
// Ladevorgaengen der Easee-Cloud (EnergyHistory). Sie zaehlen dort an dem
// Tag, an dem das Auto abgesteckt wurde.

const (
	energySaveEvery  = time.Minute
	energyKeepDays   = 800
	energyHistKeep   = 6 * time.Hour // so alt darf ein Zaehlerwert sein
	energyMaxGap     = 500.0         // kWh; mehr Sprung = anderer Zaehler
	energySeedAfter  = time.Minute   // erste Werte der Box abwarten
	energyHistoryTry = 6 * time.Hour
	dayFormat        = "2006-01-02"
)

type energyFile struct {
	Version  int                `json:"version"`
	Charger  string             `json:"charger"`
	Since    time.Time          `json:"since"`     // Beginn der eigenen Zaehlung
	History  bool               `json:"history"`   // Tage davor aus der Cloud geholt
	Seeded   bool               `json:"seeded"`    // laufende Ladung beim Beginn uebernommen
	MeterKWh float64            `json:"meter_kwh"` // erwarteter Stand des Gesamtzaehlers, 0 = unbekannt
	Days     map[string]float64 `json:"days"`      // kWh je Kalendertag
}

// PastSession ist ein abgeschlossener Ladevorgang aus der Easee-Cloud.
type PastSession struct {
	End time.Time
	KWh float64
}

type liveEnergy struct {
	Day   float64 `json:"day"`
	Week  float64 `json:"week"`
	Month float64 `json:"month"`
	Year  float64 `json:"year"`
	// Since: Tag, ab dem gezaehlt ist (leer = Zeitraeume vollstaendig).
	Since string `json:"since,omitempty"`
}

func energyPath(statePath string) string {
	return filepath.Join(filepath.Dir(statePath), "energy.json")
}

func loadEnergy(statePath, charger string, now time.Time) energyFile {
	var f energyFile
	if statePath != "" {
		if data, err := os.ReadFile(energyPath(statePath)); err == nil {
			if json.Unmarshal(data, &f) != nil {
				log.Printf("energy.json nicht lesbar, Energiezaehlung beginnt neu")
				f = energyFile{}
			}
		}
	}
	if f.Since.IsZero() {
		f = energyFile{Since: now}
	}
	if f.Days == nil {
		f.Days = map[string]float64{}
	}
	// Andere Wallbox: neuer Zaehlerstand. 0.3.40 (ohne Version) hat evtl. an
	// einem veralteten Wert begonnen.
	if f.Charger != charger || f.Version < 1 {
		f.Charger, f.MeterKWh, f.Version = charger, 0, 1
	}
	return f
}

func dayStart(t time.Time) time.Time {
	t = t.Local()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
}

// periodStarts liefert den ersten Tag von Woche (Montag), Monat und Jahr.
func periodStarts(now time.Time) (week, month, year time.Time) {
	d := dayStart(now)
	week = d.AddDate(0, 0, -(int(d.Weekday())+6)%7)
	month = time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.Local)
	year = time.Date(d.Year(), 1, 1, 0, 0, 0, 0, time.Local)
	return
}

func (f *energyFile) add(day time.Time, kwh float64) {
	k := day.Local().Format(dayFormat)
	f.Days[k] = math.Max(0, f.Days[k]+kwh)
}

// energyTickLocked zaehlt die Energie seit dem letzten Takt.
func (e *Engine) energyTickLocked(now time.Time, kwh float64) {
	f := &e.energy
	if kwh > 0 {
		f.add(now, kwh)
		if f.MeterKWh > 0 {
			f.MeterKWh += kwh
		}
		e.energyHist = append(e.energyHist, energyStep{now, kwh})
		for len(e.energyHist) > 0 && now.Sub(e.energyHist[0].at) > energyHistKeep {
			e.energyHist = e.energyHist[1:]
		}
		e.energyDirty = true
	}
	// Beim ersten Start laeuft evtl. schon eine Ladung: bisherigen Stand
	// uebernehmen, die Cloud kennt sie erst nach dem Abstecken.
	if !f.Seeded && e.signalr == "connected" && e.opModeKnown && now.Sub(f.Since) >= energySeedAfter {
		if carConnected(e.opMode) {
			sess := math.Max(e.sessionKWh, e.sessOwnWh/1000)
			f.add(now, math.Max(0, sess-f.Days[now.Local().Format(dayFormat)]))
		}
		f.Seeded = true
		e.energyDirty = true
	}
	e.saveEnergyLocked(now, false)
}

// energyStep: im Takt gezaehlte Energie, fuer Zaehlerwerte mit alter Messzeit.
type energyStep struct {
	at  time.Time
	kwh float64
}

// energyMeterLocked gleicht mit dem Gesamtzaehler der Wallbox ab. at ist die
// Messzeit laut Easee: Beim Verbinden schickt die Cloud den letzten Wert, der
// bis zu einer Stunde alt ist. Was seit der Messung selbst gezaehlt wurde,
// kommt dazu.
func (e *Engine) energyMeterLocked(now, at time.Time, total float64) {
	f := &e.energy
	if total <= 0 {
		return
	}
	if at.After(now) {
		at = now
	}
	var since float64
	for _, s := range e.energyHist {
		if s.at.After(at) {
			since += s.kwh
		}
	}
	// Vor dem Start gemessen (oder Messzeit unbekannt): Der Stand jetzt kann
	// auch hoeher sein, deshalb dann nur nach oben abgleichen.
	exact := !at.Before(e.energyStart) && now.Sub(at) < energyHistKeep
	if !exact && now.Sub(e.energyStart) >= energyHistKeep {
		return
	}
	meter := total + since
	diff := meter - f.MeterKWh
	switch {
	case f.MeterKWh == 0 || math.Abs(diff) > energyMaxGap:
		if !exact {
			return
		}
	case diff > 0:
		day := now
		if at.After(f.Since) {
			day = at
		}
		f.add(day, diff)
	case diff < 0 && exact:
		f.add(now, diff)
	default:
		return
	}
	f.MeterKWh = meter
	e.energyDirty = true
}

func (e *Engine) saveEnergyLocked(now time.Time, force bool) {
	if e.paths.State == "" || !e.energyDirty || (!force && now.Sub(e.energySavedAt) < energySaveEvery) {
		return
	}
	oldest := dayStart(now).AddDate(0, 0, -energyKeepDays).Format(dayFormat)
	for k := range e.energy.Days {
		if k < oldest {
			delete(e.energy.Days, k)
		}
	}
	e.energySavedAt = now
	if err := writeFileAtomic(energyPath(e.paths.State), mustJSON(e.energy, false)); err != nil {
		log.Printf("energy.json konnte nicht geschrieben werden: %v", err)
		return
	}
	e.energyDirty = false
}

func (e *Engine) energyLiveLocked(now time.Time) liveEnergy {
	week, month, year := periodStarts(now)
	today, w, m, y := now.Local().Format(dayFormat), week.Format(dayFormat), month.Format(dayFormat), year.Format(dayFormat)
	var l liveEnergy
	for k, v := range e.energy.Days {
		if k > today {
			continue
		}
		if k == today {
			l.Day += v
		}
		if k >= w {
			l.Week += v
		}
		if k >= m {
			l.Month += v
		}
		if k >= y {
			l.Year += v
		}
	}
	r := func(v float64) float64 { return math.Round(v*100) / 100 }
	l.Day, l.Week, l.Month, l.Year = r(l.Day), r(l.Week), r(l.Month), r(l.Year)
	if !e.energy.History {
		l.Since = e.energy.Since.Local().Format(dayFormat)
	}
	return l
}

// addHistoryLocked traegt Ladevorgaenge ein, die vor der eigenen Zaehlung
// endeten. Spaetere sind schon selbst gezaehlt.
func (e *Engine) addHistoryLocked(list []PastSession) (n int, kwh float64) {
	for _, s := range list {
		if s.KWh <= 0 || s.End.IsZero() || !s.End.Before(e.energy.Since) {
			continue
		}
		e.energy.add(s.End, s.KWh)
		n++
		kwh += s.KWh
	}
	e.energy.History = true
	e.energyDirty = true
	return
}

// EnergyHistory holt einmalig die Ladevorgaenge des Jahres (und der Woche),
// in dem die Zaehlung begann. Bei einem Fehler neuer Versuch alle 6 Stunden.
func (e *Engine) EnergyHistory(ctx context.Context, fetch func(ctx context.Context, from, to time.Time) ([]PastSession, error)) {
	for {
		e.mu.Lock()
		done, since := e.energy.History, e.energy.Since
		e.mu.Unlock()
		if done {
			return
		}
		from, _, year := periodStarts(since)
		if year.Before(from) {
			from = year
		}
		list, err := fetch(ctx, from, since)
		if err == nil {
			e.mu.Lock()
			n, kwh := e.addHistoryLocked(list)
			e.saveEnergyLocked(time.Now(), true)
			e.mu.Unlock()
			log.Printf("Ladeenergie: %d fruehere Ladevorgaenge aus der Easee-Cloud uebernommen, %.1f kWh seit %s", n, kwh, from.Format(dayFormat))
			return
		}
		if ctx.Err() != nil {
			return
		}
		log.Printf("Ladeenergie: fruehere Ladevorgaenge nicht abrufbar, neuer Versuch in %s: %v", energyHistoryTry, err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(energyHistoryTry):
		}
	}
}
