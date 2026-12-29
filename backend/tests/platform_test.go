package tests

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/config"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/database"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/httpx"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/migrations"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/tests/testdb"
)

var silent = slog.New(slog.DiscardHandler)

func count(t *testing.T, db testdb.Database, query string) int {
	t.Helper()
	var total int
	if err := db.Pool.QueryRow(t.Context(), query).Scan(&total); err != nil {
		t.Fatal(err)
	}
	return total
}

func TestMigrationsCanRunRepeatedly(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	const versions = "SELECT count(*) FROM goose_db_version"
	if err := database.Migrate(t.Context(), db.Pool, migrations.Files, silent); err != nil {
		t.Fatal(err)
	}
	first := count(t, db, versions)
	if err := database.Migrate(t.Context(), db.Pool, migrations.Files, silent); err != nil {
		t.Fatal(err)
	}
	if second := count(t, db, versions); first < 2 || second != first {
		t.Fatalf("version rows went from %d to %d", first, second)
	}
}

func TestMigrationsCanRunConcurrently(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	files := fstest.MapFS{"00001_slow.sql": {Data: []byte(
		"-- +goose Up\nCREATE TABLE once (id integer);\nSELECT pg_sleep(0.3);\nINSERT INTO once VALUES (1);\n",
	)}}
	const runners = 3
	results := make(chan error, runners)
	for range runners {
		go func() { results <- database.Migrate(t.Context(), db.Pool, files, silent) }()
	}
	for range runners {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	if rows := count(t, db, "SELECT count(*) FROM once"); rows != 1 {
		t.Fatalf("migration ran %d times", rows)
	}
}

func TestFailedMigrationLeavesNothingBehind(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	files := fstest.MapFS{"00001_broken.sql": {Data: []byte(
		"-- +goose Up\nCREATE TABLE half_done (id integer);\nSELECT missing_function();\n",
	)}}
	if err := database.Migrate(t.Context(), db.Pool, files, silent); err == nil {
		t.Fatal("expected an error")
	}
	if tables := count(t, db, "SELECT count(*) FROM pg_tables WHERE tablename = 'half_done'"); tables != 0 {
		t.Fatal("the failed migration was not rolled back")
	}
}

func TestAppendOnlyGuardRejectsUpdatesAndDeletes(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	if err := database.Migrate(t.Context(), db.Pool, migrations.Files, silent); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(t.Context(), `
		CREATE TABLE entries (amount integer);
		CREATE TRIGGER guard BEFORE UPDATE OR DELETE ON entries
			FOR EACH ROW EXECUTE FUNCTION reject_change();
		INSERT INTO entries VALUES (5);
	`); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{"UPDATE entries SET amount = 6", "DELETE FROM entries"} {
		_, err := db.Pool.Exec(t.Context(), statement)
		var rejected *pgconn.PgError
		if !errors.As(err, &rejected) || rejected.Code != "23001" {
			t.Errorf("%s: error = %v", statement, err)
		}
	}
	if total := count(t, db, "SELECT sum(amount) FROM entries"); total != 5 {
		t.Fatalf("total = %d", total)
	}
}

func TestReadinessFollowsPostgres(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	settings, err := config.LoadAPI(os.LookupEnv)
	if err != nil {
		t.Fatal(err)
	}
	redisClient := database.OpenRedis(settings.Redis)
	t.Cleanup(func() { _ = redisClient.Close() })

	router := gin.New()
	router.GET("/readyz", httpx.Ready(silent, 5*time.Second,
		httpx.Dependency{Name: "postgres", Required: true, Ping: db.Pool.Ping},
		httpx.Dependency{Name: "redis", Ping: database.PingRedis(redisClient)}))
	expect := func(status int, contains string) {
		t.Helper()
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", nil))
		if recorder.Code != status || !strings.Contains(recorder.Body.String(), contains) {
			t.Fatalf("got %d %s", recorder.Code, recorder.Body.String())
		}
	}
	allowConnections := func(allowed string) {
		t.Helper()
		statement := "ALTER DATABASE " + pgx.Identifier{db.Name}.Sanitize() + " WITH ALLOW_CONNECTIONS " + allowed
		if _, err := db.Admin.Exec(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}

	expect(http.StatusOK, `"status":"ready"`)

	allowConnections("false")
	if _, err := db.Admin.Exec(t.Context(),
		"SELECT pg_terminate_backend(pid, 5000) FROM pg_stat_activity WHERE datname = $1", db.Name); err != nil {
		t.Fatal(err)
	}
	expect(http.StatusServiceUnavailable, `"postgres":"down"`)

	allowConnections("true")
	expect(http.StatusOK, `"status":"ready"`)
}
