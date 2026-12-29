package portfolio

import "github.com/shopspring/decimal"

const moneyPlaces = 2

var feeRate = decimal.New(1, -3)

type Position struct {
	Quantity  int64
	CostBasis decimal.Decimal
}

type Execution struct {
	Gross    decimal.Decimal
	Fee      decimal.Decimal
	Realised decimal.Decimal
	Position Position
}

func Gross(price decimal.Decimal, quantity int64) decimal.Decimal {
	return price.Mul(decimal.NewFromInt(quantity))
}

func Fee(gross decimal.Decimal) decimal.Decimal {
	return gross.Mul(feeRate).RoundFloor(moneyPlaces)
}

func Reservation(price decimal.Decimal, quantity int64) decimal.Decimal {
	gross := Gross(price, quantity)
	return gross.Add(Fee(gross))
}

func (p Position) Buy(price decimal.Decimal, quantity int64) Execution {
	gross := Gross(price, quantity)
	fee := Fee(gross)
	return Execution{
		Gross: gross, Fee: fee,
		Position: Position{Quantity: p.Quantity + quantity, CostBasis: p.CostBasis.Add(gross).Add(fee)},
	}
}

func (p Position) Sell(price decimal.Decimal, quantity int64) Execution {
	gross := Gross(price, quantity)
	fee := Fee(gross)
	cost := p.CostBasis
	if quantity < p.Quantity {
		cost = p.CostBasis.Mul(decimal.NewFromInt(quantity)).Div(decimal.NewFromInt(p.Quantity)).RoundFloor(moneyPlaces)
	}
	return Execution{
		Gross: gross, Fee: fee, Realised: gross.Sub(fee).Sub(cost),
		Position: Position{Quantity: p.Quantity - quantity, CostBasis: p.CostBasis.Sub(cost)},
	}
}
