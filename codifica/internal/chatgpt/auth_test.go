//go:build linux

package chatgpt

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestLogin(t *testing.T) {
	login, err := BeginLogin("stable-host-id")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(login.URL)
	q := u.Query()
	hash := sha256.Sum256([]byte(login.verifier))
	if q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(hash[:]) || q.Get("state") != login.State || q.Get("redirect_uri") != "http://127.0.0.1:1455/auth/callback" || q.Get("nonce") == "" {
		t.Fatal("invalid PKCE parameters")
	}
	if u.String() == "" || u.Host != "auth.openai.com" || u.Path != "/api/accounts/authorize" || q.Get("client_id") != "dynamic_agent_client" || q.Get("ext_agent_host_id") != "stable-host-id" || !strings.Contains(q.Get("scope"), "chatgpt.tokens.use.direct") {
		t.Fatal("invalid direct authorization parameters")
	}
	calls := 0
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://auth.openai.com/api/accounts/oauth/token" || r.Method != "POST" {
			t.Errorf("wrong token endpoint: %s", r.URL)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("client_id") != "issued-client" || r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("code_verifier") != login.verifier || r.Form.Get("code") != "auth-code" || r.Form.Get("redirect_uri") != "http://127.0.0.1:1455/auth/callback" || r.Form.Get("resource") != "https://api.openai.com/v1" {
			t.Error("invalid exchange form")
		}
		return response(200, `{"access_token":"access","refresh_token":"refresh","expires_in":3600,"scope":"scope"}`), nil
	})}
	for _, callback := range []string{
		RedirectURI + "?code=auth-code&state=wrong&client_id=issued-client",
		"https://evil.example/auth/callback?state=" + login.State,
		RedirectURI + "?state=" + login.State + "&error=access_denied",
		RedirectURI + "?state=" + login.State + "&code=a&code=b",
		RedirectURI + "?state=" + login.State + "&code=auth-code",
	} {
		if _, err := login.Exchange(context.Background(), client, callback); err == nil {
			t.Error("accepted invalid callback")
		}
	}
	if calls != 0 {
		t.Fatal("invalid callback reached token endpoint")
	}
	c, err := login.Exchange(context.Background(), client, RedirectURI+"?code=auth-code&state="+login.State+"&client_id=issued-client")
	if err != nil {
		t.Fatal(err)
	}
	if c.ClientID != "issued-client" || c.Access != "access" || c.Refresh != "refresh" || time.Until(c.Expires) < 59*time.Minute {
		t.Fatal("invalid credentials")
	}
}

func TestRefreshPersistsAndSerializes(t *testing.T) {
	var calls atomic.Int32
	m := &Manager{Path: filepath.Join(t.TempDir(), "private", "auth.json"), Store: &Store{Providers: map[string]Credential{OpenAI: {Access: "expired", Refresh: "old-refresh", ClientID: "issued-client", Expires: time.Now().Add(-time.Hour)}}}}
	m.Client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		_ = r.ParseForm()
		if r.URL.String() != "https://auth.openai.com/api/accounts/oauth/token" || r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "old-refresh" || r.Form.Get("client_id") != "issued-client" || r.Form.Get("resource") != "https://api.openai.com/v1" {
			t.Error("wrong refresh endpoint or form")
		}
		return response(200, `{"access_token":"new-access","refresh_token":"rotated","expires_in":3600}`), nil
	})}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			token, err := m.Token(context.Background())
			if err != nil || token != "new-access" {
				t.Errorf("token: %s, %v", token, err)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("refresh count = %d", calls.Load())
	}
	saved, err := Load(m.Path)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Providers[OpenAI].Refresh != "rotated" || saved.Providers[OpenAI].ClientID != "issued-client" {
		t.Fatal("rotation not persisted")
	}
	info, err := os.Stat(m.Path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("credential permissions %o", info.Mode().Perm())
	}
}

func TestRefreshFailureDoesNotLeakSecrets(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(400, `{"error":"secret-refresh-token"}`), nil
	})}
	_, err := requestToken(context.Background(), client, url.Values{}, Credential{})
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRefreshRetainsTokenWhenNotRotated(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(200, `{"access_token":"new","expires_in":3600}`), nil
	})}
	c, err := requestToken(context.Background(), client, url.Values{}, Credential{Refresh: "old", ClientID: "issued-client", Scope: "scope"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Refresh != "old" || c.Scope != "scope" || c.ClientID != "issued-client" {
		t.Fatal("lost retained credential fields")
	}
}

func TestPersistenceFailureBlocksUseUntilSaved(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(blocker, []byte("block"), 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	m := &Manager{Path: filepath.Join(blocker, "auth.json"), Store: &Store{Providers: map[string]Credential{OpenAI: {Access: "expired", Refresh: "old", ClientID: "issued-client"}}}, Client: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return response(200, `{"access_token":"new","refresh_token":"rotated","expires_in":3600}`), nil
	})}}
	for range 2 {
		if token, err := m.Token(context.Background()); err == nil || token != "" {
			t.Fatal("used unpersisted credentials")
		}
	}
	m.Path = filepath.Join(dir, "auth.json")
	token, err := m.Token(context.Background())
	if err != nil || token != "new" || calls != 1 {
		t.Fatalf("rotation lost: token=%s calls=%d err=%v", token, calls, err)
	}
	saved, err := Load(m.Path)
	if err != nil || saved.Providers[OpenAI].Refresh != "rotated" {
		t.Fatal("did not persist rotation on retry")
	}
}

func TestExistingOpenAICredentialStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	// Preserve the original on-disk credential key and fields without migration.
	data := `{"device_id":"existing-host","providers":{"openai":{"access":"existing-access","refresh":"existing-refresh","client_id":"existing-issued-client","scope":"scope","expires":"2099-01-01T00:00:00Z"}}}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	manager := &Manager{Path: path, Store: store}
	token, err := manager.Token(context.Background())
	if err != nil || token != "existing-access" || store.DeviceID != "existing-host" || store.Providers[OpenAI].ClientID != "existing-issued-client" {
		t.Fatalf("existing credentials are not compatible: %v", err)
	}
}

func TestCallbackGrantValidation(t *testing.T) {
	login, err := BeginLogin("host")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://127.0.0.1:1455/auth/callback?state=" + login.State
	for _, tc := range []struct {
		suffix string
		valid  bool
	}{
		{"", false}, {"&code=", false}, {"&code=a&code=b", false},
		{"&error=denied", true}, {"&error=", false}, {"&error=denied&error=other", false},
		{"&error=denied&code=a", false}, {"&code=a", false},
		{"&code=a&client_id=issued&client_id=other", false},
		{"&code=a&client_id=issued", true},
	} {
		if err := login.ValidateCallback(base + tc.suffix); (err == nil) != tc.valid {
			t.Errorf("callback %q: valid=%v err=%v", tc.suffix, tc.valid, err)
		}
	}
}
