package tests

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/database"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/migrations"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/tests/testdb"
)

const (
	checkViolation      = "23514"
	uniqueViolation     = "23505"
	foreignKeyViolation = "23503"
	restrictViolation   = "23001"

	userID  = "00000000-0000-0000-0000-000000000001"
	otherID = "00000000-0000-0000-0000-000000000002"
	orderID = "00000000-0000-0000-0000-00000000000a"
)

const validRows = `
	INSERT INTO users (id, email, display_name, password_hash) VALUES
		('` + userID + `', 'one@example.com', 'One', '$argon2id$test'),
		('` + otherID + `', 'two@example.com', 'Two', '$argon2id$test');
	INSERT INTO wallets (user_id, initial_capital, balance, reserved) VALUES ('` + userID + `', 1000, 899.90, 800.80);
	INSERT INTO stocks VALUES ('TCS', 'TCS', 'IT', 'Simulated', 0.05, 1, 0.2, 1000, 1000, 10, 10, 1, 0);
	INSERT INTO orders (id, user_id, client_order_id, symbol, side, type, time_in_force, quantity,
		filled_quantity, limit_price, reserved_cash, status, simulated_at)
	VALUES ('` + orderID + `', '` + userID + `', 'c1', 'TCS', 'BUY', 'LIMIT', 'GTC', 9, 1, 100, 800.80, 'PARTIALLY_FILLED', now());
	INSERT INTO trades (order_id, execution_sequence, user_id, symbol, side, quantity, price, gross, fee, realised_pnl, simulated_at)
	VALUES ('` + orderID + `', 1, '` + userID + `', 'TCS', 'BUY', 1, 100, 100, 0.10, 0, now());
	INSERT INTO holdings VALUES ('` + userID + `', 'TCS', 1, 0, 100.10);
	INSERT INTO wallet_transactions (user_id, kind, amount, balance_after, trade_id) VALUES
		('` + userID + `', 'INITIAL_CREDIT', 1000, 1000, NULL),
		('` + userID + `', 'BUY', -100, 900, 1),
		('` + userID + `', 'FEE', -0.10, 899.90, 1);
	INSERT INTO watchlists (user_id, name) VALUES ('` + userID + `', 'Main');
`

const insertOrder = `INSERT INTO orders (user_id, client_order_id, symbol, side, type, time_in_force, quantity,
	filled_quantity, limit_price, reserved_cash, status, reason, simulated_at, expires_at) VALUES ('` + userID + `', `

const insertTrade = `INSERT INTO trades (order_id, execution_sequence, user_id, symbol, side, quantity, price, gross, fee,
	realised_pnl, simulated_at) VALUES ('` + orderID + `', `

const secondTrade = "UPDATE orders SET filled_quantity = 2; " + insertTrade + "2, '" + userID + "','TCS','BUY',1,100,100,0.10,0,now()); "

