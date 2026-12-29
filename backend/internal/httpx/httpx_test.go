package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func perform(t *testing.T, handler gin.HandlerFunc) (int, string) {
	t.Helper()
	router := gin.New()
	router.GET("/", handler)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
	return recorder.Code, recorder.Body.String()
}

func up(context.Context) error { return nil }

func down(context.Context) error { return errors.New("connection refused by 10.0.0.1") }

func TestReady(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		postgres, redis func(context.Context) error
		status          int
		body            string
	}{
		"all up":        {up, up, 200, `{"data":{"status":"ready","checks":{"postgres":"up","redis":"up"}}}`},
		"optional down": {up, down, 200, `{"data":{"status":"degraded","checks":{"postgres":"up","redis":"down"}}}`},
		"required down": {down, up, 503, `{"error":{"code":"NOT_READY","message":"A required dependency is unavailable.","fields":{"postgres":"down","redis":"up"}}}`},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			status, body := perform(t, Ready(slog.New(slog.DiscardHandler), time.Second,
				Dependency{Name: "postgres", Required: true, Ping: test.postgres},
				Dependency{Name: "redis", Ping: test.redis}))
			if status != test.status || body != test.body {
				t.Fatalf("got %d %s", status, body)
			}
		})
	}
}

func TestReadyStopsWaitingForAHungDependency(t *testing.T) {
	t.Parallel()
	hung := func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	started := time.Now()
	status, _ := perform(t, Ready(slog.New(slog.DiscardHandler), 50*time.Millisecond,
		Dependency{Name: "postgres", Required: true, Ping: hung}))
	if status != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", status)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("took %s", elapsed)
	}
}

func TestWriteErrorHidesUnknownErrors(t *testing.T) {
	t.Parallel()
	status, body := perform(t, func(c *gin.Context) {
		WriteError(c, errors.New("relation wallets is broken"))
	})
	if status != http.StatusInternalServerError || strings.Contains(body, "wallets") {
		t.Fatalf("got %d %s", status, body)
	}
	var decoded errorBody
	if err := json.Unmarshal([]byte(body), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Error.Code != "INTERNAL_ERROR" {
		t.Fatalf("code = %q", decoded.Error.Code)
	}
}

func TestServeFinishesActiveRequestsBeforeStopping(t *testing.T) {
	t.Parallel()
	entered := make(chan struct{})
	release := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		_, _ = io.WriteString(w, "finished")
	})
	var listenConfig net.ListenConfig
	listener, err := listenConfig.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	served := make(chan error, 1)
	go func() {
		served <- Serve(ctx, NewServer(handler, slog.New(slog.DiscardHandler)), listener, 5*time.Second)
	}()

	type result struct {
		body string
		err  error
	}
	received := make(chan result, 1)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+listener.Addr().String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			received <- result{err: err}
			return
		}
		defer func() { _ = response.Body.Close() }()
		body, err := io.ReadAll(response.Body)
		received <- result{body: string(body), err: err}
	}()

	<-entered
	stop()
	select {
	case err := <-served:
		t.Fatalf("server stopped during an active request: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)

	if got := <-received; got.err != nil || got.body != "finished" {
		t.Fatalf("got %q, %v", got.body, got.err)
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}
