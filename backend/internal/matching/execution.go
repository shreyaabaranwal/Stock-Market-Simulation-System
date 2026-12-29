package matching

import "github.com/shopspring/decimal"

type Side string

const (
	Buy  Side = "BUY"
	Sell Side = "SELL"
)

var (
	baseSlippage    = decimal.New(2, -4)
	sizeSlippage    = decimal.New(1, -1)
	largestSlippage = decimal.New(15, -3)
	protectionRange = decimal.New(3, -2)
)

type Quote struct {
	Price         decimal.Decimal
	TickSize      decimal.Decimal
	AverageVolume int64
	BuyLiquidity  int64
	SellLiquidity int64
}

func (q Quote) Liquidity(side Side) int64 {
	if side == Buy {
		return q.BuyLiquidity
	}
	return q.SellLiquidity
}

type Order struct {
	Side     Side
	Market   bool
	Limit    decimal.Decimal
	Quantity int64
	Filled   int64
}

func (o Order) Remaining() int64 {
	return o.Quantity - o.Filled
}

type Fill struct {
	Quantity int64
	Price    decimal.Decimal
}

func SlippedPrice(side Side, quote Quote, quantity int64) decimal.Decimal {
	share := decimal.NewFromInt(quantity).Div(decimal.NewFromInt(quote.AverageVolume))
	return worsen(side, quote, decimal.Min(baseSlippage.Add(sizeSlippage.Mul(share)), largestSlippage))
}

func ProtectionPrice(side Side, quote Quote) decimal.Decimal {
	return worsen(side, quote, protectionRange)
}

func worsen(side Side, quote Quote, rate decimal.Decimal) decimal.Decimal {
	one := decimal.NewFromInt(1)
	if side == Buy {
		return quote.Price.Mul(one.Add(rate)).Div(quote.TickSize).Ceil().Mul(quote.TickSize)
	}
	return decimal.Max(quote.Price.Mul(one.Sub(rate)).Div(quote.TickSize).Floor().Mul(quote.TickSize), quote.TickSize)
}

func Match(order Order, quote Quote) (Fill, bool) {
	quantity := min(order.Remaining(), quote.Liquidity(order.Side))
	if quantity <= 0 {
		return Fill{}, false
	}
	price := quote.Price
	if order.Market {
		price = SlippedPrice(order.Side, quote, order.Quantity)
	}
	if !acceptable(order, price) {
		return Fill{}, false
	}
	return Fill{Quantity: quantity, Price: price}, true
}

func acceptable(order Order, price decimal.Decimal) bool {
	if order.Side == Buy {
		return price.LessThanOrEqual(order.Limit)
	}
	return price.GreaterThanOrEqual(order.Limit)
}
