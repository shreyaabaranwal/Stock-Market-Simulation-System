package market

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/database"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/simulation"
)

func loadStocks(ctx context.Context, db database.Querier) ([]simulation.Stock, error) {
	rows, err := db.Query(ctx, `
		SELECT symbol, name, sector, tick_size, beta::float8, annual_volatility::float8, average_daily_volume
		FROM stocks ORDER BY symbol COLLATE "C"`)
	if err != nil {
		return nil, fmt.Errorf("load stocks: %w", err)
	}
	stocks, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (simulation.Stock, error) {
		var s simulation.Stock
		err := row.Scan(&s.Symbol, &s.Name, &s.Sector, &s.TickSize, &s.Beta, &s.AnnualVolatility, &s.AverageDailyVolume)
		return s, err
	})
	if err != nil {
		return nil, fmt.Errorf("read stocks: %w", err)
	}
	return stocks, nil
}

func storeEvents(ctx context.Context, db database.Querier, events []simulation.Event) error {
	for _, event := range events {
		_, err := db.Exec(ctx, `
			INSERT INTO market_events (symbol, headline, impact, duration_minutes, started_at)
			VALUES (NULLIF($1, ''), $2, $3, $4, $5)`,
			event.Symbol, event.Headline, event.Impact, event.Minutes, event.Start)
		if err != nil {
			return fmt.Errorf("store market event: %w", err)
		}
	}
	return nil
}
