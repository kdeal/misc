package reader

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// NewWithProxy authenticates CONNECT requests separately from the Reader API.
// An explicit proxy avoids an accidental direct connection via NO_PROXY.
func NewWithProxy(token, address, tokenFile string) (*Client, error) {
	if address == "" && tokenFile == "" {
		return New(token), nil
	}
	proxy, err := url.Parse(address)
	if err != nil || proxy.Scheme != "http" || proxy.Hostname() == "" || proxy.User != nil ||
		proxy.Path != "" || proxy.RawQuery != "" || proxy.Fragment != "" || tokenFile == "" {
		return nil, errors.New("set CODIFICA_PROXY to an HTTP proxy origin and CODIFICA_TOKEN_FILE to the projected token path")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxy)
	transport.GetProxyConnectHeader = func(_ context.Context, _ *url.URL, _ string) (http.Header, error) {
		// Kubernetes rotates the projected file independently of the process.
		data, err := os.ReadFile(tokenFile)
		if err != nil {
			return nil, err
		}
		bearer := strings.TrimSpace(string(data))
		if bearer == "" || strings.ContainsAny(bearer, " \t\r\n") {
			return nil, errors.New("invalid Codifica service account token")
		}
		return http.Header{"Proxy-Authorization": {"Bearer " + bearer}}, nil
	}
	c := New(token)
	c.http.Transport = transport
	return c, nil
}
