package main

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRouterUsesTheStandardResponses(t *testing.T) {
	t.Parallel()
	router, err := newRouter(slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		method, path string
		status       int
		contains     string
	}{
		{http.MethodGet, "/healthz", 200, `{"data":{"status":"alive"}}`},
		{http.MethodGet, "/missing", 404, `"code":"NOT_FOUND"`},
		{http.MethodPost, "/healthz", 405, `"code":"METHOD_NOT_ALLOWED"`},
	}
	for _, test := range cases {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), test.method, test.path, nil))
		if recorder.Code != test.status || !strings.Contains(recorder.Body.String(), test.contains) {
			t.Errorf("%s %s: got %d %s", test.method, test.path, recorder.Code, recorder.Body.String())
		}
	}
}
