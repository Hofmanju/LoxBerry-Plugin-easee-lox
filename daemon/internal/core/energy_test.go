package core

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"
)

func near(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.006 {
		t.Errorf("%s = %.3f, want %.3f", name, got, want)
	}
}

func clock(s string) time.Time {
	v, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
	if err != nil {
		panic(err)
	}
	return v
}

func energyEngine(t *testing.T, since time.Time) (*Engine, Paths) {
	e, p := testEngine(t)
	e.energy.Since, e.energy.Seeded = since, true
	return e, p
}

// Woche beginnt am Montag und laeuft ueber den Jahreswechsel, das Jahr nicht.
func TestEnergyPeriods(t *testing.T) {
	e, _ := energyEngine(t, clock("2026-12-01 00:00"))
	for d, v := range map[string]float64{"2026-12-27": 1, "2026-12-28": 2, "2026-12-31": 4, "2027-01-01": 8, "2027-01-03": 16} {
		e.energy.Days[d] = v
	}
	l := e.energyLiveLocked(clock("2027-01-03 12:00")) // Sonntag
	near(t, "Tag", l.Day, 16)
	near(t, "Woche", l.Week, 30)
	near(t, "Monat", l.Month, 24)
	near(t, "Jahr", l.Year, 24)
	l = e.energyLiveLocked(clock("2026-12-31 23:59"))
	near(t, "Monat Dez", l.Month, 7)
	if l = e.energyLiveLocked(clock("2027-01-04 00:01")); l.Week != 0 || l.Day != 0 {
		t.Errorf("neue Woche beginnt nicht bei 0: %+v", l)
	}
}

func TestEnergyMidnightAndMeter(t *testing.T) {
	e, _ := energyEngine(t, clock("2026-12-01 00:00"))
	e.energyTickLocked(clock("2026-12-30 23:59"), 1)
	e.energyTickLocked(clock("2026-12-31 00:01"), 2)
	near(t, "30.", e.energy.Days["2026-12-30"], 1)
	near(t, "31.", e.energy.Days["2026-12-31"], 2)

	e.energyHist, e.energyStart = nil, clock("2026-12-31 07:00")
	e.energyMeterLocked(clock("2026-12-31 07:01"), clock("2026-12-31 06:30"), 1000) // vor dem Start gemessen: kein Anker
	near(t, "kein Anker", e.energy.MeterKWh, 0)
	e.energyMeterLocked(clock("2026-12-31 07:01"), time.Time{}, 1000) // ohne Messzeit
	near(t, "ohne Messzeit", e.energy.MeterKWh, 0)
	e.energyMeterLocked(clock("2026-12-31 07:10"), clock("2026-12-31 07:10"), 1000)
	e.energyTickLocked(clock("2026-12-31 07:30"), 3)
	e.energyTickLocked(clock("2026-12-31 07:50"), 5)
	now := clock("2026-12-31 08:00")
	e.energyMeterLocked(now, clock("2026-12-31 07:10"), 1000) // neu verbunden, alter Wert: nichts
	near(t, "31. wiederholt", e.energy.Days["2026-12-31"], 10)
	e.energyMeterLocked(now, clock("2026-12-31 07:40"), 1002.8) // 0,2 zu viel gezaehlt
	near(t, "31. runter", e.energy.Days["2026-12-31"], 9.8)
	near(t, "Stand", e.energy.MeterKWh, 1007.8)
	e.energyMeterLocked(now, now, 12) // andere Box
	near(t, "31. Tausch", e.energy.Days["2026-12-31"], 9.8)
	near(t, "neuer Anker", e.energy.MeterKWh, 12)
}

// Erster Start mitten in der Ladung: der alte Zaehlerwert aus der Cloud darf
// die uebernommene Ladung nicht doppelt zaehlen.
func TestEnergyStaleMeterAtStart(t *testing.T) {
	e, _ := energyEngine(t, clock("2026-12-30 15:00"))
	e.energyStart = clock("2026-12-30 15:00")
	e.energy.Days["2026-12-30"] = 0.73 // uebernommen
	e.energyMeterLocked(clock("2026-12-30 15:01"), clock("2026-12-30 14:30"), 11658.16)
	e.energyTickLocked(clock("2026-12-30 15:20"), 1)
	e.energyMeterLocked(clock("2026-12-30 15:30"), clock("2026-12-30 15:30"), 11659.89)
	near(t, "Tag", e.energy.Days["2026-12-30"], 1.73)
	near(t, "Stand", e.energy.MeterKWh, 11659.89)
}

// Neustart und Dienstpause: Werte bleiben, der Zaehler traegt nach.
func TestEnergySurvivesRestart(t *testing.T) {
	e, p := energyEngine(t, time.Now().Add(-48*time.Hour))
	now := time.Now().Add(time.Second)
	e.energyMeterLocked(now, now, 500)
	e.energyTickLocked(now, 4)
	e.Close()
	cfg := *e.cfg
	e2 := New(&cfg, p)
	near(t, "nach Neustart", e2.energyLiveLocked(now).Day, 4)
	later := time.Now().Add(time.Second)
	e2.energyMeterLocked(later, now.Add(-time.Hour), 507) // Messung aus der Pause
	// Kurz nach Mitternacht liegt die Messung am Vortag: alle Tage zaehlen.
	sum := 0.0
	for _, v := range e2.energy.Days {
		sum += v
	}
	near(t, "nachgetragen", sum, 7)
}

// Erster Start mitten in der Ladung uebernimmt den Stand der Sitzung einmal.
func TestEnergySeed(t *testing.T) {
	now := time.Now()
	e, _ := testEngine(t)
	e.energy.Since = now.Add(-2 * time.Minute)
	e.signalr, e.opMode, e.opModeKnown, e.sessionKWh = "connected", 3, true, 9
	e.energyTickLocked(now, 0.5)
	e.energyTickLocked(now, 0.5)
	near(t, "Tag", e.energyLiveLocked(now).Day, 9.5)
}

func TestEnergyHistory(t *testing.T) {
	e, p := energyEngine(t, clock("2026-12-30 17:00"))
	ctx, cancel := context.WithCancel(context.Background())
	e.EnergyHistory(ctx, func(context.Context, time.Time, time.Time) ([]PastSession, error) {
		cancel()
		return nil, errors.New("HTTP 403")
	})
	if l := e.energyLiveLocked(clock("2026-12-30 18:00")); l.Since != "2026-12-30" {
		t.Errorf("Since = %q", l.Since)
	}
	calls := 0
	fetch := func(_ context.Context, from, to time.Time) ([]PastSession, error) {
		calls++
		if !from.Equal(clock("2026-01-01 00:00")) {
			t.Errorf("from = %v", from)
		}
		return []PastSession{{clock("2026-03-01 08:00"), 30}, {clock("2026-12-29 08:00"), 10}, {clock("2026-12-30 07:00"), 5}, {clock("2026-12-30 17:30"), 99}}, nil
	}
	e.EnergyHistory(context.Background(), fetch)
	e.EnergyHistory(context.Background(), fetch)
	l := e.energyLiveLocked(clock("2026-12-30 18:00"))
	near(t, "Tag", l.Day, 5)
	near(t, "Woche", l.Week, 15)
	near(t, "Jahr", l.Year, 45)
	if calls != 1 || l.Since != "" {
		t.Errorf("calls = %d, Since = %q", calls, l.Since)
	}
	if f := loadEnergy(p.State, e.energy.Charger, time.Now()); !f.History || f.Days["2026-03-01"] != 30 {
		t.Errorf("nicht gesichert: %+v", f)
	}
}
