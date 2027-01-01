package core

import (
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"easeelox/internal/config"
)

// Alles, was die Regelung gegen Luecken und Stoerungen absichert:
// fehlende Messwerte, nicht uebernommene Befehle, Sendefehler, Warnung,
// Testueberschuss.

const (
	// surplusHold: so lange gilt der letzte Ueberschuss weiter, wenn die
	// Messwerte ausbleiben.
	surplusHold = 5 * time.Minute
	// recommendHold: so lange gilt die Loxone-Empfehlung, wenn es gar keine
	// Netzleistung gibt (Loxone sendet nur bei Aenderung).
	recommendHold = 30 * time.Minute

	// Rueckmeldung der Box: Abweichung und Wartezeit nach dem Senden.
	verifyDiffA        = 0.6
	verifyCurrentAfter = 60 * time.Second
	verifyCircuitAfter = 90 * time.Second

	kicksFast   = 4 // Startbefehle alle 2 min, danach alle 15 min
	resendsFast = 5 // Wiederholungen alle 2 min, danach alle 15 min
	retryFast   = 2 * time.Minute
	retrySlow   = 15 * time.Minute

	warnAfter   = 10 * time.Minute
	warnMarginW = 200.0

	testDuration = 15 * time.Minute
	testMinW     = 500
	testMaxW     = 11000
)

// retryInterval: erst fast Versuche alle 2 min, danach alle 15 min.
func retryInterval(done, fast int) time.Duration {
	if done < fast {
		return retryFast
	}
	return retrySlow
}

// ── Ueberschuss halten ──────────────────────────────────────────────────

// holdSurplusLocked ueberbrueckt eine Messluecke. Gehalten wird der zuletzt
// berechnete Ueberschuss, nicht der Netzwert: Mit altem Netzwert und
// steigender Wallboxleistung wuerde sich der Ueberschuss selbst hochrechnen.
// limit begrenzt den gehaltenen Wert (Empfehlung + Spielraum).
func (e *Engine) holdSurplusLocked(now time.Time, src sample, stale time.Duration, limit float64) bool {
	if e.goodAt.IsZero() || now.Sub(e.goodAt) > surplusHold ||
		src.t.IsZero() || now.Sub(src.t) > stale+surplusHold {
		return false
	}
	e.surplusNow = math.Min(e.goodW, limit)
	e.surplusValid, e.surplusHeld = true, true
	return true
}

// boxPowerLocked: Ladeleistung in W. Nach einer Trennung von Easee steht der
// letzte Messwert still. Damit rechnete der Regler den Ueberschuss zu hoch und
// lud aus dem Netz. Bis ein neuer Wert kommt, gilt deshalb hoechstens die
// zuletzt freigegebene Leistung; mehr kann die Box nicht ziehen.
func (e *Engine) boxPowerLocked() float64 {
	if !e.powerOld || e.cfg.Control.Mode != "live" || !e.sent.Known {
		return e.powerW
	}
	p := 3
	if e.sent.Phases == 1 {
		p = 1
	}
	return math.Min(e.powerW, e.sent.Amps*float64(p*e.cfg.Charging.Voltage))
}

// ── Rueckmeldung der Box ────────────────────────────────────────────────

// resender zaehlt Wiederholungen eines nicht uebernommenen Befehls.
type resender struct {
	n    int
	last time.Time
}

func (r *resender) due(now time.Time) bool {
	return r.last.IsZero() || now.Sub(r.last) >= retryInterval(r.n, resendsFast)
}

func (r *resender) mark(now time.Time) { r.n++; r.last = now }

// feedbackLocked: Werte der Box sind brauchbar. Ohne SignalR-Verbindung (und
// kurz nach dem Verbinden) sind sie veraltet und taugen nicht zum Vergleich.
func (e *Engine) feedbackLocked(now time.Time) bool {
	return e.signalr == "connected" && now.Sub(e.signalrSince) >= verifyCurrentAfter
}

