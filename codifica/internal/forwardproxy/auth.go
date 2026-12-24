package forwardproxy

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"strings"
	"unicode"
)

// HandlerWithBasicAuthFile requires proxy credentials for HTTP and CONNECT.
// The file is read once and must contain a single username:password line.
func (p *Proxy) HandlerWithBasicAuthFile(path string) (http.Handler, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	credentials, newline := strings.CutSuffix(string(data), "\n")
	if newline {
		credentials = strings.TrimSuffix(credentials, "\r")
	}
	user, password, _ := strings.Cut(credentials, ":")
	if strings.TrimSpace(user) == "" || strings.TrimSpace(password) == "" ||
		strings.IndexFunc(credentials, unicode.IsControl) >= 0 {
		return nil, errors.New("expected one username:password line with nonempty credentials")
	}
	// Compare fixed-size digests so the comparison doesn't reveal credential length.
	want := sha256.Sum256([]byte(credentials))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !validProxyAuth(r.Header.Values("Proxy-Authorization"), want) {
			w.Header().Set("Proxy-Authenticate", `Basic realm="codifica"`)
			http.Error(w, "proxy authentication required", http.StatusProxyAuthRequired)
			return
		}
		p.serveHTTP(w, r)
	}), nil
}

func validProxyAuth(values []string, want [sha256.Size]byte) bool {
	if len(values) != 1 {
		return false
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Basic") {
		return false
	}
	credentials, err := base64.StdEncoding.Strict().DecodeString(strings.TrimLeft(token, " "))
	if err != nil {
		return false
	}
	got := sha256.Sum256(credentials)
	return subtle.ConstantTimeCompare(got[:], want[:]) == 1
}
