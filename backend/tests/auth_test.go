package tests

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/config"
)

const (
	registerPath = "/api/v1/auth/register"
	loginPath    = "/api/v1/auth/login"
	refreshPath  = "/api/v1/auth/refresh"
	logoutPath   = "/api/v1/auth/logout"
	mePath       = "/api/v1/users/me"
)

func TestRegistrationCreatesAUserWithAFundedWallet(t *testing.T) {
	t.Parallel()
	app := start(t)
	c := app.client(t)
	got := c.expect(http.MethodPost, registerPath, map[string]string{
		"email": "  Asha@Example.com ", "password": password, "display_name": " Asha ",
	}, http.StatusCreated, `"email":"asha@example.com"`)
	created := c.adopt(got)

	cookie := got.cookie
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/api/v1/auth" || cookie.Secure {
		t.Errorf("cookie = %+v", cookie)
	}
	if strings.Contains(got.body, cookie.Value) || strings.Contains(got.body, "password") {
		t.Errorf("response reveals a secret: %s", got.body)
	}
	c.expect(http.MethodGet, mePath, nil, http.StatusOK, `"display_name":"Asha"`)

	var capital, balance, ledger, hash string
	if err := app.Pool.QueryRow(t.Context(), `
		SELECT initial_capital::text, balance::text, password_hash,
			(SELECT sum(amount)::text FROM wallet_transactions WHERE user_id = u.id)
		FROM users u JOIN wallets w ON w.user_id = u.id WHERE u.id = $1`, created.User.ID).
		Scan(&capital, &balance, &hash, &ledger); err != nil {
		t.Fatal(err)
	}
	if capital != "1000000.00" || balance != capital || ledger != capital {
		t.Errorf("capital %s, balance %s, ledger %s", capital, balance, ledger)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Error("password is not hashed with Argon2id")
	}
	if stored := count(t, app.Database, "SELECT count(*) FROM refresh_tokens WHERE encode(token_hash, 'escape') = '"+cookie.Value+"'"); stored != 0 {
		t.Error("refresh token is stored unhashed")
	}
}

func TestRegistrationProblems(t *testing.T) {
	t.Parallel()
	app := start(t)
	c, existing := app.register(t)
	valid := func(name, value string) map[string]string {
		input := map[string]string{"email": "new@example.com", "password": password, "display_name": "New"}
		input[name] = value
		return input
	}
	c.expect(http.MethodPost, registerPath, valid("email", strings.ToUpper(existing.User.Email)), 409, "EMAIL_TAKEN")
	c.expect(http.MethodPost, registerPath, valid("email", "Name <a@example.com>"), 422, `"email":`)
	c.expect(http.MethodPost, registerPath, valid("password", "short"), 422, `"password":`)
	c.expect(http.MethodPost, registerPath, valid("password", "🙂🙂🙂"), 422, `"password":`)
	c.expect(http.MethodPost, registerPath, valid("password", strings.Repeat("x", 129)), 422, `"password":`)
	c.expect(http.MethodPost, registerPath, valid("display_name", "  "), 422, `"display_name":`)
	c.expect(http.MethodPost, registerPath, valid("balance", "999"), 400, `"balance":"This field is not recognised."`)
	c.expect(http.MethodPost, registerPath, `{"email": 5}`, 400, `"email":"This value has the wrong type."`)
	c.expect(http.MethodPost, registerPath, `{} {}`, 400, "INVALID_JSON")
	c.expect(http.MethodPost, registerPath, `{"email":"`+strings.Repeat("a", 70_000)+`"}`, 413, "BODY_TOO_LARGE")
	if users := count(t, app.Database, "SELECT count(*) FROM users"); users != 1 {
		t.Fatalf("%d users exist", users)
	}
}

