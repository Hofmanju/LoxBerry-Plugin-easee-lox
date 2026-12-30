package core

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"easeelox/internal/loxone"
)

// Zielladung aus dem Loxone-Wecker: Uhrzeit und Wochentage kommen aus den
// Eintraegen, das Ziel aus dem Namen ("Pendeln 30%", "Fahrt Max").

// alarmPlan ist ein Ladeziel (aus dem Wecker).
type alarmPlan struct {
	At   time.Time
	SoC  int
	Name string
}

var (
	reSoC = regexp.MustCompile(`(\d{1,3})\s*%`)
	// Ohne %-Zeichen: letzte allein stehende Zahl ("Pendeln 30"). Die
	// Loxone-App verliert das % beim Bearbeiten eines Eintrags.
	reNum = regexp.MustCompile(`\b(\d{1,3})\b`)
	reMax = regexp.MustCompile(`(?i)\bmax\b`)
)

// alarmSoC liest das Ziel aus dem Namen: "30%" oder "30" -> 30, "Max" -> 100.
// Ohne Angabe gilt def.
func alarmSoC(name string, def int) int {
	m := reSoC.FindStringSubmatch(name)
	if m == nil {
		if all := reNum.FindAllStringSubmatch(name, -1); all != nil {
			m = all[len(all)-1]
		}
	}
	if m != nil {
		v, _ := strconv.Atoi(m[1])
		if v < 10 {
			v = 10
		}
		if v > 100 {
			v = 100
		}
		return v
	}
	if reMax.MatchString(name) {
		return 100
	}
	return def
}

// isOnce: einmaliger Eintrag, d. h. ohne Wochentag und nicht "taeglich".
// Eintraege nur mit Feiertag/Urlaub haben Modi und zaehlen nicht dazu.
func isOnce(e loxone.AlarmEntry) bool { return len(e.Modes) == 0 && !e.Daily }

// entryOn: gilt der wiederkehrende Eintrag an diesem Tag? Betriebsmodi
// 3 = Montag ... 9 = Sonntag; Feiertag/Urlaub kennt nur der Miniserver
// (siehe alarmNext).
func entryOn(e loxone.AlarmEntry, day time.Time) bool {
	if len(e.Modes) == 0 {
		return e.Daily
	}
	wd := int(day.Weekday()) // 0 = Sonntag
	mode := 3 + (wd+6)%7     // Montag = 3 ... Sonntag = 9
	for _, m := range e.Modes {
		if m == mode {
			return true
		}
	}
	return false
}

// alarmAt: Uhrzeit (Sekunden nach Mitternacht) am i-ten Tag ab now.
func alarmAt(now time.Time, i, timeS int) time.Time {
	y, m, d := now.Date()
	return time.Date(y, m, d+i, 0, 0, timeS, 0, now.Location())
}

// onceGrace: so lange nach der Weckzeit gilt eine Meldung des Miniservers
// noch als dieselbe, schon abgelaufene Weckung. Ist der Eintrag danach immer
// noch (oder wieder) aktiv, ist er neu gestellt.
const onceGrace = time.Hour

// fixOnce legt fuer einmalige aktive Eintraege den Zeitpunkt fest, denn der
// Miniserver nennt nur die Uhrzeit. Ein schon bekannter Zeitpunkt bleibt
// (auch nach Umbenennen), damit der Eintrag nach dem Wecken nicht taeglich
// weiterrollt. Andere Uhrzeit oder neu eingeschaltet: neu berechnen.
func fixOnce(now time.Time, old, entries []loxone.AlarmEntry) []loxone.AlarmEntry {
	known := map[string]loxone.AlarmEntry{}
	for _, o := range old {
		known[o.ID] = o
	}
	out := make([]loxone.AlarmEntry, len(entries))
	for i, e := range entries {
		e.OnceAt = 0
		if e.Active && isOnce(e) {
			o, ok := known[e.ID]
			if ok && o.OnceAt > 0 && o.TimeS == e.TimeS && now.Before(time.Unix(o.OnceAt, 0).Add(onceGrace)) {
				e.OnceAt = o.OnceAt
			} else {
				at := alarmAt(now, 0, e.TimeS)
				if !at.After(now) {
					at = alarmAt(now, 1, e.TimeS)
				}
				e.OnceAt = at.Unix()
			}
		}
		out[i] = e
	}
	return out
}

