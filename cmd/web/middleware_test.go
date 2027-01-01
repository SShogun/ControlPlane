package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRateLimitLogin(t *testing.T) {
	app := newTestApplication()

	// A dummy handler that represents our loginSubmit route
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Wrap our dummy handler in the rate limiter
	handler := app.rateLimitLogin(next)

	// We configured the limiter to allow a burst of 5 requests.
	// So, the first 5 rapid-fire POST requests from the same IP should succeed.
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest(http.MethodPost, "/login", nil)
		req.RemoteAddr = "192.168.1.1:12345" // Simulate the same user IP
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected request %d to be allowed (200 OK), got %d", i+1, rr.Code)
		}
	}

	// The 6th request in the same minute should be blocked!
	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	req.RemoteAddr = "192.168.1.1:12345"
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusTooManyRequests {
		t.Errorf("expected 6th request to be blocked (429 Too Many Requests), got %d", rr.Code)
	}
}
