package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestListRecords(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" || r.URL.Path != "/apis/example.org/v2/records" {
			t.Error("wrong cluster request")
		}
		if r.URL.Query().Get("continue") == "" {
			fmt.Fprint(w, `{"metadata":{"continue":"a+b"},"items":[{"spec":{"type":"A","host":"web","target":"192.0.2.1"}}]}`)
		} else {
			if r.URL.Query().Get("continue") != "a+b" {
				t.Error("wrong page token")
			}
			fmt.Fprint(w, `{"items":[{"spec":{"type":"CNAME","host":"alias","target":"web"}}]}`)
		}
	}))
	defer server.Close()
	k := newAPI(server.URL)
	k.headers.Set("Authorization", "Bearer token")
	got, err := listRecords(k, "example.org", "v2", "records")
	if err != nil || !got["hosts"]["192.0.2.1 web"] || !got["cnameRecords"]["alias,web"] {
		t.Fatalf("%v %v", got, err)
	}
}

func TestRejectIncompleteData(t *testing.T) {
	for _, body := range []string{
		`{}`, `{"items":null}`, `{"items":[{}]}`,
		`{"items":[{"spec":{"host":"web","target":"bad-ip","type":"A"}}]}`,
		`{"items":[{"spec":{"host":" ","target":"web","type":"CNAME"}}]}`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
		_, err := listRecords(newAPI(server.URL), "example.org", "v1", "entries")
		server.Close()
		if err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}

func TestSync(t *testing.T) {
	for _, mode := range []string{"apply", "dry run", "missing list", "failed write", "no drift", "empty", "passwordless"} {
		t.Run(mode, func(t *testing.T) {
			var calls []string
			password := "pw"
			if mode == "passwordless" {
				password = ""
			}
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				call := r.Method + " " + r.RequestURI
				calls = append(calls, call)
				body, _ := io.ReadAll(r.Body)
				if call == "POST /api/auth" {
					if string(body) != fmt.Sprintf(`{"password":%q}`, password) {
						t.Error("incorrect login body")
					}
					if password == "" {
						fmt.Fprint(w, `{"session":{"valid":true,"sid":null}}`)
					} else {
						fmt.Fprint(w, `{"session":{"valid":true,"sid":"session"}}`)
					}
					return
				}
				sid := r.Header.Get("X-FTL-SID")
				if (password != "" && sid != "session") || (password == "" && sid != "") {
					t.Error("incorrect session header")
				}
				switch call {
				case "GET /api/config/dns%2Fhosts":
					fmt.Fprint(w, `{"config":{"dns":{"hosts":["192.0.2.1 old"]}}}`)
				case "GET /api/config/dns%2FcnameRecords":
					if mode == "missing list" {
						fmt.Fprint(w, `{}`)
						return
					}
					fmt.Fprint(w, `{"config":{"dns":{"cnameRecords":["alias,old"]}}}`)
				case "PATCH /api/config":
					want := `["alias,new"]`
					if mode == "empty" {
						want = "[]"
					}
					if string(body) != fmt.Sprintf(`{"config":{"dns":{"cnameRecords":%s}}}`, want) {
						t.Errorf("unexpected PATCH %s", body)
					}
					w.WriteHeader(204)
				default:
					if mode == "failed write" && r.Method == "PUT" {
						w.WriteHeader(403)
						return
					}
					w.WriteHeader(204)
				}
			}))
			defer server.Close()
			p := newAPI(server.URL)
			p.client.Transport = server.Client().Transport
			desired := records{"hosts": {"192.0.2.2 new": true}, "cnameRecords": {"alias,new": true}}
			if mode == "no drift" || mode == "passwordless" {
				desired = records{"hosts": {"192.0.2.1 old": true}, "cnameRecords": {"alias,old": true}}
			}
			if mode == "empty" {
				desired = records{"hosts": {}, "cnameRecords": {}}
			}
			err := syncDNS(p, password, desired, mode == "dry run")
			if (err != nil) != (mode == "missing list" || mode == "failed write") {
				t.Fatalf("unexpected result: %v", err)
			}
			want := []string{"POST /api/auth", "GET /api/config/dns%2Fhosts", "GET /api/config/dns%2FcnameRecords"}
			if mode == "apply" || mode == "failed write" {
				want = append(want, "PUT /api/config/dns%2Fhosts/192.0.2.2%20new")
			}
			if mode == "apply" || mode == "empty" {
				want = append(want, "DELETE /api/config/dns%2Fhosts/192.0.2.1%20old", "PATCH /api/config")
			}
			if password != "" {
				want = append(want, "DELETE /api/auth")
			}
			if !slices.Equal(calls, want) {
				t.Errorf("got %v, want %v", calls, want)
			}
		})
	}
}

func TestRequireHTTPS(t *testing.T) {
	err := syncDNS(newAPI("http://localhost"), "secret", nil, true)
	if err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatal(err)
	}
}

func Example_syncList() {
	hosts := recordSet{"192.0.2.1 web": true}
	syncList(nil, "hosts", hosts, hosts, true)
	syncList(nil, "cnameRecords", recordSet{}, recordSet{}, true)
	// Output:
	// dns/hosts: 1 in Pi-hole, 1 desired, no changes needed
	// dns/cnameRecords: 0 in Pi-hole, 0 desired, no changes needed
}