// alarmNext: naechster Eintrag, wie ihn der Miniserver meldet. Er beruecksichtigt
// auch Betriebsarten (Feiertag, Urlaub, Freier Tag), die der Dienst nicht kennt.
type alarmNext struct {
	At    time.Time
	Entry loxone.AlarmEntry
}

// resolveNext macht aus nextEntry/nextEntryTime einen Zeitpunkt. Ob Loxone ab
// 2009 in Ortszeit oder UTC zaehlt, ist nicht dokumentiert: es gilt, was zur
// Uhrzeit des Eintrags passt. Passt nichts, wird der Wert nicht benutzt.
func resolveNext(entries []loxone.AlarmEntry, id string, secs float64, loc *time.Location) (alarmNext, bool) {
	if secs <= 0 {
		return alarmNext{}, false
	}
	utc := time.Date(2009, 1, 1, 0, 0, int(secs), 0, time.UTC)
	y, m, d := utc.Date()
	wall := time.Date(y, m, d, utc.Hour(), utc.Minute(), utc.Second(), 0, loc)
	for _, e := range entries {
		if e.ID != id || !e.Active {
			continue
		}
		for _, at := range []time.Time{wall, utc.In(loc)} {
			if at.Hour()*3600+at.Minute()*60+at.Second() == e.TimeS {
				return alarmNext{at, e}, true
			}
		}
	}
	return alarmNext{}, false
}

// specialShared: Betriebsart (nicht Wochentag), die beide Eintraege haben.
// first: Feiertag, Urlaub oder Freier Tag (0 bis 2); diese haben im Wecker
// Vorrang vor den Wochentagen.
func specialShared(a, b loxone.AlarmEntry) (shared, first bool) {
	for _, m := range a.Modes {
		if (m < 3 || m > 9) && slices.Contains(b.Modes, m) {
			shared = true
			first = first || (m >= 0 && m <= 2)
		}
	}
	return shared, first
}

// alarmTargets: alle Ladeziele der naechsten 8 Tage, nach Zeit sortiert.
// next (oder nil) ist der naechste Eintrag laut Miniserver: Frueheres faellt
// weg, und haengt er an einer Betriebsart, gelten an seinem Tag die Eintraege
// mit derselben Betriebsart.
func alarmTargets(now time.Time, entries []loxone.AlarmEntry, def int, next *alarmNext) []alarmPlan {
	var out []alarmPlan
	if next != nil && !next.At.After(now) {
		next = nil
	}
	add := func(e loxone.AlarmEntry, at time.Time) {
		if at.After(now) && (next == nil || !at.Before(next.At)) {
			out = append(out, alarmPlan{At: at, SoC: alarmSoC(e.Name, def), Name: strings.TrimSpace(e.Name)})
		}
	}
	// Vorrangige Betriebsart am Tag des naechsten Eintrags: keine Wochentage.
	special := false
	if next != nil && !entryOn(next.Entry, next.At) {
		_, special = specialShared(next.Entry, next.Entry)
	}
	for _, e := range entries {
		if !e.Active {
			continue
		}
		onNextDay := false
		if next != nil {
			shared, _ := specialShared(next.Entry, e)
			onNextDay = shared || e.ID == next.Entry.ID
		}
		if isOnce(e) {
			switch {
			case next != nil && e.ID == next.Entry.ID:
				add(e, next.At)
			case e.OnceAt > 0:
				add(e, time.Unix(e.OnceAt, 0).In(now.Location()))
			}
			continue
		}
		for i := 0; i < 8; i++ {
			at := alarmAt(now, i, e.TimeS)
			on := entryOn(e, at)
			if next != nil && sameDay(at, next.At) {
				on = onNextDay || (on && !special)
			}
			if on {
				add(e, at)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if !a.At.Equal(b.At) {
			return a.At.Before(b.At)
		}
		if a.SoC != b.SoC {
			return a.SoC > b.SoC
		}
		return a.Name < b.Name
	})
	return out
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}
