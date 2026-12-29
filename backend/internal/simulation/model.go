package simulation

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"time"

	"github.com/shopspring/decimal"
)

type Regime string

const (
	Bullish  Regime = "BULLISH"
	Bearish  Regime = "BEARISH"
	Sideways Regime = "SIDEWAYS"
)

const (
	marketVolatility    = 0.14
	minimumOwnVariance  = 0.05 * 0.05
	volatilityReversion = 0.1
	volatilityOfVol     = 0.1
	volatilityLimit     = 1.0
	minimumPrice        = 1.0
	volumeNoise         = 0.4
	maximumMoveInVolume = 8.0
)

type regimeTraits struct {
	annualDrift float64
	volatility  float64
	meanDays    float64
	next        [2]Regime
}

var regimes = map[Regime]regimeTraits{
	Bullish:  {annualDrift: 0.35, volatility: 0.9, meanDays: 30, next: [2]Regime{Sideways, Bearish}},
	Bearish:  {annualDrift: -0.35, volatility: 1.35, meanDays: 15, next: [2]Regime{Sideways, Bullish}},
	Sideways: {annualDrift: 0.04, volatility: 0.8, meanDays: 25, next: [2]Regime{Bullish, Bearish}},
}

type Stock struct {
	Symbol             string
	Name               string
	Sector             string
	TickSize           decimal.Decimal
	Beta               float64
	AnnualVolatility   float64
	AverageDailyVolume int64
}

type StockState struct {
	Symbol     string  `json:"symbol"`
	Price      float64 `json:"price"`
	Volatility float64 `json:"volatility"`
}

type State struct {
	Step       uint64       `json:"step"`
	Regime     Regime       `json:"regime"`
	Volatility float64      `json:"volatility"`
	Stocks     []StockState `json:"stocks"`
	Effects    []Effect     `json:"effects"`
}

type Quote struct {
	Symbol string
	Price  decimal.Decimal
	Volume int64
}

type Result struct {
	State  State
	Quotes []Quote
	Events []Event
}

type Model struct {
	seed   uint64
	stocks []Stock
}

func NewModel(seed uint64, stocks []Stock) *Model {
	return &Model{seed: seed, stocks: stocks}
}

func (m *Model) Start(prices []float64) (State, error) {
	if len(prices) != len(m.stocks) {
		return State{}, errors.New("one starting price is needed for each stock")
	}
	state := State{Regime: Sideways, Stocks: make([]StockState, len(m.stocks)), Effects: []Effect{}}
	for i, stock := range m.stocks {
		state.Stocks[i] = StockState{Symbol: stock.Symbol, Price: prices[i]}
	}
	return state, nil
}

func (m *Model) Advance(previous State, at time.Time, length time.Duration) (Result, error) {
	if err := m.check(previous); err != nil {
		return Result{}, err
	}
	days := length.Minutes() / SessionMinutes
	years := days / tradingDaysPerYear
	rootYears := math.Sqrt(years)
	random := rand.New(rand.NewPCG(m.seed, previous.Step))

	state := State{
		Step:       previous.Step + 1,
		Regime:     nextRegime(random, previous.Regime, days),
		Volatility: nextVolatility(random, previous.Volatility, days),
		Stocks:     make([]StockState, len(m.stocks)),
	}
	events := m.createEvents(random, at, days)
	effects := append([]Effect{}, previous.Effects...)
	for _, event := range events {
		effects = append(effects, event.effect())
	}
	moves, remaining := spend(effects, length.Minutes())
	state.Effects = remaining

	traits := regimes[state.Regime]
	marketSpread := math.Sqrt(marketVolatility*marketVolatility-marketEventVariance) *
		traits.volatility * volatilityFactor(state.Volatility)
	marketMove := marketSpread*rootYears*random.NormFloat64() +
		(traits.annualDrift-marketSpread*marketSpread/2)*years + moves[""]

	quotes := make([]Quote, len(m.stocks))
	shape := volumeShape(at)
	for i, stock := range m.stocks {
		current := previous.Stocks[i]
		current.Volatility = nextVolatility(random, current.Volatility, days)

		ownVariance := stock.AnnualVolatility*stock.AnnualVolatility -
			stock.Beta*stock.Beta*marketVolatility*marketVolatility - companyEventVariance
		ownSpread := math.Sqrt(max(ownVariance, minimumOwnVariance)) * volatilityFactor(current.Volatility)
		move := stock.Beta*marketMove - ownSpread*ownSpread/2*years +
			ownSpread*rootYears*random.NormFloat64() + moves[stock.Symbol]

		current.Price = max(current.Price*math.Exp(move), minimumPrice)
		state.Stocks[i] = current
		quotes[i] = Quote{
			Symbol: stock.Symbol,
			Price:  RoundToTick(current.Price, stock.TickSize),
			Volume: tradedVolume(random, stock, days, shape, math.Abs(move)/(stock.AnnualVolatility*rootYears)),
		}
	}
	return Result{State: state, Quotes: quotes, Events: events}, nil
}

func (m *Model) check(state State) error {
	if _, known := regimes[state.Regime]; !known {
		return fmt.Errorf("unknown market regime %q", state.Regime)
	}
	if len(state.Stocks) != len(m.stocks) {
		return errors.New("saved prices do not match the listed stocks")
	}
	for i, stock := range m.stocks {
		if state.Stocks[i].Symbol != stock.Symbol || !(state.Stocks[i].Price > 0) {
			return fmt.Errorf("saved price for %s is missing", stock.Symbol)
		}
	}
	return nil
}

func RoundToTick(price float64, tick decimal.Decimal) decimal.Decimal {
	return decimal.Max(decimal.NewFromFloat(price).Div(tick).Round(0).Mul(tick), tick)
}

func nextRegime(random *rand.Rand, current Regime, days float64) Regime {
	traits := regimes[current]
	changes := random.Float64() < 1-math.Exp(-days/traits.meanDays)
	choice := random.IntN(len(traits.next))
	if changes {
		return traits.next[choice]
	}
	return current
}

func nextVolatility(random *rand.Rand, current, days float64) float64 {
	next := current - volatilityReversion*current*days + volatilityOfVol*math.Sqrt(days)*random.NormFloat64()
	return min(max(next, -volatilityLimit), volatilityLimit)
}

func volatilityFactor(logarithm float64) float64 {
	return math.Exp(logarithm - volatilityOfVol*volatilityOfVol/(2*volatilityReversion))
}

func volumeShape(at time.Time) float64 {
	elapsed := at.Sub(SessionOpen(at)).Minutes() / SessionMinutes
	distance := 2*min(max(elapsed, 0), 1) - 1
	return 0.6 + 1.2*distance*distance
}

func tradedVolume(random *rand.Rand, stock Stock, days, shape, move float64) int64 {
	noise := math.Exp(volumeNoise*random.NormFloat64() - volumeNoise*volumeNoise/2)
	reaction := 0.6 + 0.5*min(move, maximumMoveInVolume)
	return int64(math.Round(float64(stock.AverageDailyVolume) * days * shape * reaction * noise))
}
