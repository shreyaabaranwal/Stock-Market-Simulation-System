package simulation

import (
	"slices"
	"time"

	"github.com/shopspring/decimal"
)

type Timeframe string

const (
	Minute         Timeframe = "1m"
	FiveMinutes    Timeframe = "5m"
	FifteenMinutes Timeframe = "15m"
	Hour           Timeframe = "1h"
	Day            Timeframe = "1d"
	Week           Timeframe = "1w"
	Month          Timeframe = "1M"
)

var Timeframes = []Timeframe{Minute, FiveMinutes, FifteenMinutes, Hour, Day, Week, Month}

type Candle struct {
	Start  time.Time
	Open   decimal.Decimal
	High   decimal.Decimal
	Low    decimal.Decimal
	Close  decimal.Decimal
	Volume int64
}

func (t Timeframe) Valid() bool {
	return slices.Contains(Timeframes, t)
}

func (t Timeframe) Source() Timeframe {
	switch t {
	case Day, Week, Month:
		return Day
	default:
		return Minute
	}
}

func (t Timeframe) BucketStart(at time.Time) time.Time {
	open := SessionOpen(at)
	switch t {
	case Day:
		return open
	case Week:
		return open.AddDate(0, 0, -(int(open.Weekday())+6)%7)
	case Month:
		return open.AddDate(0, 0, 1-open.Day())
	default:
		return open.Add(at.Sub(open).Truncate(t.length()))
	}
}

func (t Timeframe) length() time.Duration {
	switch t {
	case FiveMinutes:
		return 5 * time.Minute
	case FifteenMinutes:
		return 15 * time.Minute
	case Hour:
		return time.Hour
	default:
		return time.Minute
	}
}

func NewCandle(start time.Time, price decimal.Decimal, volume int64) Candle {
	return Candle{Start: start, Open: price, High: price, Low: price, Close: price, Volume: volume}
}

func Aggregate(source []Candle, timeframe Timeframe) []Candle {
	var result []Candle
	for _, candle := range source {
		start := timeframe.BucketStart(candle.Start)
		if last := len(result) - 1; last >= 0 && result[last].Start.Equal(start) {
			result[last] = result[last].merge(candle)
			continue
		}
		candle.Start = start
		result = append(result, candle)
	}
	return result
}

func (c Candle) merge(next Candle) Candle {
	c.High = decimal.Max(c.High, next.High)
	c.Low = decimal.Min(c.Low, next.Low)
	c.Close = next.Close
	c.Volume += next.Volume
	return c
}
