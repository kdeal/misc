# Forward proxy

`New` constructs shared proxy state. `Handler` forwards absolute HTTP URLs and
supports HTTPS through HTTP/1 CONNECT tunnels; `AdminHandler` serves `GET /healthz`
on a separate listener. Call `Close` during shutdown to cancel outbound requests
and close tunnels: `http.Server.Shutdown` does not close hijacked connections.

Only hostname destinations are allowed; literal IPv4 and IPv6 addresses are
rejected with 403. CONNECT requires an explicit port. Hostnames resolving to
loopback or private IPs are allowed by default. Outbound connections ignore environment proxy settings.
Keep both listeners private. HTTP upgrades are unsupported. Use CONNECT for tunnels.

## Shared deployments

Run Codifica inside the cluster. Use a dedicated proxy service account and
a ClusterRoleBinding to a ClusterRole with only the following rule.

```yaml
rules:
- apiGroups: ["authentication.k8s.io"]
  resources: ["tokenreviews"]
  verbs: ["create"]
```

Allow the proxy to reach the Kubernetes API over HTTPS. Check whether your
network policy applies before or after Service address translation. Keep
access to the admin listener restricted to probes and monitoring.

```sh
forwardproxy -listen :8081 -admin-listen :8082 -public-only \
  -token-audience codifica-forwardproxy -allow-list /etc/codifica/config/allowed-hosts
```

Defaults are `127.0.0.1:8081` and `127.0.0.1:8082`. Both servers limit
header reads to 10 seconds and idle keep-alive connections to 90 seconds.
These limits do not cap a CONNECT tunnel's lifetime.

`-public-only` checks each resolved address immediately before connecting for
HTTP and CONNECT. It blocks loopback, private, link-local, shared, multicast
and selected special-use networks including IPv4-mapped equivalents, even
under `-evaluate`. Use an enforcing allow list and network egress policy as
well. This check cannot identify internal services using public IP space.

## Authentication

Service account authentication is mandatory on every proxy listener, even
on loopback. Remove the old `-auth-file` flag and credentials Secret mount.
Basic authentication and anonymous access are unsupported.

The proxy uses `KUBERNETES_SERVICE_HOST`, `KUBERNETES_SERVICE_PORT` and the
standard service account mount at `/var/run/secrets/kubernetes.io/serviceaccount`.
It verifies the API server using `ca.crt` and rereads its own `token` on every
review to pick up rotation. This reviewer token is for the Kubernetes API.
Client tokens must have a separate audience matching `-token-audience`
(default `codifica-forwardproxy`). Choose a dedicated audience for each trust boundary.

### Client setup

Project a short-lived token into the client pod. Clients need no TokenReview
permissions. This example uses the `builder` service account in the client's
namespace. Add the volume and mount to the existing Pod spec.

```yaml
serviceAccountName: builder
volumes:
- name: codifica-token
  projected:
    sources:
    - serviceAccountToken:
        audience: codifica-forwardproxy
        expirationSeconds: 3600
        path: token
containers:
- name: client
  volumeMounts:
  - name: codifica-token
    mountPath: /var/run/codifica
    readOnly: true
```

Send exactly one `Proxy-Authorization: Bearer <token>` header for HTTP and
for the CONNECT handshake. Reread the token after kubelet rotates it. Use a
client that supports custom proxy headers. For example, curl can take the
header on stdin to keep the token out of process arguments.

```sh
printf 'Proxy-Authorization: Bearer %s\n' "$(cat /var/run/codifica/token)" | \
  curl --proxy http://codifica.codifica.svc:8081 --proxy-header @- https://example.com/
```

The proxy listener itself has no TLS. Even with HTTPS destinations the proxy
header travels before the CONNECT tunnel starts. Protect the client-to-proxy
hop with a trusted private transport. Never send the default Kubernetes API
token to the proxy.

### Verification and failures

Each HTTP request or CONNECT handshake performs a fresh
`authentication.k8s.io/v1` TokenReview with a five-second timeout. Codifica
requires a positive review, the requested audience in the response and a
canonical `system:serviceaccount:<namespace>:<name>` identity. Only the
reviewed identity selects rules. The proxy strips proxy credentials before
forwarding and preserves the origin's `Authorization` header.

