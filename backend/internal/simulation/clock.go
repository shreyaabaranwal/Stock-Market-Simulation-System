package simulation

import "time"

type Phase string

const (
	PreMarket Phase = "PRE_MARKET"
	Open      Phase = "OPEN"
	Closed    Phase = "CLOSED"
)

const (
	preMarketMinute = 9 * 60
	openMinute      = 9*60 + 15
	closeMinute     = 15*60 + 30

	SessionMinutes     = closeMinute - openMinute
	TickLength         = 15 * time.Second
	TicksPerMinute     = int(time.Minute / TickLength)
	TicksPerSession    = SessionMinutes * TicksPerMinute
	tradingDaysPerYear = 252
)

var IST = time.FixedZone("IST", 5*60*60+30*60)

func PhaseAt(at time.Time) Phase {
	local := at.In(IST)
	if !isTradingDay(local) {
		return Closed
	}
	switch minute := minuteOfDay(local); {
	case minute < preMarketMinute || minute >= closeMinute:
		return Closed
	case minute < openMinute:
		return PreMarket
	default:
		return Open
	}
}

func NextTick(at time.Time) time.Time {
	if PhaseAt(at) == Closed {
		return NextSession(at)
	}
	return at.Add(TickLength)
}

func NextSession(at time.Time) time.Time {
	local := at.In(IST)
	start := atMinute(local, preMarketMinute)
	for !start.After(local) || !isTradingDay(start) {
		start = start.AddDate(0, 0, 1)
	}
	return start
}

func PreviousTradingDay(at time.Time) time.Time {
	day := at.In(IST).AddDate(0, 0, -1)
	for !isTradingDay(day) {
		day = day.AddDate(0, 0, -1)
	}
	return SessionOpen(day)
}

func SessionOpen(at time.Time) time.Time {
	return atMinute(at.In(IST), openMinute)
}

func SessionClose(at time.Time) time.Time {
	return atMinute(at.In(IST), closeMinute)
}

func isTradingDay(local time.Time) bool {
	return local.Weekday() != time.Saturday && local.Weekday() != time.Sunday
}

func minuteOfDay(local time.Time) int {
	return local.Hour()*60 + local.Minute()
}

func atMinute(local time.Time, minute int) time.Time {
	return time.Date(local.Year(), local.Month(), local.Day(), minute/60, minute%60, 0, 0, IST)
}
