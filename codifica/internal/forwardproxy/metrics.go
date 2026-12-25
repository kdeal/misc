package forwardproxy

import (
	"fmt"
	"net/http"
	"strings"
)

var escapeLabel = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

// Only configured users become labels. Request destinations and unverified
// identities must never create time series.
func (p *Proxy) serveMetrics(w http.ResponseWriter, _ *http.Request) {
	p.mu.Lock()
	active := len(p.tunnels)
	p.mu.Unlock()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	fmt.Fprintf(w, `# TYPE codifica_proxy_requests_total counter
codifica_proxy_requests_total %d
# TYPE codifica_proxy_auth_failures_total counter
codifica_proxy_auth_failures_total %d
# TYPE codifica_proxy_reload_failures_total counter
codifica_proxy_reload_failures_total %d
# TYPE codifica_proxy_active_tunnels gauge
codifica_proxy_active_tunnels %d
# TYPE codifica_proxy_user_requests_total counter
`, p.requests.Load(), p.authFailures.Load(), p.reloadFailures.Load(), active)
	for user, account := range p.policy.Load().users {
		fmt.Fprintf(w, "codifica_proxy_user_requests_total{user=\"%s\"} %d\n", escapeLabel.Replace(user), account.requests.Load())
	}
}
