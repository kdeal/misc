# Codifica

A Go service scaffold for an HTML website, a forward HTTP proxy with a separate
admin listener, and reverse proxies for services such as GitHub, OpenAI, npm,
and Cargo. The website, forward proxy, and ChatGPT subscription proxy have
separate binaries; other service-specific reverse proxies are planned. The forward
proxy runs on Linux and uses inotify through `golang.org/x/sys/unix`.

## Run

```sh
go run ./cmd/web
```

The website listens on `127.0.0.1:8080`, configured in `cmd/web/main.go`.
Routes: `/` (HTML) and `/healthz` (liveness). SIGINT/SIGTERM trigger graceful
shutdown with a ten-second deadline.

Run the forward proxy separately:

```sh
go run ./cmd/forwardproxy
curl --proxy http://127.0.0.1:8081 http://example.com
curl --proxy http://127.0.0.1:8081 https://example.com
curl http://127.0.0.1:8082/healthz
```

The proxy defaults to `-listen 127.0.0.1:8081` and `-admin-listen 127.0.0.1:8082`. It forwards HTTP and
supports HTTPS CONNECT tunnels. Only hostname destinations are allowed; literal
IP addresses are rejected. Hostnames resolving to private or loopback addresses
are allowed by default. Use `-public-only` to block these at dial time. Keep both listeners private. Shutdown
closes active tunnels as well as ordinary HTTP connections.

To require Basic authentication for HTTP and CONNECT, put one `username:password`
pair per line in a private file and start the proxy with `-auth-file /path/to/credentials`.
This flag is required unless the proxy binds to a literal loopback IP. The admin health
check stays unauthenticated. See the [setup and curl examples](internal/forwardproxy/README.md#authentication).

To restrict destinations, pass `-allow-list ./allowed-hosts.json`. List
each username once. Each domain requires exactly one
field, either `ports` with an array of port numbers or `all` set to `true`.
Combining both fields is invalid.

```json
{
  "alice": {
    "example.com": {"ports": [80, 443]}
  },
  "bob": {
    "example.com": {"ports": [443]},
    "api.example.com": {"all": true}
  }
}
```

For local testing without `-auth-file`, bind to a literal loopback IP and use
`{"anonymous": {"example.com": {"ports": [443]}}}`. With `-auth-file`, missing
or invalid credentials always receive 407. In either mode, `{}` denies all destinations.
HTTP and CONNECT requests without a matching rule receive 403. Add `-evaluate`
to log misses without blocking them. Invalid JSON or rules prevent startup.
The proxy watches configured access files for changes. A failed reload keeps
the last valid rules. Use `-watch=false` for startup-only loading.
Without the allow-list flag, all valid hostnames remain allowed. See the
[forward proxy documentation](internal/forwardproxy/README.md) for file syntax.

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
Listener TLS, fine-grained access control, and upstream
routing are not yet implemented. Both forward proxy listeners use a 10-second header timeout
and a 90-second idle timeout.

## Check

Run the same formatting, vet, and race-enabled tests as Buildkite CI:

```sh
just ci
```

CI uses the shared development image and runs when `codifica/` or the Buildkite
pipeline changes. Go 1.26.5 or newer and `just` are required.
