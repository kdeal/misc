# Forward proxy

`New` constructs shared proxy state. `Handler` forwards absolute HTTP URLs and
supports HTTPS through HTTP/1 CONNECT tunnels. `AdminHandler` serves liveness
(`/healthz`), policy readiness (`/readyz`) and metrics on a separate listener.
Call `Close` during shutdown to stop the watch, cancel outbound requests
and close tunnels. `http.Server.Shutdown` leaves hijacked connections open.

Only hostname destinations are allowed. Literal IPv4 and IPv6 addresses are
rejected with 403. CONNECT requires an explicit port. An allowed hostname can resolve
to loopback or private IPs unless you set `-public-only`. Outbound connections
ignore environment proxy settings.
Keep both listeners private. HTTP upgrades are unsupported. Use CONNECT for tunnels.

## Shared deployments

Install the [ForwardProxy CRD](../../crds/forwardproxies.yaml) once per
cluster. From the `codifica` directory, run `kubectl apply -f crds/forwardproxies.yaml`.
Use a ClusterRoleBinding to grant the proxy's dedicated service account
a ClusterRole with these two rules.

```yaml
rules:
- apiGroups: ["authentication.k8s.io"]
  resources: ["tokenreviews"]
  verbs: ["create"]
- apiGroups: ["kyledeal.com"]
  resources: ["forwardproxies"]
  verbs: ["list", "watch"]
```

Restrict writes to trusted policy administrators in each application namespace.
Anyone who can create or change `ForwardProxy` resources can grant proxy
access to service accounts in that namespace. Clients need no permissions
on the CRD.

Allow the proxy to reach the Kubernetes API over HTTPS. Check whether your
network policy applies before or after Service address translation. Keep
access to the admin listener restricted to probes and monitoring.

```sh
forwardproxy -listen :8081 -admin-listen :8082 -public-only \
  -token-audience codifica-forwardproxy
```

Defaults are `127.0.0.1:8081` and `127.0.0.1:8082`. Both servers limit
header reads to 10 seconds and idle keep-alive connections to 90 seconds.
These limits do not cap a CONNECT tunnel's lifetime.

`-public-only` checks each resolved address immediately before connecting for
HTTP and CONNECT. It blocks loopback, private, link-local, shared, multicast
and selected special-use networks including IPv4-mapped equivalents.
Keep network egress restrictions in place as well. This check cannot identify internal services using public IP space.

## Authentication

Service account authentication is mandatory on the main proxy listener, even
on loopback. Remove the old `-auth-file` flag and credentials Secret mount.
Basic authentication and anonymous access are unsupported.

The proxy uses `KUBERNETES_SERVICE_HOST`, `KUBERNETES_SERVICE_PORT` and the
standard service account mount at `/var/run/secrets/kubernetes.io/serviceaccount`.
It verifies the API server using `ca.crt` and rereads its own `token` on every
API call to pick up rotation. This reviewer token is for the Kubernetes API.
Client tokens must have a separate audience matching `-token-audience`
(default `codifica-forwardproxy`). Choose a dedicated audience for each trust boundary.

### Client setup

For clients that use standard proxy environment variables, add the sidecar
to the application pod. Project a short-lived token only into the sidecar.
Clients need no TokenReview permissions. This Pod spec fragment uses the
`builder` service account in `devenv`. Keep your application's image and
pin the [sidecar image](../../CONTAINER.md) by digest for deployment.

```yaml
serviceAccountName: builder
automountServiceAccountToken: false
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
  env:
  - name: HTTP_PROXY
    value: http://127.0.0.1:8081
  - name: HTTPS_PROXY
    value: http://127.0.0.1:8081
- name: codifica-sidecar
  image: ghcr.io/kdeal/codifica-forwardproxy:latest
  command: ["/forwardproxy-sidecar"]
  readinessProbe:
    exec:
      command: ["/forwardproxy-sidecar", "-check"]
  volumeMounts:
  - name: codifica-token
    mountPath: /var/run/codifica
    readOnly: true
```

Every container in the pod can use the unauthenticated loopback listener
with the pod's identity. Avoid host networking and keep the listener private.
Restrict pod egress to cluster DNS and Codifica to prevent direct connections.

The sidecar rereads the file for each HTTP request and CONNECT handshake.
It replaces any client proxy credentials and forwards only through
`codifica.codifica.svc:8081` by default. A missing token returns 503 and a
rejected token returns 502. Codifica still enforces the `ForwardProxy` policy.

The hop to Codifica uses plain HTTP. Even for HTTPS destinations the proxy
header travels before the CONNECT tunnel starts. Use a trusted private
transport and never send the default Kubernetes API token to Codifica.

### Direct clients

