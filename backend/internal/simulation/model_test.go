package simulation

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"
)

var testStocks = []Stock{
	{Symbol: "CALM", Name: "Calm", Sector: "FMCG", TickSize: amount("0.05"), Beta: 0.6, AnnualVolatility: 0.20, AverageDailyVolume: 5_000_000},
	{Symbol: "EVEN", Name: "Even", Sector: "IT", TickSize: amount("0.05"), Beta: 1.0, AnnualVolatility: 0.26, AverageDailyVolume: 2_000_000},
	{Symbol: "WILD", Name: "Wild", Sector: "Auto", TickSize: amount("0.10"), Beta: 1.5, AnnualVolatility: 0.38, AverageDailyVolume: 9_000_000},
}

var testPrices = []float64{450, 1500, 800}

func run(t *testing.T, seed uint64, sessions int, length time.Duration, visit func(time.Time, Result)) {
	t.Helper()
	model := NewModel(seed, testStocks)
	state, err := model.Start(testPrices)
	if err != nil {
		t.Fatal(err)
	}
	day := ist("2026-01-05 09:15:00")
	for range sessions {
		for at := day; at.Before(SessionClose(day)); at = at.Add(length) {
			result, err := model.Advance(state, at, length)
			if err != nil {
				t.Fatal(err)
			}
			visit(at, result)
			state = result.State
		}
		day = SessionOpen(NextSession(SessionClose(day)))
	}
}

func TestSameSeedGivesTheSameMarket(t *testing.T) {
	t.Parallel()
	record := func(seed uint64) []Result {
		var results []Result
		run(t, seed, 2, TickLength, func(_ time.Time, result Result) { results = append(results, result) })
		return results
	}
	first := record(42)
	if !reflect.DeepEqual(first, record(42)) {
		t.Fatal("the same seed gave different prices, volumes or events")
	}
	if reflect.DeepEqual(first, record(43)) {
		t.Fatal("different seeds gave the same market")
	}
}

func TestSavedStateContinuesExactly(t *testing.T) {
	t.Parallel()
	model := NewModel(9, testStocks)
	state, err := model.Start(testPrices)
	if err != nil {
		t.Fatal(err)
	}
	restored := state
	at := ist("2026-01-05 09:15:00")
	for range 1000 {
		expected, err := model.Advance(state, at, TickLength)
		if err != nil {
			t.Fatal(err)
		}
		got, err := NewModel(9, testStocks).Advance(restored, at, TickLength)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, expected) {
			t.Fatalf("step %d differs after a restart", state.Step)
		}
		state = expected.State
		encoded, err := json.Marshal(got.State)
		if err != nil {
			t.Fatal(err)
		}
		restored = State{}
		if err := json.Unmarshal(encoded, &restored); err != nil {
			t.Fatal(err)
		}
		at = at.Add(TickLength)
	}
}

