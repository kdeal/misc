package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Each password has a separate signing key derived from the existing server
// secret. Removing a password revokes only cookies issued for that password.
type credential struct {
	digest [32]byte
	key    []byte
}

func (c credential) sign(expiry string) string {
	mac := hmac.New(sha256.New, c.key)
	mac.Write([]byte(expiry))
	return expiry + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func validSession(value string, credentials []credential) bool {
	expiry, _, ok := strings.Cut(value, ".")
	until, err := strconv.ParseInt(expiry, 10, 64)
	if !ok || err != nil || until <= time.Now().Unix() {
		return false
	}
	for _, c := range credentials {
		if hmac.Equal([]byte(value), []byte(c.sign(expiry))) {
			return true
		}
	}
	return false
}

func WithPasswords(next http.Handler, secret string, passwords ...string) http.Handler {
	if secret == "" || len(passwords) == 0 {
		panic("missing login configuration")
	}
	credentials := make([]credential, len(passwords))
	for i, p := range passwords {
		if strings.TrimSpace(p) == "" || p == secret {
			panic("invalid library password")
		}
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte("readwise-lite/session/v1:" + p))
		credentials[i] = credential{sha256.Sum256([]byte(p)), mac.Sum(nil)}
	}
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
				match := -1
				for i, c := range credentials {
					match = subtle.ConstantTimeSelect(subtle.ConstantTimeCompare(got[:], c.digest[:]), i, match)
				}
				if match < 0 {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					w.WriteHeader(http.StatusUnauthorized)
					render(w, "login.html", true)
					return
				}
				session := credentials[match].sign(strconv.FormatInt(time.Now().Add(30*24*time.Hour).Unix(), 10))
				http.SetCookie(w, &http.Cookie{Name: name, Value: session, Path: "/", HttpOnly: true, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteLaxMode})
				http.Redirect(w, r, "/", http.StatusSeeOther)
			default:
				w.Header().Set("Allow", "GET, HEAD, POST")
				http.Error(w, "Method not allowed", 405)
			}
			return
		}
		cookie, err := r.Cookie(name)
		if err == nil && validSession(cookie.Value, credentials) {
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
