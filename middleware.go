package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Middleware bersama. Lihat docs/DESAIN.md bagian 5 dan 6.

type contextKey int

const userKey contextKey = iota

// currentUser mengembalikan user yang login, atau nil.
func currentUser(r *http.Request) *User {
	u, _ := r.Context().Value(userKey).(*User)
	return u
}

// loadUser membaca token dan menyimpan user di context request.
// Halaman web memakai cookie, API memakai header Authorization: Bearer <token>.
// API tidak menerima cookie, jadi tidak bisa dipanggil lewat CSRF dari situs lain.
func (a *App) loadUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := sessionToken(r)
		if token == "" {
			next.ServeHTTP(w, r)
			return
		}
		user, err := a.userByToken(r.Context(), token)
		if err != nil {
			serverError(w, r, err)
			return
		}
		if user != nil {
			// Setelah logout, tombol Back tidak boleh menampilkan halaman milik user ini.
			w.Header().Set("Cache-Control", "no-store")
			r = r.WithContext(context.WithValue(r.Context(), userKey, user))
		}
		next.ServeHTTP(w, r)
	})
}

func sessionToken(r *http.Request) string {
	if isAPI(r) {
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		return token
	}
	if strings.HasPrefix(r.URL.Path, "/static/") {
		return ""
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		return c.Value
	}
	return ""
}

func isAPI(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/api/")
}

// requireLogin: tanpa login, halaman web diarahkan ke /login dan API dijawab 401.
func requireLogin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if currentUser(r) == nil {
			if isAPI(r) {
				writeError(w, http.StatusUnauthorized, "Harus login.")
				return
			}
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

// requireAdmin: selain admin dijawab 403.
func requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return requireLogin(func(w http.ResponseWriter, r *http.Request) {
		if currentUser(r).Role != "admin" {
			if isAPI(r) {
				writeError(w, http.StatusForbidden, "Khusus admin.")
				return
			}
			errorPage(w, r, http.StatusForbidden, "Halaman ini khusus admin.")
			return
		}
		next(w, r)
	})
}

// securityHeaders memberi tahu browser untuk membatasi apa yang boleh dilakukan halaman.
func securityHeaders(next http.Handler) http.Handler {
	const csp = "default-src 'self'; " +
		"img-src 'self' data:; " +
		"frame-src https://www.openstreetmap.org; " + // peta lokasi studio
		"frame-ancestors 'none'; base-uri 'self'; form-action 'self'"

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

// limitBody menolak body request lebih dari 1 MB, termasuk form biasa.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
		next.ServeHTTP(w, r)
	})
}

// rateLimit membatasi tiap IP maksimal max request per window.
func rateLimit(max int, window time.Duration, next http.HandlerFunc) http.HandlerFunc {
	return newLimiter(max, window).wrap(next)
}

type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string]*hitCount
}

type hitCount struct {
	count int
	start time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, hits: map[string]*hitCount{}}
}

func (l *limiter) wrap(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !l.allow(clientIP(r), time.Now()) {
			w.Header().Set("Retry-After", strconv.Itoa(int(l.window.Seconds())))
			const msg = "Terlalu banyak percobaan. Coba lagi nanti."
			if isAPI(r) {
				writeError(w, http.StatusTooManyRequests, msg)
				return
			}
			errorPage(w, r, http.StatusTooManyRequests, msg)
			return
		}
		next(w, r)
	}
}

func (l *limiter) allow(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	h, ok := l.hits[ip]
	if !ok || now.Sub(h.start) >= l.window {
		l.forgetExpired(now)
		l.hits[ip] = &hitCount{count: 1, start: now}
		return true
	}
	h.count++
	return h.count <= l.max
}

// forgetExpired membuang catatan yang sudah lewat window supaya map tidak terus membesar.
func (l *limiter) forgetExpired(now time.Time) {
	for ip, h := range l.hits {
		if now.Sub(h.start) >= l.window {
			delete(l.hits, ip)
		}
	}
}

// clientIP memakai alamat koneksi langsung. Header X-Forwarded-For tidak dipercaya
// karena bisa diisi bebas oleh pengirim.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		log.Printf("clientIP: %v", err)
		return r.RemoteAddr
	}
	return host
}
