package simulation

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func amount(value string) decimal.Decimal {
	return decimal.RequireFromString(value)
}

func TestBucketStarts(t *testing.T) {
	t.Parallel()
	cases := []struct {
		timeframe    Timeframe
		at, expected string
	}{
		{Minute, "2026-01-07 10:07:45", "2026-01-07 10:07:00"},
		{FiveMinutes, "2026-01-07 09:19:59", "2026-01-07 09:15:00"},
		{FiveMinutes, "2026-01-07 09:20:00", "2026-01-07 09:20:00"},
		{FifteenMinutes, "2026-01-07 09:29:00", "2026-01-07 09:15:00"},
		{Hour, "2026-01-07 10:14:00", "2026-01-07 09:15:00"},
		{Hour, "2026-01-07 10:15:00", "2026-01-07 10:15:00"},
		{Hour, "2026-01-07 15:29:00", "2026-01-07 15:15:00"},
		{Day, "2026-01-07 15:29:00", "2026-01-07 09:15:00"},
		{Week, "2026-01-07 09:15:00", "2026-01-05 09:15:00"},
		{Week, "2026-01-05 09:15:00", "2026-01-05 09:15:00"},
		{Week, "2026-01-09 09:15:00", "2026-01-05 09:15:00"},
		{Month, "2026-01-30 09:15:00", "2026-01-01 09:15:00"},
	}
	for _, test := range cases {
		if got := test.timeframe.BucketStart(ist(test.at).UTC()); !got.Equal(ist(test.expected)) {
			t.Errorf("%s at %s: got %s", test.timeframe, test.at, got)
		}
	}
}

func TestAggregateHandWorkedExample(t *testing.T) {
	t.Parallel()
	source := []Candle{
		{Start: ist("2026-01-07 09:15:00"), Open: amount("100"), High: amount("103"), Low: amount("99"), Close: amount("102"), Volume: 10},
		{Start: ist("2026-01-07 09:17:00"), Open: amount("102"), High: amount("110"), Low: amount("101"), Close: amount("108"), Volume: 5},
		{Start: ist("2026-01-07 09:19:00"), Open: amount("108"), High: amount("109"), Low: amount("95"), Close: amount("96"), Volume: 7},
		{Start: ist("2026-01-07 09:20:00"), Open: amount("96"), High: amount("97"), Low: amount("96"), Close: amount("97"), Volume: 1},
	}
	got := Aggregate(source, FiveMinutes)
	expected := []Candle{
		{Start: ist("2026-01-07 09:15:00"), Open: amount("100"), High: amount("110"), Low: amount("95"), Close: amount("96"), Volume: 22},
		{Start: ist("2026-01-07 09:20:00"), Open: amount("96"), High: amount("97"), Low: amount("96"), Close: amount("97"), Volume: 1},
	}
	assertSameCandles(t, got, expected)
	if len(Aggregate(nil, Hour)) != 0 {
		t.Error("no source candles must give no candles")
	}
}

func TestAggregatingInStagesGivesTheSameCandles(t *testing.T) {
	t.Parallel()
	minutes := sessionCandles(t, 3)
	for _, stages := range [][]Timeframe{{FiveMinutes, FifteenMinutes, Hour, Day}, {FiveMinutes, Hour}, {Day, Week}} {
		staged := minutes
		for _, timeframe := range stages {
			staged = Aggregate(staged, timeframe)
		}
		assertSameCandles(t, staged, Aggregate(minutes, stages[len(stages)-1]))
	}
}

func assertSameCandles(t *testing.T, got, expected []Candle) {
	t.Helper()
	if len(got) != len(expected) {
		t.Fatalf("got %d candles, expected %d", len(got), len(expected))
	}
	for i := range got {
		if !got[i].Start.Equal(expected[i].Start) || !got[i].Open.Equal(expected[i].Open) ||
			!got[i].High.Equal(expected[i].High) || !got[i].Low.Equal(expected[i].Low) ||
			!got[i].Close.Equal(expected[i].Close) || got[i].Volume != expected[i].Volume {
			t.Fatalf("candle %d: got %+v, expected %+v", i, got[i], expected[i])
		}
	}
}

func sessionCandles(t *testing.T, sessions int) []Candle {
	t.Helper()
	var ticks []Candle
	run(t, 7, sessions, TickLength, func(at time.Time, result Result) {
		ticks = append(ticks, NewCandle(at, result.Quotes[0].Price, result.Quotes[0].Volume))
	})
	return Aggregate(ticks, Minute)
}
