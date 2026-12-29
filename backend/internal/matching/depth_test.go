package matching

import (
	"reflect"
	"testing"

	"github.com/shopspring/decimal"
)

func TestSimulatedDepth(t *testing.T) {
	t.Parallel()
	price, tick := decimal.RequireFromString("100.00"), decimal.RequireFromString("0.05")
	depth := SimulatedDepth(price, tick, 1000, 1, 2)
	if len(depth.Bids) != DepthLevels || len(depth.Asks) != DepthLevels {
		t.Fatalf("depth = %+v", depth)
	}
	for i := range DepthLevels {
		distance := tick.Mul(decimal.NewFromInt(int64(i + 1)))
		if !depth.Bids[i].Price.Equal(price.Sub(distance)) || !depth.Asks[i].Price.Equal(price.Add(distance)) {
			t.Fatalf("level %d: %+v, %+v", i, depth.Bids[i], depth.Asks[i])
		}
		if depth.Bids[i].Quantity < 500 || depth.Asks[i].Quantity < 500 {
			t.Fatalf("level %d is too small", i)
		}
	}
	if !reflect.DeepEqual(depth, SimulatedDepth(price, tick, 1000, 1, 2)) {
		t.Fatal("the same step gave a different book")
	}
	if len(SimulatedDepth(price, tick, 0, 1, 2).Bids) != 0 {
		t.Fatal("a closed market has depth")
	}
	if low := SimulatedDepth(tick, tick, 10, 1, 2); len(low.Bids) != 0 || len(low.Asks) != DepthLevels {
		t.Fatalf("depth at the lowest price = %+v", low)
	}
}