// currentLostLocked: Die Box meldet einen anderen Ladestrom als gesendet
// (Befehl verloren oder Box neu gestartet; das dynamische Limit ist fluechtig).
func (e *Engine) currentLostLocked(now time.Time) bool {
	if !e.dynKnown || !e.sent.Known || !e.feedbackLocked(now) {
		return false
	}
	if math.Abs(e.dynCurrent-e.sent.Amps) < verifyDiffA {
		e.currentResend = resender{}
		return false
	}
	return now.Sub(e.sent.At) >= verifyCurrentAfter && e.currentResend.due(now)
}

// circuitShowsLocked: Phasenzahl nach den Stromkreis-Grenzen der Box,
// 0 = unbekannt oder keine der beiden Einstellungen.
func (e *Engine) circuitShowsLocked() int {
	if !e.circuitAllSeenLocked() {
		return 0
	}
	on := func(i int) bool { return e.circuitDyn[i] >= verifyDiffA }
	switch {
	case on(0) && on(1) && on(2):
		return 3
	case on(0) && !on(1) && !on(2):
		return 1
	}
	return 0
}

// circuitLostLocked: Die Stromkreis-Grenzen passen nicht zur gewuenschten
// Phasenzahl. Verglichen wird nur, welche Phasen frei sind; die Hoehe kann
// auch ein Betreiber oder Lastmanagement festlegen.
func (e *Engine) circuitLostLocked(now time.Time) bool {
	if e.circuitPhases == 0 || !e.circuitAllSeenLocked() || !e.feedbackLocked(now) {
		return false
	}
	if e.circuitShowsLocked() == e.circuitPhases {
		e.circuitResend = resender{}
		return false
	}
	return now.Sub(e.circuitAt) >= verifyCircuitAfter && e.circuitResend.due(now)
}

// ── Sendefehler ─────────────────────────────────────────────────────────

// backoff: wachsender Abstand nach Sendefehlern (10 s bis 5 min), damit
// Easee den Zugang nicht wegen zu vieler Aufrufe sperrt.
type backoff struct {
	n     int
	until time.Time
}

func (b *backoff) fail(now time.Time) {
	d := 10 * time.Second << min(b.n, 5)
	b.until = now.Add(min(d, 5*time.Minute))
	b.n++
}

func (b *backoff) blocked(now time.Time) bool { return now.Before(b.until) }

// ── Warnung ─────────────────────────────────────────────────────────────

const noWarning = "-"

// warnLocked prueft, ob ein angestecktes Auto ohne guten Grund nicht laedt.
// Rueckgabe: Protokollzeile beim Auftreten und beim Ende, sonst "".
func (e *Engine) warnLocked(now time.Time) string {
	mode := e.settings.Mode
	watch := e.cfg.Control.Mode == "live" && e.opModeKnown && carConnected(e.opMode) &&
		e.opMode != 3 && e.opMode != 4 && (mode == config.ModePV || mode == config.ModeTarget)
	noSurplus := !e.surplusValid || e.surplusHeld
	feedIn, feedKnown := 0.0, false
	stale := time.Duration(e.cfg.Sources.StaleAfterS) * time.Second
	if e.grid.fresh(now, stale) {
		feedIn, feedKnown = -e.grid.v, true
	} else if e.grid.t.IsZero() && !noSurplus && e.testW == 0 {
		// Ohne Netzleistung zaehlt der gemeldete Ueberschuss.
		feedIn, feedKnown = e.surplusNow, true
	}
	phases := 3
	if p := e.phaseSetting(); p == 1 || (p == 0 && e.canSwitchLocked()) {
		phases = 1
	}
	enough := feedKnown && feedIn >= e.reg.wattsFor(e.cfg.Charging.MinCurrent, phases)+warnMarginW

	if !watch || !(enough || noSurplus || e.target.Charge) {
		e.warnSince = time.Time{}
		if e.warning == "" {
			return ""
		}
		e.warning = ""
		if e.opMode == 3 {
			return "Warnung beendet: Fahrzeug lädt"
		}
		return "Warnung beendet"
	}
	if e.warnSince.IsZero() {
		e.warnSince = now
	}
	if now.Sub(e.warnSince) < warnAfter {
		return ""
	}
	why := e.target.Reason
	if e.target.Charge {
		why = "Wallbox startet nicht (" + opModeText[e.opMode] + ")"
		if !e.sessionCharged && !e.sessionReady {
			why = "Wallbox wartet auf Freischaltung (" + opModeText[e.opMode] + ")"
		}
	} else if noSurplus && !strings.Contains(why, noSurplusText) && !e.settings.Stopped {
		why = noSurplusText + ": " + e.surplusReason
	}
	first := e.warning == ""
	e.warning = "lädt nicht: " + why
	if enough {
		e.warning = "lädt trotz Einspeisung nicht: " + why
	}
	if first {
		return "Warnung (seit 10 min): " + e.warning
	}
	return ""
}

