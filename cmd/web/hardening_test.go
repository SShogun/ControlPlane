package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/SShogun/ControlPlane/internal/data"
)

func TestHardeningAndObservability(t *testing.T) {
	t.Run("production refuses unsafe settings", testProductionConfig)
	t.Run("production never runs the demo", testDemoMode)
	t.Run("security headers", testSecurityHeaders)
	t.Run("client address", testClientIP)
	t.Run("new ports share one login limit", testLoginLimitIgnoresPort)
	t.Run("login limiter stays bounded", testLoginLimiterBound)
	t.Run("the demo allows switching people", testDemoLoginLimit)
	t.Run("health and readiness", testHealth)
	t.Run("metrics use route patterns", testMetricLabels)
	t.Run("production metrics are for admins", testMetricsGate)
	t.Run("requests finish during shutdown", testGracefulShutdown)
}

func environment(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
	return rr
}

func testProductionConfig(t *testing.T) {
	secret := strings.Repeat("s", 32)
	for name, env := range map[string]map[string]string{
		"no secret":    {"ENV": "prod", "DATABASE_URL": "postgres://db"},
		"short secret": {"ENV": "prod", "DATABASE_URL": "postgres://db", "CSRF_SECRET": "short"},
		"no database":  {"ENV": "prod", "CSRF_SECRET": secret},
		"unknown env":  {"ENV": "production", "DATABASE_URL": "postgres://db", "CSRF_SECRET": secret},
		"bad proxy":    {"TRUSTED_PROXY_CIDRS": "everyone"},
		"bad port":     {"PORT": "70000"},
	} {
		if _, err := loadConfig(environment(env)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if _, err := loadConfig(environment(nil)); err != nil {
		t.Errorf("development defaults: %v", err)
	}
}

func testDemoMode(t *testing.T) {
	env := map[string]string{"ENV": "prod", "DATABASE_URL": "postgres://db", "CSRF_SECRET": strings.Repeat("s", 32), "DEMO_MODE": "true"}
	cfg, err := loadConfig(environment(env))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DemoMode || !cfg.SecureCookies {
		t.Fatalf("unsafe production config: %+v", cfg)
	}
}

func testSecurityHeaders(t *testing.T) {
	for _, secure := range []bool{false, true} {
		app := newTestApplication()
		app.config.SecureCookies = secure
		h := get(app.securityHeaders(http.NotFoundHandler()), "/").Header()
		if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" ||
			!strings.Contains(h.Get("Content-Security-Policy"), "default-src 'self'") || strings.Contains(h.Get("Content-Security-Policy"), "unsafe") {
			t.Errorf("missing headers: %v", h)
		}
		if got := h.Get("Strict-Transport-Security") != ""; got != secure {
			t.Errorf("secure=%v: HSTS sent=%v", secure, got)
		}
	}
}

func testClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	for name, tc := range map[string]struct{ remote, forwarded, want string }{
		"port is dropped":               {"203.0.113.7:5555", "", "203.0.113.7"},
		"stranger cannot spoof":         {"203.0.113.7:5555", "1.2.3.4", "203.0.113.7"},
		"trusted proxy is believed":     {"10.0.0.1:80", "198.51.100.9", "198.51.100.9"},
		"only the last hop counts":      {"10.0.0.1:80", "1.2.3.4, 198.51.100.9, 10.0.0.2", "198.51.100.9"},
		"rubbish in header is not used": {"10.0.0.1:80", "nonsense", "10.0.0.1"},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = tc.remote
		if tc.forwarded != "" {
			r.Header.Set("X-Forwarded-For", tc.forwarded)
		}
		if got := extractClientIP(r, trusted); got != tc.want {
			t.Errorf("%s: got %s, want %s", name, got, tc.want)
		}
	}
}

func testLoginLimitIgnoresPort(t *testing.T) {
	h := newTestApplication().rateLimitLogin(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for i := range loginBurst + 1 {
		r := httptest.NewRequest(http.MethodPost, "/login", nil)
		r.RemoteAddr = fmt.Sprintf("203.0.113.7:%d", 4000+i)
		r.Header.Set("X-Forwarded-For", fmt.Sprintf("1.2.3.%d", i))
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, r)
		want := http.StatusOK
		if i == loginBurst {
			want = http.StatusTooManyRequests
		}
		if rr.Code != want {
			t.Fatalf("attempt %d: got %d, want %d", i+1, rr.Code, want)
		}
	}
}

func testLoginLimiterBound(t *testing.T) {
	l := &loginLimiter{burst: loginBurst, clients: map[string]*loginClient{}}
	now := time.Now()
	for i := range maxLoginClients + 5 {
		l.allow(fmt.Sprint(i), now.Add(time.Duration(i)*time.Millisecond))
	}
	if len(l.clients) != maxLoginClients {
		t.Fatalf("limiter holds %d clients", len(l.clients))
	}
	l.allow("late", now.Add(time.Hour))
	if len(l.clients) != 1 {
		t.Fatalf("expected stale clients to go, %d left", len(l.clients))
	}
}

func testDemoLoginLimit(t *testing.T) {
	app := newTestApplication()
	app.config.DemoMode = true
	h := app.rateLimitLogin(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for i := range loginBurst * 3 {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/login", nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("attempt %d: got %d", i+1, rr.Code)
		}
	}
}

func testHealth(t *testing.T) {
	app := newTestApplication()
	h := app.routes()
	if code := get(h, "/healthz").Code; code != http.StatusOK {
		t.Errorf("healthz: %d", code)
	}
	if code := get(h, "/readyz").Code; code != http.StatusOK {
		t.Errorf("readyz: %d", code)
	}
	app.pingDB = func(context.Context) error { return errors.New("database password is hunter2") }
	rr := get(h, "/readyz")
	if rr.Code != http.StatusServiceUnavailable || strings.Contains(rr.Body.String(), "hunter2") {
		t.Errorf("readyz without database: %d %s", rr.Code, rr.Body)
	}
}

func testMetricLabels(t *testing.T) {
	app := newTestApplication()
	h := app.routes()
	get(h, "/healthz")
	get(h, "/notebooks/4711")
	app.logAuditEvent(httptest.NewRequest(http.MethodGet, "/", nil), 1, "user_login", "user", 1, nil)
	body := get(h, "/metrics").Body.String()
	for _, want := range []string{
		`controlplane_http_requests_total{method="GET",route="/healthz",status_class="2xx"} 1`,
		`controlplane_http_requests_total{method="GET",route="/*",status_class="2xx"} 1`,
		`controlplane_governance_events_total{event_type="user_login"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "/notebooks/4711") {
		t.Error("raw path used as a label")
	}
}

func testMetricsGate(t *testing.T) {
	app := newTestApplication()
	app.config.State = Production
	h := app.allowMetrics(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for role, want := range map[string]int{"": 403, "reviewer": 403, "admin": 200} {
		r := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		if role != "" {
			r = r.WithContext(contextSetUser(r.Context(), &data.User{ID: 1, Role: role}))
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, r)
		if rr.Code != want {
			t.Errorf("role %q: got %d, want %d", role, rr.Code, want)
		}
	}
	app.config.MetricsPublic = true
	if code := get(h, "/metrics").Code; code != http.StatusOK {
		t.Errorf("public metrics: %d", code)
	}
}

func testGracefulShutdown(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	server := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusNoContent)
	})}
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan error, 1)
	go func() { stopped <- serve(ctx, server, listener) }()

	status := make(chan int, 1)
	go func() {
		resp, err := http.Get("http://" + listener.Addr().String())
		if err != nil {
			status <- 0
			return
		}
		_ = resp.Body.Close()
		status <- resp.StatusCode
	}()
	<-started
	cancel()
	close(release)
	if got := <-status; got != http.StatusNoContent {
		t.Errorf("request in progress was cut off: %d", got)
	}
	if err := <-stopped; err != nil {
		t.Errorf("shutdown: %v", err)
	}
}