func TestLoginGivesTheSameAnswerForUnknownEmailAndWrongPassword(t *testing.T) {
	t.Parallel()
	app := start(t, func(s *config.API) { s.AuthLimitPerMinute = 1000 })
	c, existing := app.register(t)
	attempt := func(email, secret string) (string, time.Duration) {
		started := time.Now()
		got := c.expect(http.MethodPost, loginPath, map[string]string{"email": email, "password": secret}, 401, "INVALID_CREDENTIALS")
		return got.body, time.Since(started)
	}
	for _, invalid := range []string{"a\x00@example.com", "", "nonsense"} {
		attempt(invalid, password)
	}
	const rounds = 15
	var unknown, wrong []time.Duration
	for range rounds {
		unknownBody, unknownTime := attempt("nobody@example.com", password)
		wrongBody, wrongTime := attempt(existing.User.Email, "not the password")
		if unknownBody != wrongBody {
			t.Fatalf("answers differ: %s and %s", unknownBody, wrongBody)
		}
		unknown, wrong = append(unknown, unknownTime), append(wrong, wrongTime)
	}
	slices.Sort(unknown)
	slices.Sort(wrong)
	if ratio := float64(unknown[rounds/2]) / float64(wrong[rounds/2]); ratio < 0.5 || ratio > 2 {
		t.Fatalf("median times differ: unknown %s, wrong %s", unknown[rounds/2], wrong[rounds/2])
	}
	c.expect(http.MethodPost, loginPath, map[string]string{"email": existing.User.Email, "password": password}, 200, "access_token")
}

func TestRefreshTokensRotateAndReuseRevokesTheFamily(t *testing.T) {
	t.Parallel()
	app := start(t)
	c, registered := app.register(t)
	other := app.client(t)
	other.adopt(other.expect(http.MethodPost, loginPath,
		map[string]string{"email": registered.User.Email, "password": password}, 200, ""))

	first := c.cookie
	c.adopt(c.expect(http.MethodPost, refreshPath, nil, 200, "access_token"))
	second := c.cookie
	c.adopt(c.expect(http.MethodPost, refreshPath, nil, 200, "access_token"))
	third := c.cookie
	if first == second || second == third {
		t.Fatal("refresh token did not rotate")
	}

	c.cookie = first
	if got := c.expect(http.MethodPost, refreshPath, nil, 401, "SESSION_EXPIRED"); got.cookie != nil {
		t.Fatal("a refused refresh set a cookie")
	}
	c.cookie = third
	c.expect(http.MethodPost, refreshPath, nil, 401, "SESSION_EXPIRED")
	other.expect(http.MethodPost, refreshPath, nil, 200, "access_token")
}

func TestConcurrentRefreshIssuesOneSessionAndRevokesIt(t *testing.T) {
	t.Parallel()
	app := start(t)
	c, _ := app.register(t)
	var mutex sync.Mutex
	statuses := map[int]int{}
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			got := c.send(http.MethodPost, refreshPath, nil)
			mutex.Lock()
			statuses[got.status]++
			mutex.Unlock()
		})
	}
	group.Wait()
	if statuses[200] != 1 || statuses[401] != 7 {
		t.Fatalf("statuses = %v", statuses)
	}
	if live := count(t, app.Database, "SELECT count(*) FROM refresh_tokens WHERE revoked_at IS NULL"); live != 0 {
		t.Fatalf("%d tokens survived reuse", live)
	}
}

func TestSessionsExpireAndLogOut(t *testing.T) {
	t.Parallel()
	app := start(t)
	c, _ := app.register(t)
	app.advance(16 * time.Minute)
	c.expect(http.MethodGet, mePath, nil, 401, "UNAUTHENTICATED")
	c.adopt(c.expect(http.MethodPost, refreshPath, nil, 200, ""))
	c.expect(http.MethodGet, mePath, nil, 200, "")

	cookie := c.cookie
	if got := c.expect(http.MethodPost, logoutPath, nil, 204, ""); got.cookie == nil || got.cookie.MaxAge >= 0 {
		t.Fatal("log out did not clear the cookie")
	}
	c.cookie = cookie
	c.expect(http.MethodPost, refreshPath, nil, 401, "SESSION_EXPIRED")

	late, _ := app.register(t)
	app.advance(13 * 24 * time.Hour)
	late.adopt(late.expect(http.MethodPost, refreshPath, nil, 200, ""))
	app.advance(2 * 24 * time.Hour)
	late.expect(http.MethodPost, refreshPath, nil, 401, "SESSION_EXPIRED")
	late.cookie = ""
	late.expect(http.MethodPost, refreshPath, nil, 401, "SESSION_EXPIRED")
	late.expect(http.MethodPost, logoutPath, nil, 204, "")
}

func TestProfile(t *testing.T) {
	t.Parallel()
	app := start(t)
	c, _ := app.register(t)
	c.expect(http.MethodPatch, mePath, map[string]string{"display_name": " Renamed "}, 200, `"display_name":"Renamed"`)
	c.expect(http.MethodPatch, mePath, map[string]string{"display_name": ""}, 422, "display_name")
	c.expect(http.MethodPatch, mePath, map[string]string{"email": "x@example.com"}, 400, "not recognised")
	for _, token := range []string{"", "nonsense"} {
		c.token = token
		c.expect(http.MethodGet, mePath, nil, 401, "UNAUTHENTICATED")
	}
}