// ── Testueberschuss ─────────────────────────────────────────────────────

// testSurplusHandler: <prefix>cmd/test_surplus, Wert in W, 0 beendet. Nur
// frische Nachrichten, nie gespeichert: nach einem Neustart gilt wieder der
// echte Ueberschuss.
func (e *Engine) testSurplusHandler(_ mqtt.Client, msg mqtt.Message) {
	if msg.Retained() {
		return
	}
	f, err := parseNumber(string(msg.Payload()))
	w := int(math.Round(f))
	if err != nil || (w != 0 && (w < testMinW || w > testMaxW)) {
		log.Printf("cmd/test_surplus: %q verworfen, erlaubt 0 oder %d-%d W", msg.Payload(), testMinW, testMaxW)
		return
	}
	if text := e.setTestSurplus(time.Now(), w); text != "" {
		e.decision(text)
		e.publishAll()
		e.writeLive(time.Now())
	}
}

func (e *Engine) setTestSurplus(now time.Time, w int) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if w == 0 {
		if e.testW == 0 {
			return ""
		}
		e.endTestLocked()
		return "Testüberschuss von Hand beendet, es gilt wieder der echte Überschuss"
	}
	e.testW, e.testUntil, e.testEnded = float64(w), now.Add(testDuration), false
	e.avg.reset()
	return fmt.Sprintf("Testüberschuss %d W für %d min gestartet (was die PV nicht liefert, kommt aus dem Netz)", w, int(testDuration.Minutes()))
}

func (e *Engine) endTestLocked() {
	e.testW, e.testUntil, e.testEnded = 0, time.Time{}, true
	e.avg.reset()
}

// applyTestLocked ersetzt den Ueberschuss durch den Testwert, samt
// Netz-Sicherung und Zuschuss. Rueckgabe: Protokollzeile bei Ablauf.
func (e *Engine) applyTestLocked(now time.Time) string {
	if e.testW == 0 {
		return ""
	}
	if !now.Before(e.testUntil) {
		e.endTestLocked()
		return "Testüberschuss abgelaufen, es gilt wieder der echte Überschuss"
	}
	e.surplusNow, e.surplusValid, e.surplusHeld, e.surplusReason = e.testW, true, false, ""
	e.batteryShare, e.boostW, e.spielraumW = 0, 0, 0
	return ""
}

// ── Freigabe fuer Loxone ────────────────────────────────────────────────

// blockKW: Leistung fuer den Modus-Wert des Loxone-Wallbox-Bausteins. Nie
// unter der 3-phasigen Mindestleistung (auf 0,1 kW aufgerundet), auch in
// einer Pause: Liegt der Wert unter der Mindestleistung des Bausteins,
// nimmt Loxone die Freigabe weg, und beide warten aufeinander.
func blockKW(t Target, ch config.ChargingConfig) float64 {
	floor := math.Ceil(float64(ch.MinCurrent*3*ch.Voltage)/100-1e-9) / 10
	return math.Max(floor, targetKW(t, ch.Voltage))
}
