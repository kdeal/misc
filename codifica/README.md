# Codifica

A Go service scaffold for an HTML website, a forward HTTP proxy with a separate
admin listener, and reverse proxies for services such as GitHub, OpenAI, npm,
and Cargo. The website, forward proxy, and ChatGPT subscription proxy have
separate binaries; other service-specific reverse proxies are planned. The forward
proxy runs on Linux inside Kubernetes.

## Run

```sh
go run ./cmd/web
```

The website listens on `127.0.0.1:8080`, configured in `cmd/web/main.go`.
Routes: `/` (HTML) and `/healthz` (liveness). SIGINT/SIGTERM trigger graceful
shutdown with a ten-second deadline.

## Forward proxy

Run the forward proxy inside Kubernetes with a dedicated service account
that can create TokenReviews and list and watch `ForwardProxy` resources across
all namespaces. The proxy verifies a client service account
token on every HTTP request and HTTPS CONNECT handshake. Clients send
`Proxy-Authorization: Bearer <token>` with a token projected for the
`codifica-forwardproxy` audience. The main proxy requires authentication
even on loopback. The admin listener
serves unauthenticated health checks and metrics. Keep both listeners private.

Applications that use `HTTP_PROXY` and `HTTPS_PROXY` can point both at
`http://127.0.0.1:8081` with the [sidecar](internal/forwardproxy/README.md#client-setup)
in the same pod. It adds the projected token on the hop to Codifica.

```sh
kubectl apply -f crds/forwardproxies.yaml
go run ./cmd/forwardproxy -listen :8081 -admin-listen :8082 -public-only
```

Create one `ForwardProxy` per client service account in its own namespace.
An account without a policy has no access. For example, this resource allows
`devenv/builder` to connect only to `example.com` on port 443.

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
      ports: [443]
```

`mode` defaults to `block`. Set `mode: evaluate` to log allow-list misses
and let those requests proceed for this account. Authentication and
`-public-only` still apply.

See the [proxy setup guide](internal/forwardproxy/README.md) for RBAC,
token projection, client examples and policy updates.

## ChatGPT subscription sign-in

```sh
go run ./cmd/openaiproxy login   # Open the printed browser URL
go run ./cmd/openaiproxy serve   # Local Responses API on 127.0.0.1:8083
```

The subscription proxy supports Linux only and uses direct ChatGPT subscription
OAuth for OpenAI's Responses API. Credentials are stored privately
in `$XDG_CONFIG_HOME/codifica/auth.json` (default `~/.config/codifica/auth.json`)
and refreshed automatically. This listener has no
client authentication: keep it private. See the [subscription proxy guide](internal/chatgpt/README.md)
for a sample model request, authentication details, pasted-URL login, and limitations.

## Layout

```text
cmd/web/               Website executable; composition, signals, and startup
cmd/forwardproxy/      Forward proxy and private admin executable
cmd/forwardproxy-sidecar/  Loopback proxy for Kubernetes clients
cmd/openaiproxy/       ChatGPT subscription login and local Responses proxy
internal/chatgpt/     OAuth credentials, refresh, and Responses forwarding
internal/httpserver/   Shared server defaults and multi-listener lifecycle
internal/web/          HTML routes and embedded templates
internal/forwardproxy/ HTTP forwarding, CONNECT tunnels, and admin health handler
internal/serviceproxy/ Planned upstream-specific reverse proxies
```

Handlers do not open ports. Each binary constructs its handlers and servers
directly in its `cmd/` entry point and passes its servers to `httpserver.Run`.
The forward proxy and its admin API should use
separate listeners within the same forward-proxy binary, sharing proxy state.
Servers start independently using `ListenAndServe`. A server failure shuts down
the other servers rather than leaving a partially running service.

Add separate commands such as `cmd/githubproxy`, `cmd/npmproxy`, and
`cmd/cargoproxy` as those services are implemented. These entry points are not
created yet. Build each independently, for example:

```sh
go build -o bin/web ./cmd/web
```

Introduce shared domain packages only when real behavior needs them, not a
generic framework up front.
Listener TLS and upstream routing are not yet implemented. Both forward proxy listeners use a 10-second header timeout
and a 90-second idle timeout.

## Check

Run the same formatting, vet, and race-enabled tests as Buildkite CI:

```sh
just ci
```

CI uses the shared development image and runs when `codifica/` or the Buildkite
pipeline changes. Go 1.26.5 or newer and `just` are required.
