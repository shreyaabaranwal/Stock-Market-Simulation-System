package orders

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/market"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/matching"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/portfolio"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/simulation"
)

func fill(
	ctx context.Context, tx pgx.Tx, wallet portfolio.Wallet, holding portfolio.Holding,
	order *Order, quote matching.Quote, at time.Time,
) (int64, error) {
	matched, ok := matching.Match(order.forMatching(), quote)
	if !ok {
		return 0, nil
	}
	var execution portfolio.Execution
	var proceeds decimal.Decimal
	if order.Side == matching.Buy {
		execution = holding.Buy(matched.Price, matched.Quantity)
		proceeds = execution.Gross.Neg()
	} else {
		execution = holding.Sell(matched.Price, matched.Quantity)
		proceeds = execution.Gross
		holding.Reserved -= matched.Quantity
	}
	holding.Position = execution.Position

	order.FilledQuantity += matched.Quantity
	order.Status = PartiallyFilled
	if order.Remaining() == 0 {
		order.Status = Filled
	}
	released := order.ReservedCash
	order.ReservedCash = order.reservationNeeded()
	wallet.Reserved = wallet.Reserved.Sub(released).Add(order.ReservedCash)

	if err := saveOrder(ctx, tx, order); err != nil {
		return 0, err
	}
	tradeID, err := insertTrade(ctx, tx, order, matched, execution, at)
	if err != nil {
		return 0, err
	}
	if err := portfolio.SaveHolding(ctx, tx, order.UserID, order.Symbol, holding); err != nil {
		return 0, err
	}
	if err := portfolio.BookTrade(ctx, tx, &wallet, string(order.Side), tradeID, proceeds, execution.Fee, at); err != nil {
		return 0, err
	}
	if err := portfolio.SaveWallet(ctx, tx, wallet); err != nil {
		return 0, err
	}
	return matched.Quantity, takeLiquidity(ctx, tx, order, matched.Quantity)
}

func release(ctx context.Context, tx pgx.Tx, wallet portfolio.Wallet, order *Order, status Status, code, reason string) error {
	remaining := order.Remaining()
	if order.Side == matching.Sell {
		holding, err := portfolio.LockHolding(ctx, tx, order.UserID, order.Symbol)
		if err != nil {
			return err
		}
		holding.Reserved -= remaining
		if err := portfolio.SaveHolding(ctx, tx, order.UserID, order.Symbol, holding); err != nil {
			return err
		}
	} else {
		wallet.Reserved = wallet.Reserved.Sub(order.ReservedCash)
		if err := portfolio.SaveWallet(ctx, tx, wallet); err != nil {
			return err
		}
	}
	order.stop(status, code, reason)
	order.ReservedCash = order.reservationNeeded()
	return saveOrder(ctx, tx, order)
}

func nextClose(status market.Status) time.Time {
	if status.Phase == simulation.Closed {
		return simulation.SessionClose(simulation.NextSession(status.At))
	}
	return simulation.SessionClose(status.At)
}
