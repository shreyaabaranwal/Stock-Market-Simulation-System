package tests

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/simulation"
)

const (
	fixedSeeds       = 20
	freshSeeds       = 4
	operationsPerRun = 120
)

var decimalTick = decimal.New(5, -2)

var randomSymbols = []string{"TCS", "SBIN", "ITC"}

type gambler struct {
	*exchange
	random  *rand.Rand
	clients []*client
	sent    []map[string]any
	owners  []*client
	next    int
	actions map[string]int
	mutex   sync.Mutex
}

func TestRandomTradingKeepsEveryMoneyRule(t *testing.T) {
	t.Parallel()
	seeds := make([]uint64, 0, fixedSeeds+freshSeeds)
	for seed := range uint64(fixedSeeds) {
		seeds = append(seeds, seed+1)
	}
	for range freshSeeds {
		seeds = append(seeds, rand.Uint64())
	}
	for _, seed := range seeds {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			t.Parallel()
			g := &gambler{exchange: openExchange(t), random: rand.New(rand.NewPCG(seed, 0)), actions: map[string]int{}}
			for range 3 {
				c, _ := g.register(t)
				g.clients = append(g.clients, c)
			}
			for step := range operationsPerRun {
				action := g.act(t)
				g.actions[action]++
				if problems := moneyProblems(t, g.Database); len(problems) > 0 {
					t.Fatalf("seed %d, step %d, after %s: %v", seed, step, action, problems)
				}
			}
			if trades := count(t, g.Database, "SELECT count(*) FROM trades"); trades < 10 {
				t.Fatalf("seed %d made only %d trades: %v", seed, trades, g.actions)
			}
		})
	}
}

func (g *gambler) act(t *testing.T) string {
	switch choice := g.random.IntN(100); {
	case choice < 45:
		g.send(t, g.pick(), g.newOrder())
		return "order"
	case choice < 55:
		var group sync.WaitGroup
		for range 6 {
			c, order := g.pick(), g.newOrder()
			group.Go(func() { g.send(t, c, order) })
		}
		group.Go(func() { _ = g.processor.AfterTick(t.Context(), g.at, simulation.PhaseAt(g.at)) })
		group.Wait()
		return "burst"
	case choice < 62 && len(g.sent) > 0:
		repeated := g.random.IntN(len(g.sent))
		g.send(t, g.owners[repeated], g.sent[repeated])
		return "repeat"
	case choice < 95:
		g.movePrice(t)
		g.process(t)
		return "tick"
	default:
		g.moveClock(t, simulation.SessionClose(g.at))
		g.process(t)
		if active := count(t, g.Database, "SELECT count(*) FROM orders WHERE time_in_force = 'DAY' AND status IN ('OPEN', 'PARTIALLY_FILLED')"); active != 0 {
			t.Fatalf("%d day orders outlived the session", active)
		}
		g.moveClock(t, simulation.SessionOpen(simulation.NextSession(g.at)))
		g.movePrice(t)
		return "close"
	}
}

func (g *gambler) pick() *client {
	return g.clients[g.random.IntN(len(g.clients))]
}

func (g *gambler) newOrder() map[string]any {
	g.next++
	side := []string{"BUY", "BUY", "SELL"}[g.random.IntN(3)]
	quantity := g.random.Int64N(400) + 1
	if g.random.IntN(8) == 0 {
		quantity *= 40
	}
	return marketOrder(fmt.Sprintf("r%d", g.next), side, randomSymbols[g.random.IntN(len(randomSymbols))], quantity)
}

func (g *gambler) send(t *testing.T, c *client, order map[string]any) {
	got := c.send(http.MethodPost, "/api/v1/orders", order)
	if !slices.Contains([]int{200, 201, 422}, got.status) {
		t.Errorf("order %v: %d %s", order, got.status, got.body)
	}
	g.mutex.Lock()
	defer g.mutex.Unlock()
	g.sent, g.owners = append(g.sent, order), append(g.owners, c)
}

func (g *gambler) movePrice(t *testing.T) {
	t.Helper()
	for _, symbol := range randomSymbols {
		price := simulation.RoundToTick(20+280*g.random.Float64(), decimalTick)
		if g.random.IntN(3) > 0 {
			price = simulation.RoundToTick(95+10*g.random.Float64(), decimalTick)
		}
		g.quote(t, symbol, price.StringFixed(2), g.random.Int64N(600))
	}
	g.moveClock(t, g.at.Add(time.Second))
}
