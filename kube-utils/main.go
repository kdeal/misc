package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type api struct {
	base    string
	client  *http.Client
	headers http.Header
}

func newAPI(base string) *api {
	return &api{
		base:    strings.TrimRight(base, "/"),
		headers: http.Header{"Accept": {"application/json"}},
		client: &http.Client{
			Timeout:       30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (a *api) request(method, path string, body, result any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, a.base+path, reader)
	if err != nil {
		return err
	}
	req.Header = a.headers.Clone()
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: %s", method, path, resp.Status)
	}
	if result != nil {
		if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
			return fmt.Errorf("decode %s: %w", path, err)
		}
	}
	return nil
}

func clusterAPI() (*api, error) {
	const dir = "/var/run/secrets/kubernetes.io/serviceaccount/"
	token, err := os.ReadFile(dir + "token")
	if err != nil {
		return nil, err
	}
	ca, err := os.ReadFile(dir + "ca.crt")
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		return nil, errors.New("invalid Kubernetes CA")
	}
	host := net.JoinHostPort(os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT"))
	k := newAPI("https://" + host)
	k.client.Transport = &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}
	k.headers.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	return k, nil
}

type dnsEntry struct {
	Metadata struct{ Name string }
	Spec     struct{ Host, Target, Type string }
}

func listRecords(k *api, group, version, plural string) (records, error) {
	path := "/apis/" + url.PathEscape(group) + "/" + url.PathEscape(version) + "/" + url.PathEscape(plural)
	desired := records{"hosts": {}, "cnameRecords": {}}
	next := path
	for {
		var page struct {
			Metadata struct{ Continue string }
			Items    []dnsEntry
		}
		if err := k.request("GET", next, nil, &page); err != nil {
			return nil, err
		}
		if page.Items == nil {
			return nil, errors.New("Kubernetes response missing items")
		}
		for _, entry := range page.Items {
			s := entry.Spec
			if strings.TrimSpace(s.Host) == "" || strings.TrimSpace(s.Target) == "" {
				return nil, fmt.Errorf("invalid DnsEntry %s: missing host or target", entry.Metadata.Name)
			}
			switch strings.ToUpper(s.Type) {
			case "A":
				if net.ParseIP(s.Target) == nil {
					return nil, fmt.Errorf("invalid IP address in DnsEntry %s", entry.Metadata.Name)
				}
				desired["hosts"][s.Target+" "+s.Host] = true
			case "CNAME":
				desired["cnameRecords"][s.Host+","+s.Target] = true
			default:
				return nil, fmt.Errorf("invalid type in DnsEntry %s", entry.Metadata.Name)
			}
		}
		if page.Metadata.Continue == "" {
			return desired, nil
		}
		next = path + "?continue=" + url.QueryEscape(page.Metadata.Continue)
	}
}

func run(dryRun bool) error {
	mode := "apply"
	if dryRun {
		mode = "dry run"
	}
	fmt.Printf("Starting Pi-hole sync (%s)\n", mode)
	base, group := os.Getenv("PIHOLE_BASE_URL"), os.Getenv("CRD_GROUP")
	if base == "" || group == "" {
		return errors.New("PIHOLE_BASE_URL and CRD_GROUP are required")
	}
	version := os.Getenv("CRD_VERSION")
	if version == "" {
		version = "v1alpha1"
	}
	plural := os.Getenv("CRD_PLURAL")
	if plural == "" {
		plural = "dnsentries"
	}
	k, err := clusterAPI()
	if err != nil {
		return err
	}
	desired, err := listRecords(k, group, version, plural)
	if err != nil {
		return err
	}
	if err := syncDNS(newAPI(base), os.Getenv("PIHOLE_API_KEY"), desired, dryRun); err != nil {
		return err
	}
	fmt.Printf("Pi-hole sync complete (%s)\n", mode)
	return nil
}

func main() {
	dryRun := flag.Bool("dry-run", false, "Print planned additions and removals without changing Pi-hole")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*dryRun); err != nil {
		fmt.Fprintln(os.Stderr, "Pi-hole sync failed:", err)
		os.Exit(1)
	}
}
