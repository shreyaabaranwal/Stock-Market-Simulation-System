package portfolio

import (
	"math/rand/v2"
	"testing"

	"github.com/shopspring/decimal"
)

func amount(value string) decimal.Decimal {
	return decimal.RequireFromString(value)
}

func TestHandWorkedTrades(t *testing.T) {
	t.Parallel()
	var position Position
	steps := []struct {
		side                                 string
		price                                string
		quantity                             int64
		gross, fee, realised, remainingBasis string
	}{
		{"BUY", "100.00", 10, "1000.00", "1.00", "0", "1001.00"},
		{"BUY", "110.55", 3, "331.65", "0.33", "0", "1332.98"},
		{"SELL", "120.05", 5, "600.25", "0.60", "86.97", "820.30"},
		{"SELL", "90.00", 8, "720.00", "0.72", "-101.02", "0"},
	}
	for i, step := range steps {
		var got Execution
		if step.side == "BUY" {
			got = position.Buy(amount(step.price), step.quantity)
		} else {
			got = position.Sell(amount(step.price), step.quantity)
		}
		if !got.Gross.Equal(amount(step.gross)) || !got.Fee.Equal(amount(step.fee)) ||
			!got.Realised.Equal(amount(step.realised)) || !got.Position.CostBasis.Equal(amount(step.remainingBasis)) {
			t.Fatalf("step %d: %+v", i+1, got)
		}
		position = got.Position
	}
	if position.Quantity != 0 {
		t.Fatalf("%d shares remain", position.Quantity)
	}
}

func TestFeesRoundDownSoPartsNeverExceedTheReservation(t *testing.T) {
	t.Parallel()
	if fee := Fee(amount("19.99")); !fee.Equal(amount("0.01")) {
		t.Fatalf("fee = %s", fee)
	}
	seed := rand.Uint64()
	random := rand.New(rand.NewPCG(seed, 0))
	for range 5000 {
		limit := decimal.New(random.Int64N(500_000)+5, -2)
		remaining := random.Int64N(2000) + 1
		reserved := Reservation(limit, remaining)
		for remaining > 0 {
			part := random.Int64N(remaining) + 1
			price := limit.Mul(decimal.New(random.Int64N(100)+1, -2)).RoundCeil(moneyPlaces)
			spent := Position{}.Buy(price, part).Position.CostBasis
			remaining -= part
			reserved = reserved.Sub(spent)
			if reserved.LessThan(Reservation(limit, remaining)) {
				t.Fatalf("seed %d: limit %s leaves %s for %d shares", seed, limit, reserved, remaining)
			}
		}
	}
}

func TestProfitIdentityHoldsForRandomTrades(t *testing.T) {
	t.Parallel()
	seed := rand.Uint64()
	random := rand.New(rand.NewPCG(seed, 0))
	for range 200 {
		var position Position
		cash, realised := decimal.Zero, decimal.Zero
		for range 60 {
			price := decimal.New(random.Int64N(1_000_000)+5, -2)
			if position.Quantity > 0 && random.IntN(2) == 0 {
				done := position.Sell(price, random.Int64N(position.Quantity)+1)
				cash = cash.Add(done.Gross).Sub(done.Fee)
				realised, position = realised.Add(done.Realised), done.Position
			} else {
				done := position.Buy(price, random.Int64N(500)+1)
				cash = cash.Sub(done.Gross).Sub(done.Fee)
				position = done.Position
			}
			value := Gross(price, position.Quantity)
			if !cash.Add(value).Equal(realised.Add(value.Sub(position.CostBasis))) {
				t.Fatalf("seed %d: cash %s, realised %s, position %+v", seed, cash, realised, position)
			}
			if position.CostBasis.IsNegative() || (position.Quantity == 0 && !position.CostBasis.IsZero()) {
				t.Fatalf("seed %d: position %+v", seed, position)
			}
		}
	}
}
