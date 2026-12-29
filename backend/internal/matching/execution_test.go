package matching

import (
	"testing"

	"github.com/shopspring/decimal"
)

func amount(value string) decimal.Decimal {
	return decimal.RequireFromString(value)
}

func quoteAt(price string) Quote {
	return Quote{Price: amount(price), TickSize: amount("0.05"), AverageVolume: 1_000_000, BuyLiquidity: 100, SellLiquidity: 60}
}

func TestSlippageGrowsWithSizeAndIsCapped(t *testing.T) {
	t.Parallel()
	cases := []struct {
		side     Side
		quantity int64
		expected string
	}{
		{Buy, 1, "1000.25"},
		{Sell, 1, "999.75"},
		{Buy, 10_000, "1001.20"},
		{Sell, 10_000, "998.80"},
		{Buy, 1_000_000, "1015.00"},
		{Sell, 1_000_000, "985.00"},
	}
	for _, test := range cases {
		if got := SlippedPrice(test.side, quoteAt("1000.00"), test.quantity); !got.Equal(amount(test.expected)) {
			t.Errorf("%s %d: got %s, expected %s", test.side, test.quantity, got, test.expected)
		}
	}
}

func TestProtectionAlwaysAllowsTheSlippedPrice(t *testing.T) {
	t.Parallel()
	for _, price := range []string{"0.05", "0.10", "1.00", "37.35", "12200.00"} {
		quote := quoteAt(price)
		for _, quantity := range []int64{1, 500, 1_000_000} {
			if SlippedPrice(Buy, quote, quantity).GreaterThan(ProtectionPrice(Buy, quote)) ||
				SlippedPrice(Sell, quote, quantity).LessThan(ProtectionPrice(Sell, quote)) {
				t.Errorf("price %s, quantity %d slips past the protection price", price, quantity)
			}
		}
	}
}

func TestMatch(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		order    Order
		quantity int64
		price    string
	}{
		"market buy within liquidity":  {Order{Side: Buy, Market: true, Limit: amount("1030"), Quantity: 10}, 10, "1000.25"},
		"market buy above liquidity":   {Order{Side: Buy, Market: true, Limit: amount("1030"), Quantity: 500, Filled: 20}, 100, "1000.25"},
		"market sell above liquidity":  {Order{Side: Sell, Market: true, Limit: amount("970"), Quantity: 500}, 60, "999.75"},
		"market buy past protection":   {Order{Side: Buy, Market: true, Limit: amount("1000"), Quantity: 10}, 0, ""},
		"limit buy at the market":      {Order{Side: Buy, Limit: amount("1000"), Quantity: 10}, 10, "1000"},
		"limit buy above the market":   {Order{Side: Buy, Limit: amount("1100"), Quantity: 10}, 10, "1000"},
		"limit buy below the market":   {Order{Side: Buy, Limit: amount("999.95"), Quantity: 10}, 0, ""},
		"limit sell below the market":  {Order{Side: Sell, Limit: amount("900"), Quantity: 10}, 10, "1000"},
		"limit sell above the market":  {Order{Side: Sell, Limit: amount("1000.05"), Quantity: 10}, 0, ""},
		"limit sell, rest of an order": {Order{Side: Sell, Limit: amount("1000"), Quantity: 10, Filled: 7}, 3, "1000"},
	}
	for name, test := range cases {
		fill, matched := Match(test.order, quoteAt("1000.00"))
		if matched != (test.quantity > 0) || fill.Quantity != test.quantity || (matched && !fill.Price.Equal(amount(test.price))) {
			t.Errorf("%s: %+v", name, fill)
		}
	}
	dry := quoteAt("1000.00")
	dry.BuyLiquidity = 0
	if _, matched := Match(Order{Side: Buy, Limit: amount("1000"), Quantity: 1}, dry); matched {
		t.Error("filled without liquidity")
	}
}
