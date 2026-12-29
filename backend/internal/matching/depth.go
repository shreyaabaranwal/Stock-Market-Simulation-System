package matching

import (
	"math/rand/v2"

	"github.com/shopspring/decimal"
)

const (
	DepthLevels        = 10
	depthGrowth        = 0.25
	depthSmallestShare = 0.5
)

type Level struct {
	Price    decimal.Decimal
	Quantity int64
}

type Depth struct {
	Bids []Level
	Asks []Level
}

func SimulatedDepth(price, tick decimal.Decimal, liquidity int64, seed, step int64) Depth {
	if liquidity <= 0 || seed < 0 || step < 0 {
		return Depth{}
	}
	random := rand.New(rand.NewPCG(uint64(seed), uint64(step)))
	var depth Depth
	for i := range DepthLevels {
		offset := tick.Mul(decimal.NewFromInt(int64(i + 1)))
		size := func() int64 {
			share := depthSmallestShare + random.Float64()
			return max(1, int64(float64(liquidity)*share*(1+depthGrowth*float64(i))))
		}
		bidSize, askSize := size(), size()
		if bid := price.Sub(offset); bid.IsPositive() {
			depth.Bids = append(depth.Bids, Level{Price: bid, Quantity: bidSize})
		}
		depth.Asks = append(depth.Asks, Level{Price: price.Add(offset), Quantity: askSize})
	}
	return depth
}
