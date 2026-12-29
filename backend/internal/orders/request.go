package orders

import (
	"fmt"
	"regexp"

	"github.com/shopspring/decimal"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/apperr"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/market"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/matching"
)

const maximumQuantity = 1_000_000

var clientIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type Request struct {
	ClientOrderID string        `json:"client_order_id"`
	Symbol        string        `json:"symbol"`
	Side          matching.Side `json:"side"`
	Type          Type          `json:"type"`
	TimeInForce   TimeInForce   `json:"time_in_force"`
	Quantity      int64         `json:"quantity"`
	LimitPrice    *string       `json:"limit_price"`

	limit *decimal.Decimal
}

func (r *Request) normalise(needsClientID bool) error {
	problems := map[string]string{}
	if needsClientID && !clientIDPattern.MatchString(r.ClientOrderID) {
		problems["client_order_id"] = "Use 1 to 64 letters, digits, hyphens or underscores."
	}
	if r.Symbol = market.NormaliseSymbol(r.Symbol); r.Symbol == "" {
		problems["symbol"] = "Choose a listed stock."
	}
	if r.Side != matching.Buy && r.Side != matching.Sell {
		problems["side"] = "Use BUY or SELL."
	}
	if r.Quantity < 1 || r.Quantity > maximumQuantity {
		problems["quantity"] = fmt.Sprintf("Enter a whole number from 1 to %d.", maximumQuantity)
	}
	switch r.Type {
	case Market:
		r.normaliseMarket(problems)
	default:
		problems["type"] = "Use MARKET."
	}
	if len(problems) > 0 {
		return apperr.Validation(problems)
	}
	return nil
}

func (r *Request) normaliseMarket(problems map[string]string) {
	if r.LimitPrice != nil {
		problems["limit_price"] = "A market order has no limit price."
	}
	if r.TimeInForce == "" {
		r.TimeInForce = Day
	}
	if r.TimeInForce != Day {
		problems["time_in_force"] = "A market order lasts until the market closes. Use DAY."
	}
}

func (r *Request) sameAs(order Order) bool {
	samePrice := (r.limit == nil) == (order.LimitPrice == nil) && (r.limit == nil || r.limit.Equal(*order.LimitPrice))
	return samePrice && r.Symbol == order.Symbol && r.Side == order.Side && r.Type == order.Type &&
		r.TimeInForce == order.TimeInForce && r.Quantity == order.Quantity
}
