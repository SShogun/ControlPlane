package main

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"golang.org/x/time/rate"
)

func (app *Application) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := app.sessionManager.GetInt(r.Context(), "userID")
		if id == 0 {
			next.ServeHTTP(w, r)
			return
		}
		user, err := app.store.GetUser(r.Context(), id)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}

		if info, ok := r.Context().Value(requestInfoKey).(*requestInfo); ok {
			info.userID = user.ID
		}
		ctx := contextSetUser(r.Context(), &user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (app *Application) requireAuthentication(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if contextGetUser(r.Context()) == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (app *Application) requireRole(role string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user := contextGetUser(r.Context())
			allowed := user != nil && (user.Role == role || (role == "reviewer" && user.Role == "admin"))

			if !allowed {
				app.sessionManager.Put(r.Context(), "flash", "You do not have permission to do that.")
				http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// securityHeaders limits what a browser may do with our pages. The server-rendered pages still use inline styles.
func (app *Application) securityHeaders(next http.Handler) http.Handler {
	const policy = "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; " +
		"base-uri 'self'; form-action 'self'; frame-ancestors 'none'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=()")
		h.Set("Content-Security-Policy", policy)
		if app.config.SecureCookies {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// extractClientIP believes X-Forwarded-For only when the request comes from a trusted proxy.
// It reads the list from the right, because anything further left may be made up by the client.
func extractClientIP(r *http.Request, trusted []netip.Prefix) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	client, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	client = client.Unmap()
	isTrusted := func(ip netip.Addr) bool {
		return slices.ContainsFunc(trusted, func(p netip.Prefix) bool { return p.Contains(ip) })
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0 && isTrusted(client); i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		client = hop.Unmap()
	}
	return client.String()
}

const (
	loginBurst        = 5
	maxLoginClients   = 10_000
	loginClientExpiry = 3 * time.Minute
)

type loginClient struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// loginLimiter allows each address 5 attempts at once and 5 more per minute.
type loginLimiter struct {
	mu      sync.Mutex
	clients map[string]*loginClient
}

func (l *loginLimiter) allow(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	client, found := l.clients[ip]
	if !found {
		if len(l.clients) >= maxLoginClients {
			l.evict(now)
		}
		client = &loginClient{limiter: rate.NewLimiter(rate.Every(time.Minute/loginBurst), loginBurst)}
		l.clients[ip] = client
	}
	client.lastSeen = now
	return client.limiter.AllowN(now, 1)
}

// evict drops everyone who has been away for a while, or else the one seen longest ago.
func (l *loginLimiter) evict(now time.Time) {
	var oldest string
	for ip, client := range l.clients {
		if now.Sub(client.lastSeen) > loginClientExpiry {
			delete(l.clients, ip)
		} else if oldest == "" || client.lastSeen.Before(l.clients[oldest].lastSeen) {
			oldest = ip
		}
	}
	if len(l.clients) >= maxLoginClients {
		delete(l.clients, oldest)
	}
}

func (app *Application) rateLimitLogin(next http.Handler) http.Handler {
	limiter := &loginLimiter{clients: map[string]*loginClient{}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := extractClientIP(r, app.config.TrustedProxies)
		if r.Method == http.MethodPost && !limiter.allow(ip, time.Now()) {
			app.logger.Warn("login rate limit exceeded", "client_ip", ip)
			w.Header().Set("Retry-After", "60")
			app.writeError(w, &apiError{status: http.StatusTooManyRequests, Code: "rate_limited", Message: "Too many sign-in attempts. Wait a minute and try again."})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requestInfo lets authenticate tell the outer request logger who the user is.
type requestInfo struct{ userID int }

func (app *Application) requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := &requestInfo{}
		r = r.WithContext(context.WithValue(r.Context(), requestInfoKey, info))
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		start := time.Now()
		next.ServeHTTP(ww, r)
		app.logger.Info("request",
			"request_id", middleware.GetReqID(r.Context()),
			"method", r.Method,
			"route", routePattern(r),
			"status", statusOf(ww),
			"duration_ms", time.Since(start).Milliseconds(),
			"client_ip", extractClientIP(r, app.config.TrustedProxies),
			"user_id", info.userID,
		)
	})
}