func migrated(t *testing.T) testdb.Database {
	t.Helper()
	db := testdb.New(t)
	if err := database.Migrate(t.Context(), db.Pool, migrations.Files, silent); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestSchemaRefusesBadRows(t *testing.T) {
	t.Parallel()
	db := migrated(t)
	if _, err := db.Pool.Exec(t.Context(), validRows); err != nil {
		t.Fatalf("valid rows were refused: %v", err)
	}
	ledger := "INSERT INTO wallet_transactions (user_id, kind, amount, balance_after, trade_id) VALUES ('" + userID + "', "
	cases := []struct{ name, statement, code, constraint string }{
		{"negative balance", "UPDATE wallets SET balance = -1", checkViolation, "wallets_balance_check"},
		{"negative reservation", "UPDATE wallets SET reserved = -0.01", checkViolation, "wallets_reserved_range"},
		{"reservation above balance", "UPDATE wallets SET reserved = 899.91", checkViolation, "wallets_reserved_range"},
		{"balance changed without a ledger entry", "UPDATE wallets SET balance = balance + 1", checkViolation, "wallets_match_ledger"},
		{"wallet without a ledger", "INSERT INTO wallets VALUES ('" + otherID + "', 10, 10)", checkViolation, "wallets_match_ledger"},
		{"ledger entry without a wallet change", secondTrade + ledger + "'BUY', -100, 799.90, (SELECT max(id) FROM trades)), ('" + userID + "', 'FEE', -0.10, 799.80, (SELECT max(id) FROM trades))", checkViolation, "wallets_match_ledger"},
		{"ledger entry with a wrong balance", ledger + "'FEE', -0.10, 999, 1)", checkViolation, "wallet_transactions_continuity"},
		{"ledger entry with the wrong sign", ledger + "'FEE', 0.10, 900, 1)", checkViolation, "wallet_transactions_match_source"},
		{"ledger entry on the wrong side", ledger + "'SELL', 100, 999.90, 1)", checkViolation, "wallet_transactions_match_source"},
		{"ledger entry with the wrong amount", ledger + "'BUY', -1, 898.90, 1)", checkViolation, "wallet_transactions_match_source"},
		{"ledger trade entry without a trade", ledger + "'SELL', 5, 904.90, NULL)", checkViolation, "wallet_transactions_match_source"},
		{"second fee for one trade", ledger + "'FEE', -0.10, 899.80, 1)", uniqueViolation, "wallet_transactions_once_per_trade"},
		{"second initial credit", ledger + "'INITIAL_CREDIT', 1000, 1899.90, NULL)", uniqueViolation, "wallet_transactions_one_credit"},
		{"initial credit unlike the initial capital", "INSERT INTO wallets VALUES ('" + otherID + "', 10, 5); INSERT INTO wallet_transactions (user_id, kind, amount, balance_after) VALUES ('" + otherID + "', 'INITIAL_CREDIT', 5, 5)", checkViolation, "wallet_transactions_match_source"},
		{"ledger entry for another user", "INSERT INTO wallets VALUES ('" + otherID + "', 10, 10); INSERT INTO wallet_transactions (user_id, kind, amount, balance_after, trade_id) VALUES ('" + otherID + "', 'INITIAL_CREDIT', 10, 10, NULL), ('" + otherID + "', 'FEE', -0.10, 9.90, 1)", checkViolation, "wallet_transactions_match_source"},
		{"changed initial capital", "UPDATE wallets SET initial_capital = 7", restrictViolation, ""},
		{"trade missing from the ledger", secondTrade, checkViolation, "trades_booked_in_ledger"},
		{"filled quantity without a trade", "UPDATE orders SET filled_quantity = 2", checkViolation, "orders_match_trades"},
		{"active buy reserving nothing", "UPDATE orders SET reserved_cash = 0", checkViolation, "orders_active_is_funded"},
		{"active market order without protection", insertOrder + "'c2','TCS','BUY','MARKET','DAY',1,0,NULL,5,'OPEN',NULL,now(),now())", checkViolation, "orders_active_is_funded"},
		{"ledger update", "UPDATE wallet_transactions SET amount = 1", restrictViolation, ""},
		{"ledger delete", "DELETE FROM wallet_transactions", restrictViolation, ""},
		{"ledger truncate", "TRUNCATE wallet_transactions", restrictViolation, ""},
		{"trade update", "UPDATE trades SET fee = 0", restrictViolation, ""},
		{"trade delete", "DELETE FROM trades", restrictViolation, ""},
		{"negative holding", "UPDATE holdings SET quantity = -1, cost_basis = 0", checkViolation, "holdings_quantity_check"},
		{"reserved shares above holding", "UPDATE holdings SET reserved_quantity = 2", checkViolation, "holdings_reserved_range"},
		{"negative reserved shares", "UPDATE holdings SET reserved_quantity = -1", checkViolation, "holdings_reserved_range"},
		{"cost without shares", "UPDATE holdings SET quantity = 0", checkViolation, "holdings_empty_costs_nothing"},
		{"overfilled order", "UPDATE orders SET filled_quantity = 11", checkViolation, ""},
		{"filled status with shares left", "UPDATE orders SET status = 'FILLED', reserved_cash = 0", checkViolation, "orders_status_matches_fill"},
		{"cancelled without a reason", "UPDATE orders SET status = 'CANCELLED', reserved_cash = 0", checkViolation, "orders_reason_when_stopped"},
		{"unknown status", "UPDATE orders SET status = 'LOST'", checkViolation, ""},
		{"repeated client order id", insertOrder + "'c1','TCS','BUY','LIMIT','GTC',1,0,1,5,'OPEN',NULL,now(),NULL)", uniqueViolation, "orders_client_id_unique"},
		{"limit order without a price", insertOrder + "'c2','TCS','BUY','LIMIT','GTC',1,0,NULL,5,'OPEN',NULL,now(),NULL)", checkViolation, "orders_price_matches_type"},
		{"market order with a limit price", insertOrder + "'c2','TCS','BUY','MARKET','DAY',1,0,5,0,'CANCELLED','why',now(),now())", checkViolation, "orders_price_matches_type"},
		{"zero quantity", insertOrder + "'c2','TCS','BUY','LIMIT','GTC',0,0,5,5,'OPEN',NULL,now(),NULL)", checkViolation, ""},
		{"sell order reserving cash", insertOrder + "'c2','TCS','SELL','LIMIT','GTC',1,0,5,5,'OPEN',NULL,now(),NULL)", checkViolation, "orders_reservation_only_when_buying"},
		{"finished order reserving cash", insertOrder + "'c2','TCS','BUY','LIMIT','GTC',1,0,5,5,'CANCELLED','why',now(),NULL)", checkViolation, "orders_reservation_only_when_buying"},
		{"rejection without a code", insertOrder + "'c2','TCS','BUY','LIMIT','GTC',1,0,5,0,'REJECTED','why',now(),NULL)", checkViolation, "orders_rejection_has_code"},
		{"day order without an expiry", insertOrder + "'c2','TCS','BUY','LIMIT','DAY',1,0,5,5,'OPEN',NULL,now(),NULL)", checkViolation, "orders_day_orders_expire"},
		{"unknown stock", insertOrder + "'c2','NONE','BUY','LIMIT','GTC',1,0,5,5,'OPEN',NULL,now(),NULL)", foreignKeyViolation, ""},
		{"repeated execution", insertTrade + "1, '" + userID + "','TCS','BUY',1,100,100,0,0,now())", uniqueViolation, "trades_execution_unique"},
		{"trade for another user", insertTrade + "2, '" + otherID + "','TCS','BUY',1,100,100,0,0,now())", foreignKeyViolation, "trades_match_order"},
		{"trade on the other side", insertTrade + "2, '" + userID + "','TCS','SELL',1,100,100,0,0,now())", foreignKeyViolation, "trades_match_order"},
		{"wrong gross amount", insertTrade + "2, '" + userID + "','TCS','BUY',1,100,99,0,0,now())", checkViolation, "trades_gross_exact"},
		{"negative fee", insertTrade + "2, '" + userID + "','TCS','BUY',1,100,100,-1,0,now())", checkViolation, "trades_fee_check"},
		{"profit on a buy", insertTrade + "2, '" + userID + "','TCS','BUY',1,100,100,0,5,now())", checkViolation, "trades_buys_realise_nothing"},
		{"impossible candle", "INSERT INTO candles VALUES ('TCS','1d',now(),10,9,8,9,1)", checkViolation, "candles_range"},
		{"derived candle stored", "INSERT INTO candles VALUES ('TCS','5m',now(),10,10,10,10,1)", checkViolation, "candles_timeframe_check"},
		{"repeated email", "INSERT INTO users (email, display_name, password_hash) VALUES ('one@example.com','x','$argon2id$x')", uniqueViolation, "users_email_unique"},
		{"unnormalised email", "INSERT INTO users (email, display_name, password_hash) VALUES ('Big@example.com','x','$argon2id$x')", checkViolation, "users_email_check"},
		{"plain password", "INSERT INTO users (email, display_name, password_hash) VALUES ('p@example.com','x','hunter2')", checkViolation, "users_password_hash_check"},
		{"repeated watchlist name", "INSERT INTO watchlists (user_id, name) VALUES ('" + userID + "', 'MAIN')", uniqueViolation, "watchlists_name_unique"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := db.Pool.Exec(t.Context(), test.statement)
			var refused *pgconn.PgError
			if !errors.As(err, &refused) {
				t.Fatalf("error = %v", err)
			}
			if refused.Code != test.code || (test.constraint != "" && refused.ConstraintName != test.constraint) {
				t.Fatalf("refused by %s %q: %s", refused.Code, refused.ConstraintName, refused.Message)
			}
		})
	}
}

func TestMigrationsCanBeReversedAndReapplied(t *testing.T) {
	t.Parallel()
	db := migrated(t)
	connection := stdlib.OpenDBFromPool(db.Pool)
	defer func() { _ = connection.Close() }()
	provider, err := goose.NewProvider(goose.DialectPostgres, connection, migrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	if left := count(t, db, "SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'goose_db_version'"); left != 0 {
		t.Fatalf("%d tables remain", left)
	}
	if left := count(t, db, "SELECT count(*) FROM pg_proc WHERE pronamespace = 'public'::regnamespace"); left != 0 {
		t.Fatalf("%d functions remain", left)
	}
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
}
