package main

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// metrics has its own registry, so tests can build many applications side by side.
type metrics struct {
	registry   *prometheus.Registry
	requests   *prometheus.CounterVec
	duration   *prometheus.HistogramVec
	governance *prometheus.CounterVec
}

func newMetrics(pool *pgxpool.Pool) *metrics {
	m := &metrics{
		registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "controlplane_http_requests_total", Help: "HTTP requests by route.",
		}, []string{"method", "route", "status_class"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "controlplane_http_request_duration_seconds", Help: "HTTP request duration by route.",
		}, []string{"method", "route"}),
		governance: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "controlplane_governance_events_total", Help: "Governance actions by type.",
		}, []string{"event_type"}),
	}
	m.registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.requests, m.duration, m.governance,
	)
	if pool != nil {
		m.registerPool(pool)
	}
	return m
}

func (m *metrics) registerPool(pool *pgxpool.Pool) {
	gauge := func(name, help string, value func(*pgxpool.Stat) int32) {
		m.registry.MustRegister(prometheus.NewGaugeFunc(
			prometheus.GaugeOpts{Name: "controlplane_db_pool_" + name, Help: help},
			func() float64 { return float64(value(pool.Stat())) },
		))
	}
	gauge("acquired_conns", "Database connections in use.", (*pgxpool.Stat).AcquiredConns)
	gauge("idle_conns", "Idle database connections.", (*pgxpool.Stat).IdleConns)
	gauge("total_conns", "Open database connections.", (*pgxpool.Stat).TotalConns)
	gauge("max_conns", "Most database connections allowed.", (*pgxpool.Stat).MaxConns)
}

func (m *metrics) handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

// instrument labels requests by route pattern, never by raw path, so the number of series stays bounded.
func (m *metrics) instrument(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		start := time.Now()
		next.ServeHTTP(ww, r)

		method, route := knownMethod(r.Method), routePattern(r)
		m.requests.WithLabelValues(method, route, strconv.Itoa(statusOf(ww)/100)+"xx").Inc()
		m.duration.WithLabelValues(method, route).Observe(time.Since(start).Seconds())
	})
}

func routePattern(r *http.Request) string {
	if rctx := chi.RouteContext(r.Context()); rctx != nil {
		if pattern := rctx.RoutePattern(); pattern != "" {
			return pattern
		}
	}
	return "unmatched"
}

// statusOf treats a handler that never wrote a header as 200, like net/http does.
func statusOf(w middleware.WrapResponseWriter) int {
	if w.Status() == 0 {
		return http.StatusOK
	}
	return w.Status()
}

func knownMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return method
	}
	return "other"
}
