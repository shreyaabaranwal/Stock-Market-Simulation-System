package tests

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/config"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/database"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/server"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/tests/testdb"
)

const password = "a long enough password"

type application struct {
	testdb.Database
	handler http.Handler
	address string
	offset  *atomic.Int64
}

func (a *application) advance(by time.Duration) {
	a.offset.Add(int64(by))
}

func start(t *testing.T, changes ...func(*config.API)) *application {
	t.Helper()
	db := migrated(t)
	settings, err := config.LoadAPI(os.LookupEnv)
	if err != nil {
		t.Fatal(err)
	}
	settings.InitialCapital = decimal.RequireFromString("1000000.00")
	settings.UserLimitPerMinute = 100_000
	for _, change := range changes {
		change(&settings)
	}
	redisClient := database.OpenRedis(settings.Redis)
	t.Cleanup(func() { _ = redisClient.Close() })
	return serve(t, db, settings, redisClient)
}

func serve(t *testing.T, db testdb.Database, settings config.API, redisClient *redis.Client) *application {
	t.Helper()
	offset := &atomic.Int64{}
	handler, err := server.New(server.Dependencies{
		Settings: settings, Logger: slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelError})), Pool: db.Pool, Redis: redisClient,
		Now: func() time.Time { return time.Now().Add(time.Duration(offset.Load())) },
	})
	if err != nil {
		t.Fatal(err)
	}
	return &application{Database: db, handler: handler, address: randomAddress(), offset: offset}
}

func randomAddress() string {
	var random [16]byte
	_, _ = rand.Read(random[:])
	random[0], random[1] = 0x20, 0x01
	return netip.AddrPortFrom(netip.AddrFrom16(random), 443).String()
}

type client struct {
	app    *application
	t      *testing.T
	token  string
	cookie string
	header http.Header
}

type reply struct {
	status int
	header http.Header
	body   string
	cookie *http.Cookie
}

func (a *application) client(t *testing.T) *client {
	return &client{app: a, t: t, header: http.Header{}}
}

func (c *client) send(method, path string, body any) reply {
	c.t.Helper()
	var content io.Reader
	switch value := body.(type) {
	case nil:
	case string:
		content = strings.NewReader(value)
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			c.t.Fatal(err)
		}
		content = bytes.NewReader(encoded)
	}
	request := httptest.NewRequestWithContext(c.t.Context(), method, path, content)
	request.RemoteAddr = c.app.address
	request.Header = c.header.Clone()
	if body != nil && request.Header.Get("Content-Type") == "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.cookie != "" {
		request.AddCookie(&http.Cookie{Name: "marketlab_refresh", Value: c.cookie})
	}
	recorder := httptest.NewRecorder()
	c.app.handler.ServeHTTP(recorder, request)
	response := recorder.Result()
	defer func() { _ = response.Body.Close() }()
	got := reply{status: response.StatusCode, header: response.Header, body: recorder.Body.String()}
	for _, cookie := range response.Cookies() {
		if cookie.Name == "marketlab_refresh" {
			got.cookie = cookie
		}
	}
	return got
}

func (c *client) expect(method, path string, body any, status int, contains string) reply {
	c.t.Helper()
	got := c.send(method, path, body)
	if got.status != status || !strings.Contains(got.body, contains) {
		c.t.Fatalf("%s %s: got %d %s, expected %d %s", method, path, got.status, got.body, status, contains)
	}
	return got
}

func data[T any](t *testing.T, got reply) T {
	t.Helper()
	var envelope struct {
		Data T `json:"data"`
	}
	if err := json.Unmarshal([]byte(got.body), &envelope); err != nil {
		t.Fatalf("decode %s: %v", got.body, err)
	}
	return envelope.Data
}

type session struct {
	AccessToken string    `json:"access_token"`
	ExpiresAt   time.Time `json:"expires_at"`
	User        struct {
		ID          string `json:"id"`
		Email       string `json:"email"`
		DisplayName string `json:"display_name"`
	} `json:"user"`
}

func (c *client) adopt(got reply) session {
	c.t.Helper()
	current := data[session](c.t, got)
	c.token = current.AccessToken
	if got.cookie == nil {
		c.t.Fatal("no refresh cookie")
	}
	c.cookie = got.cookie.Value
	return current
}

func (a *application) register(t *testing.T) (*client, session) {
	t.Helper()
	c := a.client(t)
	got := c.expect(http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": strings.ToLower(rand.Text()) + "@example.com", "password": password, "display_name": "Test Trader",
	}, http.StatusCreated, "access_token")
	return c, c.adopt(got)
}
