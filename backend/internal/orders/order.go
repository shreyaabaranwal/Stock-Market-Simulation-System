package orders

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/matching"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/portfolio"
)

type (
	Type        string
	TimeInForce string
	Status      string
)

const (
	Market Type = "MARKET"
	Limit  Type = "LIMIT"

	GoodTillCancelled TimeInForce = "GTC"
	Day               TimeInForce = "DAY"

	Open            Status = "OPEN"
	PartiallyFilled Status = "PARTIALLY_FILLED"
	Filled          Status = "FILLED"
	Cancelled       Status = "CANCELLED"
	Expired         Status = "EXPIRED"
	Rejected        Status = "REJECTED"
)

type Order struct {
	ID              uuid.UUID
	UserID          uuid.UUID
	ClientOrderID   string
	Symbol          string
	Side            matching.Side
	Type            Type
	TimeInForce     TimeInForce
	Quantity        int64
	FilledQuantity  int64
	LimitPrice      *decimal.Decimal
	ProtectionPrice *decimal.Decimal
	ReservedCash    decimal.Decimal
	Status          Status
	Reason          *string
	ReasonCode      *string
	ExpiresAt       *time.Time
	SimulatedAt     time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (o *Order) Active() bool {
	return o.Status == Open || o.Status == PartiallyFilled
}

func (o *Order) Remaining() int64 {
	return o.Quantity - o.FilledQuantity
}

func (o *Order) boundary() decimal.Decimal {
	if o.LimitPrice != nil {
		return *o.LimitPrice
	}
	if o.ProtectionPrice != nil {
		return *o.ProtectionPrice
	}
	return decimal.Zero
}

func (o *Order) forMatching() matching.Order {
	return matching.Order{
		Side: o.Side, Market: o.Type == Market, Limit: o.boundary(), Quantity: o.Quantity, Filled: o.FilledQuantity,
	}
}

func (o *Order) reservationNeeded() decimal.Decimal {
	if o.Side != matching.Buy || !o.Active() {
		return decimal.Zero
	}
	return portfolio.Reservation(o.boundary(), o.Remaining())
}

func (o *Order) stop(status Status, code, reason string) {
	o.Status, o.ReasonCode, o.Reason = status, &code, &reason
}
