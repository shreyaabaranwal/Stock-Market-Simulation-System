package simulation

import (
	"math"
	"math/rand/v2"
	"strings"
	"time"
)

const (
	marketEventsPerDay    = 0.7
	marketImpactMinimum   = 0.002
	marketImpactMaximum   = 0.008
	companyEventsPerDay   = 0.25
	companyImpactMinimum  = 0.003
	companyImpactMaximum  = 0.02
	minimumEventMinutes   = 5
	maximumEventMinutes   = 20
	impactPrecision       = 1e5
	remainingMinuteMargin = 1e-9
)

var (
	marketEventVariance  = eventVariance(marketEventsPerDay, marketImpactMinimum, marketImpactMaximum)
	companyEventVariance = eventVariance(companyEventsPerDay, companyImpactMinimum, companyImpactMaximum)
)

type Event struct {
	Symbol   string
	Headline string
	Impact   float64
	Minutes  int
	Start    time.Time
}

type Effect struct {
	Symbol    string  `json:"symbol"`
	PerMinute float64 `json:"per_minute"`
	Minutes   float64 `json:"minutes"`
}

var goodCompanyNews = []string{
	"{name} reports quarterly profit above expectations",
	"{name} wins a large multi-year contract",
	"{name} raises its full-year outlook",
	"{name} announces a cost-saving programme",
	"Analysts upgrade {name} after strong demand",
	"{name} expands into a new region",
}

var badCompanyNews = []string{
	"{name} reports quarterly profit below expectations",
	"{name} loses a major customer",
	"{name} lowers its full-year outlook",
	"{name} faces a regulatory review",
	"Analysts downgrade {name} on weak demand",
	"{name} delays a key project",
}

var goodMarketNews = []string{
	"Inflation eases more than expected",
	"Foreign investors increase their buying of equities",
	"Industrial output grows faster than forecast",
	"The central bank signals stable interest rates",
}

var badMarketNews = []string{
	"Inflation rises more than expected",
	"Foreign investors reduce their equity holdings",
	"Crude oil prices climb sharply",
	"Global markets fall on growth worries",
}

func (e Event) effect() Effect {
	return Effect{Symbol: e.Symbol, PerMinute: e.Impact / float64(e.Minutes), Minutes: float64(e.Minutes)}
}

func (m *Model) createEvents(random *rand.Rand, at time.Time, days float64) []Event {
	var events []Event
	if happens(random, marketEventsPerDay*days) {
		events = append(events, newEvent(random, at, "", "",
			goodMarketNews, badMarketNews, marketImpactMinimum, marketImpactMaximum))
	}
	for _, stock := range m.stocks {
		if happens(random, companyEventsPerDay*days) {
			events = append(events, newEvent(random, at, stock.Symbol, stock.Name,
				goodCompanyNews, badCompanyNews, companyImpactMinimum, companyImpactMaximum))
		}
	}
	return events
}

func happens(random *rand.Rand, expected float64) bool {
	return random.Float64() < 1-math.Exp(-expected)
}

func newEvent(
	random *rand.Rand, at time.Time, symbol, name string, good, bad []string, minimum, maximum float64,
) Event {
	impact := math.Round((minimum+(maximum-minimum)*random.Float64())*impactPrecision) / impactPrecision
	headlines := good
	if random.IntN(2) == 0 {
		impact, headlines = -impact, bad
	}
	return Event{
		Symbol:   symbol,
		Headline: strings.ReplaceAll(headlines[random.IntN(len(headlines))], "{name}", name),
		Impact:   impact,
		Minutes:  minimumEventMinutes + random.IntN(maximumEventMinutes-minimumEventMinutes+1),
		Start:    at,
	}
}

func spend(effects []Effect, minutes float64) (map[string]float64, []Effect) {
	moves := map[string]float64{}
	remaining := []Effect{}
	for _, effect := range effects {
		used := min(effect.Minutes, minutes)
		moves[effect.Symbol] += effect.PerMinute * used
		effect.Minutes -= used
		if effect.Minutes > remainingMinuteMargin {
			remaining = append(remaining, effect)
		}
	}
	return moves, remaining
}

func eventVariance(perDay, minimum, maximum float64) float64 {
	meanSquare := (maximum*maximum + maximum*minimum + minimum*minimum) / 3
	return perDay * meanSquare * tradingDaysPerYear
}