To connect directly to Codifica, mount the projected token above in the
client container and omit the sidecar and loopback proxy settings.
Send exactly one `Proxy-Authorization: Bearer <token>` header for HTTP and
for the CONNECT handshake. Reread the token after kubelet rotates it. Use a
client that supports custom proxy headers. For example, curl can take the
header on stdin to keep the token out of process arguments.

```sh
printf 'Proxy-Authorization: Bearer %s\n' "$(cat /var/run/codifica/token)" | \
  curl --proxy http://codifica.codifica.svc:8081 --proxy-header @- https://example.com/
```

### Verification and failures

Each HTTP request or CONNECT handshake performs a fresh
`authentication.k8s.io/v1` TokenReview with a five-second timeout. Codifica
requires a positive review, the requested audience in the response and a
canonical `system:serviceaccount:<namespace>:<name>` identity. Only the
reviewed identity selects rules. The proxy strips proxy credentials before
forwarding and preserves the origin's `Authorization` header.

Missing or rejected credentials return 407 with a Bearer challenge.
Review transport and API failures return 503. A denied
destination returns 403. Established CONNECT tunnels are not reauthenticated.
The admin endpoints require no token.

## Monitoring

Keep the admin port private. Its unauthenticated `GET /metrics` endpoint exposes
Prometheus text format. `codifica_proxy_requests_total` counts proxy requests,
including authentication failures. `codifica_proxy_auth_failures_total` and
`codifica_proxy_reload_failures_total` count rejected credentials and policy
sync or validation failures. `codifica_proxy_active_tunnels` counts currently tracked CONNECT tunnels.

`codifica_proxy_user_requests_total{user="system:serviceaccount:devenv:builder"}`
counts verified requests before destination checks. Only identities configured
in the allow list get per-account metrics. Their counters survive allow-list
reloads and token rotation, and disappear when an identity is removed. Logs
include the reviewed identity and requested destination. Keep logs and
metrics private.

When a policy list or watch fails, the warning includes the retry delay
(`retry_in`) and the Kubernetes Status reason and message when available.
Local retries start at one second and double up to 30 seconds. A longer
`Retry-After` header (seconds or HTTP date) or Kubernetes
`details.retryAfterSeconds` extends that wait. TokenReview response bodies
stay out of the logs.

## ForwardProxy policies

Create one resource per client service account in the application's namespace.
The proxy matches `metadata.namespace` and `spec.serviceAccount` to the
identity returned by TokenReview. A service account with the same name in
another namespace needs its own resource. The resource name can differ
from the service account name.

```yaml
apiVersion: kyledeal.com/v1alpha1
kind: ForwardProxy
metadata:
  name: builder
  namespace: devenv
spec:
  serviceAccount: builder
  mode: block
  allowList:
    example.com:
      ports: [80, 443]
    api.example.com:
      all: true
```

`spec.mode` controls what happens when a valid hostname or port is missing
from this account's allow list. Both modes log misses with the mode,
service account, destination and port.

- `block` (default) returns 403 for misses. An empty `allowList: {}` blocks
  every destination.
- `evaluate` lets misses proceed. Use this mode to discover destinations
  before enforcing a policy. With `allowList: {}`, every valid destination
  is a miss. Authentication, hostname validation and `-public-only`
  restrictions still apply.

The allow list is required and validated in both modes.

- Each hostname needs exactly one of `ports` or `all: true`. Ports must be
  integers from 1 to 65535. An empty array grants no ports. HTTP defaults
  to port 80. CONNECT requires a port. Ports match numerically.
- Matching ignores case and a trailing dot. List subdomains separately.
  Wildcards, URLs, IP literals and duplicate normalized hostnames invalidate
  the account's allow list.
- No resource, an invalid policy or multiple
  active resources for the same identity deny that account all destinations.
  Remove stale grants before reusing a service account name.

The proxy lists resources across all namespaces and starts a watch from
the returned resource version. Edits, reassignment and deletion affect new
requests without a restart. Existing tunnels continue. During initial sync or after losing the
watch, `/readyz` and authenticated proxy requests return 503 until the proxy
reconnects and synchronizes. An empty, synchronized list is ready and
denies access with 403. Use `/healthz` for liveness.

When migrating, install the CRD, ClusterRole and ClusterRoleBinding first. For each old
JSON entry, place the account's namespace in `metadata.namespace`, its name
in `spec.serviceAccount` and its domain map in `spec.allowList`. Remove the
file mount and `-allow-list` flag **in the same rollout as the new image**.
The old binary permits unrestricted destinations when started without an
allow list. Remove `-watch` and `-evaluate`. The proxy always watches for
changes. Select evaluation per account using `spec.mode`.
