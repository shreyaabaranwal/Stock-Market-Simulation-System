package middleware

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/httpx"
)

func perform(t *testing.T, handler gin.HandlerFunc) (*httptest.ResponseRecorder, string) {
	t.Helper()
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	router := gin.New()
	router.Use(RequestID(), LogRequests(logger), Recover(logger))
	router.GET("/items/:id", handler)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/items/7?token=private-value", nil)
	request.Header.Set("Authorization", "Bearer private-value")
	request.Header.Set(RequestIDHeader, "chosen-by-client")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder, logs.String()
}

func TestRequestLogHasContextButNoPrivateData(t *testing.T) {
	t.Parallel()
	recorder, logs := perform(t, func(c *gin.Context) { c.Status(http.StatusNoContent) })
	id := recorder.Header().Get(RequestIDHeader)
	if id == "" || id == "chosen-by-client" {
		t.Fatalf("request id = %q", id)
	}
	for _, expected := range []string{"request_id=" + id, "route=/items/:id", "status=204", "method=GET"} {
		if !strings.Contains(logs, expected) {
			t.Errorf("log lacks %q: %s", expected, logs)
		}
	}
	if strings.Contains(logs, "private-value") {
		t.Fatalf("log contains private data: %s", logs)
	}
}

func TestUnexpectedErrorIsLoggedButNotReturned(t *testing.T) {
	t.Parallel()
	recorder, logs := perform(t, func(c *gin.Context) {
		httpx.WriteError(c, errors.New("disk is full"))
	})
	if recorder.Code != http.StatusInternalServerError || strings.Contains(recorder.Body.String(), "disk") {
		t.Fatalf("got %d %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(logs, "disk is full") || !strings.Contains(logs, "level=ERROR") {
		t.Fatalf("log = %s", logs)
	}
}

func TestPanicBecomesInternalError(t *testing.T) {
	t.Parallel()
	recorder, logs := perform(t, func(*gin.Context) { panic("broken invariant") })
	if recorder.Code != http.StatusInternalServerError || !strings.Contains(recorder.Body.String(), "INTERNAL_ERROR") {
		t.Fatalf("got %d %s", recorder.Code, recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), "invariant") || !strings.Contains(logs, "broken invariant") {
		t.Fatalf("body = %s, log = %s", recorder.Body.String(), logs)
	}
}
