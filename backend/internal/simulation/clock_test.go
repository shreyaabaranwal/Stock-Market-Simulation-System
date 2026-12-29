package simulation

import (
	"testing"
	"time"
)

func ist(value string) time.Time {
	at, err := time.ParseInLocation("2006-01-02 15:04:05", value, IST)
	if err != nil {
		panic(err)
	}
	return at
}

func TestPhases(t *testing.T) {
	t.Parallel()
	cases := map[string]Phase{
		"2026-01-05 08:59:59": Closed,
		"2026-01-05 09:00:00": PreMarket,
		"2026-01-05 09:14:45": PreMarket,
		"2026-01-05 09:15:00": Open,
		"2026-01-05 15:29:45": Open,
		"2026-01-05 15:30:00": Closed,
		"2026-01-10 11:00:00": Closed,
		"2026-01-11 11:00:00": Closed,
	}
	for at, expected := range cases {
		if got := PhaseAt(ist(at).UTC()); got != expected {
			t.Errorf("%s: got %s, expected %s", at, got, expected)
		}
	}
}

func TestAWeekOfTicks(t *testing.T) {
	t.Parallel()
	at := ist("2026-01-02 15:30:00")
	counts := map[Phase]int{}
	for at.Before(ist("2026-01-09 15:30:00")) {
		next := NextTick(at)
		if !next.After(at) {
			t.Fatalf("clock stopped at %s", at)
		}
		at = next
		counts[PhaseAt(at)]++
	}
	if counts[Open] != 5*TicksPerSession || counts[PreMarket] != 5*15*TicksPerMinute || counts[Closed] != 5 {
		t.Fatalf("counts = %v", counts)
	}
}

func TestClosedPeriodsLeadToTheNextTradingDay(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"2026-01-05 08:00:00": "2026-01-05 09:00:00",
		"2026-01-05 15:30:00": "2026-01-06 09:00:00",
		"2026-01-09 15:30:00": "2026-01-12 09:00:00",
		"2026-01-11 12:00:00": "2026-01-12 09:00:00",
	}
	for from, expected := range cases {
		if got := NextTick(ist(from)); !got.Equal(ist(expected)) {
			t.Errorf("%s: got %s", from, got)
		}
	}
	if got := PreviousTradingDay(ist("2026-01-12 10:00:00")); !got.Equal(ist("2026-01-09 09:15:00")) {
		t.Errorf("previous trading day = %s", got)
	}
}
