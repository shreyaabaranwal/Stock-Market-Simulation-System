package orders

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/apperr"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/market"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/matching"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/portfolio"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/simulation"
)

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

type rejection struct {
	code   string
	reason string
}

func (s *Service) Place(ctx context.Context, userID uuid.UUID, request Request) (Order, bool, error) {
	if err := request.normalise(true); err != nil {
		return Order{}, false, err
	}
	var order Order
	created := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		wallet, err := portfolio.LockWallet(ctx, tx, userID)
		if err != nil {
			return err
		}
		existing, found, err := findByClientID(ctx, tx, userID, request.ClientOrderID)
		if err != nil {
			return err
		}
		if found {
			if !request.sameAs(existing) {
				return apperr.ClientOrderIDReused()
			}
			order = existing
			return nil
		}
		created = true
		order, err = place(ctx, tx, wallet, request)
		return err
	})
	if err != nil {
		return Order{}, false, err
	}
	return order, created, nil
}

func place(ctx context.Context, tx pgx.Tx, wallet portfolio.Wallet, request Request) (Order, error) {
	holding, err := portfolio.LockHolding(ctx, tx, wallet.UserID, request.Symbol)
	if err != nil {
		return Order{}, err
	}
	quote, err := lockQuote(ctx, tx, request.Symbol)
	if err != nil {
		return Order{}, err
	}
	status, err := market.ReadStatus(ctx, tx)
	if err != nil {
		return Order{}, err
	}
	order, refused := prepare(request, wallet, holding, quote, status)
	if refused != nil {
		order.stop(Rejected, refused.code, refused.reason)
		return order, insertOrder(ctx, tx, &order)
	}

	order.ReservedCash = order.reservationNeeded()
	if err := insertOrder(ctx, tx, &order); err != nil {
		return Order{}, err
	}
	if order.Side == matching.Buy {
		wallet.Reserved = wallet.Reserved.Add(order.ReservedCash)
		err = portfolio.SaveWallet(ctx, tx, wallet)
	} else {
		holding.Reserved += order.Quantity
		err = portfolio.SaveHolding(ctx, tx, wallet.UserID, order.Symbol, holding)
	}
	if err != nil {
		return Order{}, err
	}
	if order.Type == Market {
		_, err = fill(ctx, tx, wallet, holding, &order, quote, status.At)
	}
	return order, err
}

func prepare(
	request Request, wallet portfolio.Wallet, holding portfolio.Holding, quote matching.Quote, status market.Status,
) (Order, *rejection) {
	order := Order{
		UserID: wallet.UserID, ClientOrderID: request.ClientOrderID, Symbol: request.Symbol, Side: request.Side,
		Type: request.Type, TimeInForce: request.TimeInForce, Quantity: request.Quantity, LimitPrice: request.limit,
		ReservedCash: decimal.Zero, Status: Open, SimulatedAt: status.At,
	}
	if order.TimeInForce == Day {
		expiry := nextClose(status)
		order.ExpiresAt = &expiry
	}
	if order.Type == Market {
		protection := matching.ProtectionPrice(order.Side, quote)
		order.ProtectionPrice = &protection
		if status.Phase != simulation.Open {
			return order, &rejection{"MARKET_CLOSED", "The market is not open. Place a limit order, or wait for the open."}
		}
		if !status.Live {
			return order, &rejection{"PRICE_STALE", "Prices are not updating right now. Try again in a moment."}
		}
	}
	if order.Side == matching.Buy {
		needed, available := order.reservationNeeded(), wallet.Available()
		if needed.GreaterThan(available) {
			return order, &rejection{"INSUFFICIENT_FUNDS", fmt.Sprintf(
				"This order needs up to ₹%s, but only ₹%s is available.", needed.StringFixed(2), available.StringFixed(2))}
		}
	} else if order.Quantity > holding.Available() {
		return order, &rejection{"INSUFFICIENT_SHARES", fmt.Sprintf(
			"This order sells %d shares, but only %d are available.", order.Quantity, holding.Available())}
	}
	return order, nil
}

type Estimate struct {
	Price           decimal.Decimal
	Gross           decimal.Decimal
	Fee             decimal.Decimal
	Reservation     decimal.Decimal
	AvailableCash   decimal.Decimal
	AvailableShares int64
	ProblemCode     string
	Problem         string
}

func (s *Service) Estimate(ctx context.Context, userID uuid.UUID, request Request) (Estimate, error) {
	if err := request.normalise(false); err != nil {
		return Estimate{}, err
	}
	quote, err := readQuote(ctx, s.pool, request.Symbol, "")
	if err != nil {
		return Estimate{}, err
	}
	status, err := market.ReadStatus(ctx, s.pool)
	if err != nil {
		return Estimate{}, err
	}
	wallet, holding, err := portfolio.ReadAvailable(ctx, s.pool, userID, request.Symbol)
	if err != nil {
		return Estimate{}, err
	}
	order, refused := prepare(request, wallet, holding, quote, status)
	price := order.boundary()
	if order.Type == Market {
		price = matching.SlippedPrice(order.Side, quote, order.Quantity)
	}
	gross := portfolio.Gross(price, order.Quantity)
	estimate := Estimate{
		Price: price, Gross: gross, Fee: portfolio.Fee(gross), Reservation: order.reservationNeeded(),
		AvailableCash: wallet.Available(), AvailableShares: holding.Available(),
	}
	if refused != nil {
		estimate.ProblemCode, estimate.Problem = refused.code, refused.reason
	}
	return estimate, nil
}
