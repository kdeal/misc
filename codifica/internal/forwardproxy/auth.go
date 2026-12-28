package forwardproxy

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	serviceAccountDir    = "/var/run/secrets/kubernetes.io/serviceaccount"
	reviewPath           = "/apis/authentication.k8s.io/v1/tokenreviews"
	serviceAccountPrefix = "system:serviceaccount:"
)

var accountLabel = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

func validServiceAccount(user string) bool {
	identity, ok := strings.CutPrefix(user, serviceAccountPrefix)
	ns, name, found := strings.Cut(identity, ":")
	if !ok || !found || len(ns) > 63 || !accountLabel.MatchString(ns) || len(name) > 253 {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if !accountLabel.MatchString(label) {
			return false
		}
	}
	return true
}

type kubeClient struct {
	client                       *http.Client
	baseURL, tokenPath, audience string
}

func inClusterClient(dir, audience string) (*kubeClient, error) {
	host, port := os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT")
	if net.ParseIP(host) == nil || !validPort(port) {
		return nil, errors.New("Kubernetes service host and port are required")
	}
	if audience == "" || strings.TrimSpace(audience) != audience {
		return nil, errors.New("a proxy token audience is required")
	}
	ca, err := os.ReadFile(filepath.Join(dir, "ca.crt"))
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		return nil, errors.New("invalid Kubernetes API CA")
	}
	r := &kubeClient{
		baseURL:   "https://" + net.JoinHostPort(host, port),
		tokenPath: filepath.Join(dir, "token"),
		audience:  audience,
		client: &http.Client{
			// Never send either token through an environment proxy or a redirect.
			Transport: &http.Transport{
				TLSClientConfig:       &tls.Config{RootCAs: roots},
				ResponseHeaderTimeout: 5 * time.Second,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	if _, err := r.reviewerToken(); err != nil {
		return nil, err
	}
	return r, nil
}

// Reopen the projected token for each API call so kubelet rotation takes effect.
func (r *kubeClient) reviewerToken() (string, error) {
	data, err := os.ReadFile(r.tokenPath)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", errors.New("empty Kubernetes reviewer token")
	}
	return token, nil
}

func (r *kubeClient) request(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	token, err := r.reviewerToken()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, r.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return r.client.Do(req)
}

type tokenReview struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Spec       struct {
		Token     string   `json:"token"`
		Audiences []string `json:"audiences"`
	} `json:"spec"`
}

type reviewResult struct {
	Status struct {
		Authenticated bool     `json:"authenticated"`
		Audiences     []string `json:"audiences"`
		User          struct {
			Username string `json:"username"`
		} `json:"user"`
		Error string `json:"error"`
	} `json:"status"`
}

// An empty identity means the presented token was rejected. Transport and
// API failures are separate so clients can retry without changing credentials.
func (r *kubeClient) review(ctx context.Context, token string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	review := tokenReview{APIVersion: "authentication.k8s.io/v1", Kind: "TokenReview"}
	review.Spec.Token = token
	review.Spec.Audiences = []string{r.audience}
	body, err := json.Marshal(review)
	if err != nil {
		return "", err
	}
	resp, err := r.request(ctx, http.MethodPost, reviewPath, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Kubernetes TokenReview returned HTTP %d", resp.StatusCode)
	}
	const maxResponse = 1 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxResponse {
		return "", errors.New("oversized Kubernetes TokenReview response")
	}
	var result reviewResult
	if err := json.Unmarshal(data, &result); err != nil {
		return "", err
	}
	status := result.Status
	if !status.Authenticated || status.Error != "" || !slices.Contains(status.Audiences, r.audience) || !validServiceAccount(status.User.Username) {
		return "", nil
	}
	return status.User.Username, nil
}

func proxyToken(values []string) string {
	if len(values) != 1 {
		return ""
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	token = strings.TrimLeft(token, " ")
	if strings.ContainsAny(token, " \t\r\n,") {
		return ""
	}
	return token
}
