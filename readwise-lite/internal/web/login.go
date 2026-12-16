package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strings"
)

// WithPassword protects the entire single-user library. A fresh random
// credential on each startup invalidates cookies from previous runs.
func WithPassword(next http.Handler, password string) http.Handler {
	if strings.TrimSpace(password) == "" {
		panic("missing library password")
	}
	expected := sha256.Sum256([]byte(password))
	session := rand.Text()
	const name = "readwise_lite_session"
	return http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if r.URL.Path == "/login" {
			w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
			switch r.Method {
			case http.MethodGet, http.MethodHead:
				render(w, "login.html", false)
			case http.MethodPost:
				r.Body = http.MaxBytesReader(w, r.Body, 8192)
				if r.ParseForm() != nil {
					http.Error(w, "Invalid login request", 400)
					return
				}
				got := sha256.Sum256([]byte(r.PostForm.Get("password")))
				if subtle.ConstantTimeCompare(got[:], expected[:]) != 1 {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					w.WriteHeader(http.StatusUnauthorized)
					render(w, "login.html", true)
					return
				}
				http.SetCookie(w, &http.Cookie{Name: name, Value: session, Path: "/", HttpOnly: true, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteLaxMode})
				http.Redirect(w, r, "/", http.StatusSeeOther)
			default:
				w.Header().Set("Allow", "GET, HEAD, POST")
				http.Error(w, "Method not allowed", 405)
			}
			return
		}
		cookie, err := r.Cookie(name)
		if err == nil && subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(session)) == 1 {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		http.Error(w, "Log in to continue", http.StatusUnauthorized)
	}))
}
