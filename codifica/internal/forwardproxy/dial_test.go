package forwardproxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestPublicIP(t *testing.T) {
	for _, addr := range []string{
		"127.0.0.1", "::1", "::", "0.0.0.0", "10.43.0.1", "172.16.1.1", "192.168.0.1",
		"100.100.100.200", "169.254.169.254", "fe80::1", "fc00::1", "ff02::1", "224.0.0.1",
		"::ffff:10.1.2.3", "64:ff9b::a00:1", "2002:7f00:1::", "2001:db8::1", "198.18.0.1",
	} {
		if publicIP(netip.MustParseAddr(addr)) {
			t.Errorf("allowed %s", addr)
		}
	}
	for _, addr := range []string{"1.1.1.1", "::ffff:8.8.8.8", "2606:4700:4700::1111"} {
		if !publicIP(netip.MustParseAddr(addr)) {
			t.Errorf("blocked %s", addr)
		}
	}
}

func TestRestrictedDial(t *testing.T) {
	p := testProxy(t, localAccess)
	p.RestrictToPublicIPs()
	server := httptest.NewServer(p.Handler())
	defer server.Close()
	client := &http.Client{Timeout: 5 * time.Second}
	// An HTTP server capable of hijacking is needed to exercise the CONNECT dial.
	for _, method := range []string{http.MethodGet, http.MethodConnect} {
		req, err := http.NewRequest(method, server.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Proxy-Authorization", "Bearer alice-token")
		req.Host = "localhost:12345"
		if method == http.MethodGet {
			req.URL.Opaque = "http://" + req.Host + "/"
		} else {
			req.URL.Path = ""
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusForbidden || string(body) != errRestrictedIP.Error()+"\n" {
			t.Errorf("%s: got %s", method, resp.Status)
		}
	}
}