func TestAuthRateLimitSurvivesALostRedis(t *testing.T) {
	t.Parallel()
	const limit = 4
	for name, port := range map[string]int{"redis up": 0, "redis down": 1} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			app := start(t, func(s *config.API) {
				s.AuthLimitPerMinute = limit
				if port != 0 {
					s.Redis.Port = port
				}
			})
			c := app.client(t)
			for range limit {
				c.expect(http.MethodPost, refreshPath, nil, 401, "")
			}
			got := c.expect(http.MethodPost, refreshPath, nil, 429, "RATE_LIMITED")
			if got.header.Get("Retry-After") == "" {
				t.Error("no Retry-After header")
			}
			app.address = randomAddress()
			c.expect(http.MethodPost, refreshPath, nil, 401, "")
		})
	}
}

func TestUserRateLimitIsPerUser(t *testing.T) {
	t.Parallel()
	app := start(t, func(s *config.API) { s.UserLimitPerMinute = 2 })
	first, _ := app.register(t)
	second, _ := app.register(t)
	first.expect(http.MethodGet, mePath, nil, 200, "")
	first.expect(http.MethodGet, mePath, nil, 200, "")
	first.expect(http.MethodGet, mePath, nil, 429, "RATE_LIMITED")
	second.expect(http.MethodGet, mePath, nil, 200, "")
}

func TestSecureCookiesInProduction(t *testing.T) {
	t.Parallel()
	app := start(t, func(s *config.API) { s.Runtime.Environment = config.Production })
	c := app.client(t)
	got := c.expect(http.MethodPost, registerPath,
		map[string]string{"email": "p@example.com", "password": password, "display_name": "P"}, 201, "")
	if !got.cookie.Secure {
		t.Fatal("cookie is not Secure")
	}
}

func TestStandardResponsesAndCORS(t *testing.T) {
	t.Parallel()
	app := start(t, func(s *config.API) { s.AllowedOrigins = []string{"https://good.example"} })
	c := app.client(t)
	c.expect(http.MethodGet, "/healthz", nil, 200, `{"data":{"status":"alive"}}`)
	c.expect(http.MethodGet, "/readyz", nil, 200, `"status":"ready"`)
	c.expect(http.MethodGet, "/missing", nil, 404, `"code":"NOT_FOUND"`)
	c.expect(http.MethodPost, "/healthz", nil, 405, `"code":"METHOD_NOT_ALLOWED"`)

	c.header.Set("Access-Control-Request-Method", "PATCH")
	for origin, expected := range map[string]string{"https://good.example": "https://good.example", "https://evil.example": ""} {
		c.header.Set("Origin", origin)
		got := c.expect(http.MethodOptions, mePath, nil, 204, "")
		if got.header.Get("Access-Control-Allow-Origin") != expected || got.header.Get("Vary") != "Origin" {
			t.Errorf("%s: headers = %v", origin, got.header)
		}
	}
}

func TestOtherSitesCannotStartOrEndASession(t *testing.T) {
	t.Parallel()
	app := start(t, func(s *config.API) { s.AllowedOrigins = []string{"https://good.example"} })
	c, registered := app.register(t)
	credentials := map[string]string{"email": registered.User.Email, "password": password}

	c.header.Set("Origin", "https://evil.example")
	for _, path := range []string{loginPath, refreshPath, logoutPath} {
		if got := c.expect(http.MethodPost, path, credentials, 403, "ORIGIN_NOT_ALLOWED"); got.cookie != nil {
			t.Errorf("%s changed the cookie", path)
		}
	}
	c.header.Set("Origin", "https://good.example")
	c.expect(http.MethodPost, loginPath, credentials, 200, "access_token")
	c.header.Set("Content-Type", "text/plain")
	c.expect(http.MethodPost, loginPath, credentials, 415, "UNSUPPORTED_MEDIA_TYPE")
}

func TestReadinessReportsALostRedis(t *testing.T) {
	t.Parallel()
	app := start(t, func(s *config.API) { s.Redis.Port = 1 })
	app.client(t).expect(http.MethodGet, "/readyz", nil, 200, `"status":"degraded"`)
}