Missing or rejected credentials return 407 with a Bearer challenge, even in
evaluation mode. Review transport and API failures return 503. A denied
destination returns 403. Established CONNECT tunnels are not reauthenticated.
The admin endpoints require no token.

## Monitoring

Keep the admin port private. Its unauthenticated `GET /metrics` endpoint exposes
Prometheus text format. `codifica_proxy_requests_total` counts proxy requests,
including authentication failures. `codifica_proxy_auth_failures_total` and
`codifica_proxy_reload_failures_total` count rejected credentials and failed
reloads. `codifica_proxy_active_tunnels` counts currently tracked CONNECT tunnels.

`codifica_proxy_user_requests_total{user="system:serviceaccount:devenv:builder"}`
counts verified requests before destination checks. Only identities configured
in the allow list get per-account metrics. Their counters survive allow-list
reloads and token rotation, and disappear when an identity is removed. Logs
include the reviewed identity and requested destination. Keep logs and
metrics private.

## Reloading destinations

The allow list must be a regular file or a symlink to one. The Linux
command uses inotify to watch symlinks and their targets. It rebuilds
watches before each reload and after queue overflow. Losing watch coverage
stops the proxy for restart.

A write, replacement, removal or Kubernetes `..data` swap triggers a reload
after 100 ms of quiet. Continuous edits can delay it for up to one second
from the first event. Replace files by atomic rename to avoid partial reads.
There is no periodic read. Use `-watch=false` for startup-only loading.

Mount directories without `subPath`. The watcher tracks the projection root
even for nested keys. Allow time for Kubernetes to project each volume.
Each request uses one policy snapshot. A failed update keeps the previous
rules until a valid update arrives. Existing tunnels are unaffected.
`-watch=false` has no effect on reviewer token rotation.

## Destination allow list

Use the exact Kubernetes username returned by TokenReview. For example,
two accounts named `builder` in different namespaces can have different access.

```json
{
  "system:serviceaccount:devenv:builder": {
    "example.com": {"ports": [80, 443]}
  },
  "system:serviceaccount:ci:builder": {
    "example.com": {"ports": [443]},
    "api.example.com": {"all": true}
  }
}
```

- Each domain requires exactly one field. Use `{"ports": [443]}` for selected
  ports or `{"all": true}` for every port. Combining `all` and `ports` is invalid,
  even if the list is empty. Unknown fields and `"all": false` are invalid.
- Ports must be integers from 1 to 65535. An empty `ports` array allows no
  ports. HTTP defaults to port 80. CONNECT requires
  an explicit port. Request ports match numerically, including leading zeros.
- Domain matching ignores case and a trailing dot. List subdomains separately.
  URLs, wildcard domains and IP literals are invalid. Two distinct keys such
  as `example.com` and `EXAMPLE.COM.` cannot identify the same domain for one user.
- An omitted service account or an empty domain map grants no access.
  Rules follow the namespace and name. Remove stale rules before reusing
  a service account name.

Use `{}` to deny all destinations in enforcement mode. Missing permissions
yield 403. Omitting `-allow-list` allows all valid hostnames.
Go matches the `ports` and `all` field names case-insensitively. For repeated
JSON keys, the last value replaces the earlier value, including any nested
rules. Every value must decode to its expected type. An unreadable file,
empty file, comments or `null` prevent startup. A failed reload leaves the
last valid policy in effect.

When upgrading, convert the old destination file to JSON. Set the ConfigMap
entry to `allowed-hosts: '{}'` to start with no access.

Hostname validation runs before allow-list evaluation. Invalid hostnames and IP
literals are rejected without producing allow-list miss logs.
Every allow-list miss for a valid hostname is logged at warning level with the username, destination hostname,
port, request method, client address, and evaluation mode, whether or not it is blocked.
To evaluate a list without enforcing it, run:

```sh
forwardproxy -allow-list ./allowed-hosts.json -evaluate
```

`-evaluate` requires `-allow-list`. It allows unlisted hostnames through but still
rejects IP literals and invalid hostnames. File validation still applies.
