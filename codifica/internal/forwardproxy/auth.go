package forwardproxy

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

type account struct {
	digest   [sha256.Size]byte
	requests *atomic.Uint64
}

func validUsername(user string) bool {
	return utf8.ValidString(user) && strings.TrimSpace(user) != "" &&
		!strings.Contains(user, ":") && strings.IndexFunc(user, unicode.IsControl) < 0
}

func loadProxyUsers(path string, previous map[string]account) (map[string]account, error) {
	file, err := openAccessFile(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	users := make(map[string]account)
	line := 0
	for credentials := range strings.Lines(string(data)) {
		line++
		if s, newline := strings.CutSuffix(credentials, "\n"); newline {
			credentials = strings.TrimSuffix(s, "\r")
		}
		user, password, _ := strings.Cut(credentials, ":")
		if !validUsername(user) || strings.TrimSpace(password) == "" ||
			strings.IndexFunc(password, unicode.IsControl) >= 0 {
			return nil, fmt.Errorf("line %d: expected nonempty username:password", line)
		}
		if _, exists := users[user]; exists {
			return nil, fmt.Errorf("line %d: duplicate username", line)
		}
		// Copy the username so the map doesn't retain the plaintext file.
		requests := previous[user].requests
		if requests == nil {
			requests = new(atomic.Uint64)
		}
		users[strings.Clone(user)] = account{digest: sha256.Sum256([]byte(credentials)), requests: requests}
	}
	if len(users) == 0 {
		return nil, errors.New("empty proxy credentials file")
	}
	return users, nil
}

func authenticate(values []string, users map[string]account) (string, bool) {
	if len(values) != 1 {
		return "", false
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Basic") {
		return "", false
	}
	credentials, err := base64.StdEncoding.Strict().DecodeString(strings.TrimLeft(token, " "))
	if err != nil {
		return "", false
	}
	user, _, _ := bytes.Cut(credentials, []byte(":"))
	want, found := users[string(user)]
	got := sha256.Sum256(credentials)
	if subtle.ConstantTimeCompare(got[:], want.digest[:]) != 1 || !found {
		return "", false
	}
	return string(user), true
}
