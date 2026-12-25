package core

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"easeelox/internal/loxone"
)

// Zielladung aus dem Loxone-Wecker: Uhrzeit und Wochentage kommen aus den
// Eintraegen, das Ziel aus dem Namen ("Pendeln 30%", "Fahrt Max").

// alarmPlan ist das naechste Ladeziel aus dem Wecker.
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

// entryOn: gilt der Eintrag an diesem Tag? Betriebsmodi 3 = Montag ...
// 9 = Sonntag; Feiertag/Urlaub kennt der Dienst nicht und ignoriert sie.
func entryOn(e loxone.AlarmEntry, day time.Time) bool {
	if e.NightLight && len(e.Modes) == 0 {
		return true // Eintrag mit Nachtlicht: taeglich oder einmalig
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

// nextAlarm: der naechste Tag (ab jetzt) mit einem aktiven Eintrag. Gibt es
// an dem Tag mehrere, gilt das hoechste Ziel (bei Gleichstand die fruehere
// Uhrzeit).
func nextAlarm(now time.Time, entries []loxone.AlarmEntry, def int) (alarmPlan, bool) {
	y, m, d := now.Date()
	for i := 0; i < 8; i++ {
		day := time.Date(y, m, d+i, 0, 0, 0, 0, now.Location())
		var best alarmPlan
		found := false
		for _, e := range entries {
			if !e.Active || !entryOn(e, day) {
				continue
			}
			at := day.Add(time.Duration(e.TimeS) * time.Second)
			if !at.After(now) {
				continue
			}
			p := alarmPlan{At: at, SoC: alarmSoC(e.Name, def), Name: strings.TrimSpace(e.Name)}
			if !found || p.SoC > best.SoC || (p.SoC == best.SoC && p.At.Before(best.At)) {
				best, found = p, true
			}
		}
		if found {
			return best, true
		}
	}
	return alarmPlan{}, false
}
