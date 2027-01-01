package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestEmbeddedSPAFallback(t *testing.T) {
	app := newTestApplication()
	app.assets = fstest.MapFS{
		"index.html":       {Data: []byte("<title>the app</title>")},
		"favicon.svg":      {Data: []byte("<svg/>")},
		"assets/app-1a.js": {Data: []byte("script")},
	}
	h := app.routes()

	for _, tc := range []struct {
		path   string
		status int
		body   string
	}{
		{"/", http.StatusOK, "the app"},
		{"/notebooks/42", http.StatusOK, "the app"},
		{"/assets/app-1a.js", http.StatusOK, "script"},
		{"/favicon.svg", http.StatusOK, "<svg/>"},
		{"/assets/old.js", http.StatusNotFound, "not found"},
		{"/assets/", http.StatusOK, "the app"},
		{"/../api.go", http.StatusBadRequest, "invalid"},
		{"/api/v1/does-not-exist", http.StatusNotFound, `"error":"not_found"`},
		{"/api/v2", http.StatusNotFound, `"error":"not_found"`},
	} {
		rr := get(h, tc.path)
		if rr.Code != tc.status || !strings.Contains(rr.Body.String(), tc.body) {
			t.Errorf("%s: got %d %q", tc.path, rr.Code, rr.Body)
		}
	}
}

func TestOnlyReadsReachTheInterface(t *testing.T) {
	rr := httptest.NewRecorder()
	newTestApplication().routes().ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/login", nil))
	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("got %d, want 405", rr.Code)
	}
}
