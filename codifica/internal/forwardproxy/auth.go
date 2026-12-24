package forwardproxy

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"unicode"
)

// HandlerWithBasicAuthFile requires proxy credentials for HTTP and CONNECT.
// The file is read once and must contain one username:password line per user.
func (p *Proxy) HandlerWithBasicAuthFile(path string) (http.Handler, error) {
	users, err := loadProxyUsers(path)
	if err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !validProxyAuth(r.Header.Values("Proxy-Authorization"), users) {
			w.Header().Set("Proxy-Authenticate", `Basic realm="codifica"`)
			http.Error(w, "proxy authentication required", http.StatusProxyAuthRequired)
			return
		}
		p.serveHTTP(w, r)
	}), nil
}

func loadProxyUsers(path string) (map[string][sha256.Size]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	users := make(map[string][sha256.Size]byte)
	line := 0
	for credentials := range strings.Lines(string(data)) {
		line++
		if s, newline := strings.CutSuffix(credentials, "\n"); newline {
			credentials = strings.TrimSuffix(s, "\r")
		}
		user, password, _ := strings.Cut(credentials, ":")
		if strings.TrimSpace(user) == "" || strings.TrimSpace(password) == "" ||
			strings.IndexFunc(credentials, unicode.IsControl) >= 0 {
			return nil, fmt.Errorf("line %d: expected nonempty username:password", line)
		}
		if _, exists := users[user]; exists {
			return nil, fmt.Errorf("line %d: duplicate username", line)
		}
		// Copy the username so the map doesn't retain the plaintext file.
		users[strings.Clone(user)] = sha256.Sum256([]byte(credentials))
	}
	if len(users) == 0 {
		return nil, errors.New("empty proxy credentials file")
	}
	return users, nil
}

func validProxyAuth(values []string, users map[string][sha256.Size]byte) bool {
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
	user, _, _ := bytes.Cut(credentials, []byte(":"))
	want, found := users[string(user)]
	got := sha256.Sum256(credentials)
	return subtle.ConstantTimeCompare(got[:], want[:]) == 1 && found
}