func TestMismatchedStateIsRefused(t *testing.T) {
	t.Parallel()
	model := NewModel(1, testStocks)
	valid, err := model.Start(testPrices)
	if err != nil {
		t.Fatal(err)
	}
	changes := map[string]func(*State){
		"regime":  func(s *State) { s.Regime = "" },
		"missing": func(s *State) { s.Stocks = s.Stocks[:1] },
		"symbol":  func(s *State) { s.Stocks[0].Symbol = "OTHER" },
		"price":   func(s *State) { s.Stocks[0].Price = math.NaN() },
	}
	for name, change := range changes {
		state := valid
		state.Stocks = append([]StockState{}, valid.Stocks...)
		change(&state)
		if _, err := model.Advance(state, ist("2026-01-05 09:15:00"), TickLength); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := model.Start(testPrices[:1]); err == nil {
		t.Error("missing starting prices were accepted")
	}
}

func TestLongRunStatistics(t *testing.T) {
	t.Parallel()
	const sessions = 3000
	const length = 15 * time.Minute
	stepsPerYear := float64(tradingDaysPerYear) * SessionMinutes / length.Minutes()

	previous := append([]float64{}, testPrices...)
	returns := make([][]float64, len(testStocks))
	regimeSteps := map[Regime]int{}
	regimeMove := map[Regime]float64{}
	events := map[bool]int{}
	volume := make([]float64, len(testStocks))
	run(t, 2026, sessions, length, func(_ time.Time, result Result) {
		regimeSteps[result.State.Regime]++
		for i, stock := range result.State.Stocks {
			move := math.Log(stock.Price / previous[i])
			previous[i] = stock.Price
			returns[i] = append(returns[i], move)
			regimeMove[result.State.Regime] += move
			volume[i] += float64(result.Quotes[i].Volume)
		}
		for _, event := range result.Events {
			events[event.Symbol == ""]++
		}
	})

	for i, stock := range testStocks {
		volatility := math.Sqrt(covariance(returns[i], returns[i]) * stepsPerYear)
		if ratio := volatility / stock.AnnualVolatility; ratio < 0.9 || ratio > 1.1 {
			t.Errorf("%s volatility %.3f, configured %.3f", stock.Symbol, volatility, stock.AnnualVolatility)
		}
		if ratio := volume[i] / sessions / float64(stock.AverageDailyVolume); ratio < 0.9 || ratio > 1.1 {
			t.Errorf("%s volume is %.2f of its average", stock.Symbol, ratio)
		}
		for j := range i {
			got := covariance(returns[i], returns[j]) * stepsPerYear
			expected := stock.Beta * testStocks[j].Beta * marketVolatility * marketVolatility
			if ratio := got / expected; ratio < 0.8 || ratio > 1.2 {
				t.Errorf("%s and %s covariance is %.2f of what their betas imply", stock.Symbol, testStocks[j].Symbol, ratio)
			}
		}
	}
	for regime, traits := range regimes {
		share := float64(regimeSteps[regime]) / float64(len(returns[0]))
		if expected := traits.meanDays / 70; share < expected-0.12 || share > expected+0.12 {
			t.Errorf("%s lasts %.2f of the time, expected about %.2f", regime, share, expected)
		}
	}
	average := func(regime Regime) float64 { return regimeMove[regime] / float64(regimeSteps[regime]) }
	if average(Bullish) <= average(Sideways) || average(Sideways) <= average(Bearish) || average(Bearish) >= 0 {
		t.Errorf("average moves: bullish %g, sideways %g, bearish %g", average(Bullish), average(Sideways), average(Bearish))
	}
	if perDay := float64(events[true]) / sessions; perDay < 0.6 || perDay > 0.8 {
		t.Errorf("%.2f market events per day", perDay)
	}
	if perDay := float64(events[false]) / sessions / float64(len(testStocks)); perDay < 0.2 || perDay > 0.3 {
		t.Errorf("%.2f company events per stock per day", perDay)
	}
}

func TestVolumeFollowsTheClockAndLargeMoves(t *testing.T) {
	t.Parallel()
	var edges, middle, quiet, busy float64
	var quietSteps, busySteps int
	previous := testPrices[1]
	run(t, 5, 40, TickLength, func(at time.Time, result Result) {
		traded := float64(result.Quotes[1].Volume)
		minute := at.Sub(SessionOpen(at)).Minutes()
		if minute < 60 || minute >= SessionMinutes-60 {
			edges += traded
		} else if minute >= 130 && minute < 250 {
			middle += traded
			price := result.State.Stocks[1].Price
			if math.Abs(math.Log(price/previous)) > 0.0006 {
				busy, busySteps = busy+traded, busySteps+1
			} else {
				quiet, quietSteps = quiet+traded, quietSteps+1
			}
		}
		previous = result.State.Stocks[1].Price
	})
	if ratio := edges / middle; ratio < 1.8 {
		t.Errorf("open and close trade only %.2f times the midday volume", ratio)
	}
	if ratio := (busy / float64(busySteps)) / (quiet / float64(quietSteps)); ratio < 1.3 {
		t.Errorf("large moves trade only %.2f times the usual volume", ratio)
	}
}

func TestEventsMoveThePriceGradually(t *testing.T) {
	t.Parallel()
	event := Event{Symbol: "EVEN", Impact: 0.02, Minutes: 5}
	effects := []Effect{event.effect()}
	total := 0.0
	ticks := 0
	for len(effects) > 0 {
		var moves map[string]float64
		moves, effects = spend(effects, TickLength.Minutes())
		if moves["EVEN"] > 0.02/19 {
			t.Fatalf("one tick moved %.4f", moves["EVEN"])
		}
		total += moves["EVEN"]
		ticks++
	}
	if ticks != 5*TicksPerMinute || math.Abs(total-0.02) > 1e-12 {
		t.Fatalf("%d ticks moved %.6f", ticks, total)
	}

	run(t, 11, 60, TickLength, func(_ time.Time, result Result) {
		for _, event := range result.Events {
			if event.Headline == "" || event.Impact == 0 || event.Minutes < minimumEventMinutes || event.Minutes > maximumEventMinutes {
				t.Fatalf("event = %+v", event)
			}
		}
	})
}

func TestQuotesAreOnTheTickAndNeverJump(t *testing.T) {
	t.Parallel()
	previous := append([]float64{}, testPrices...)
	run(t, 3, 40, TickLength, func(at time.Time, result Result) {
		for i, quote := range result.Quotes {
			if !quote.Price.Mod(testStocks[i].TickSize).IsZero() || !quote.Price.IsPositive() || quote.Volume < 0 {
				t.Fatalf("quote = %+v", quote)
			}
			price := result.State.Stocks[i].Price
			if move := math.Abs(price/previous[i] - 1); move > 0.01 {
				t.Fatalf("%s moved %.2f%% in one tick at %s", quote.Symbol, move*100, at)
			}
			previous[i] = price
		}
	})
}

func TestRoundToTick(t *testing.T) {
	t.Parallel()
	for price, expected := range map[float64]string{100.024: "100", 100.026: "100.05", 0.001: "0.05", 99.975: "100"} {
		if got := RoundToTick(price, amount("0.05")); !got.Equal(amount(expected)) {
			t.Errorf("%v: got %s", price, got)
		}
	}
}

func covariance(a, b []float64) float64 {
	var sumA, sumB float64
	for i := range a {
		sumA += a[i]
		sumB += b[i]
	}
	meanA, meanB := sumA/float64(len(a)), sumB/float64(len(b))
	var sum float64
	for i := range a {
		sum += (a[i] - meanA) * (b[i] - meanB)
	}
	return sum / float64(len(a)-1)
}
