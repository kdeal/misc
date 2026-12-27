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

Use `-listen :8081 -admin-listen :8082 -auth-file /auth/users -public-only` on a
protected network. Defaults are `127.0.0.1:8081` and `127.0.0.1:8082`. Only a
literal loopback proxy address can omit `-auth-file`. Restrict admin access
separately. Both servers limit header reads to 10 seconds and idle keep-alive
connections to 90 seconds. These limits do not cap a CONNECT tunnel's lifetime.

`-public-only` checks each resolved address immediately before connecting for
HTTP and CONNECT. It blocks loopback, private, link-local, shared, multicast
and selected special-use networks including IPv4-mapped equivalents, even
under `-evaluate`. Use an enforcing allow list and network egress policy as
well. This check cannot identify internal services using public IP space.

## Authentication

Pass `-auth-file` to require Basic authentication on the forward proxy. Store one
plaintext `username:password` pair per line in a private file outside the repository
(mode `0600`). For example, a file for two users could contain

```text
alice:replace-with-alices-password
bob:replace-with-bobs-password
```

Usernames are case-sensitive and must be unique. The first colon separates the
username from the password. Both fields must contain a non-whitespace character.
Spaces are significant and control characters are invalid. An unreadable or
empty file, a blank or invalid line, or a duplicate username prevents startup.
The proxy watches both access files by default.

```sh
go run ./cmd/forwardproxy -auth-file "$HOME/.config/codifica/proxy-credentials"
```

For a user named `alice`, run these commands in another terminal. curl prompts
for the proxy password.

```sh
curl --proxy http://127.0.0.1:8081 --proxy-user alice http://example.com
curl --proxy http://127.0.0.1:8081 --proxy-user alice https://example.com
```

HTTP and CONNECT requests with missing or invalid `Proxy-Authorization` receive
`407 Proxy Authentication Required` before destination checks, even with
`-evaluate`. The proxy strips proxy credentials and preserves the destination's
`Authorization` header. Without `-auth-file`, authentication is disabled.
The separate admin listener serves `GET /healthz` without credentials.

The listeners have no TLS. Basic credentials travel unencrypted to the proxy,
even when CONNECT establishes an HTTPS tunnel. Use only a trusted connection.

## Monitoring

Keep the admin port private. Its unauthenticated `GET /metrics` endpoint exposes
Prometheus text format. `codifica_proxy_requests_total` counts proxy requests,
including authentication failures. `codifica_proxy_auth_failures_total` and
`codifica_proxy_reload_failures_total` count rejected credentials and failed
reloads. `codifica_proxy_active_tunnels` counts currently tracked CONNECT tunnels.

`codifica_proxy_user_requests_total{user="alice"}` counts authenticated requests
before destination checks. Usernames must be valid UTF-8. Counters survive
password rotation and disappear when the username is removed. Only configured
usernames are labels. Use structured logs for per-user destination usage. They
record the verified username, destination host and port, method and client for
valid destinations. Authentication failures log the client address only.
Protect access to these logs and metrics.

## Rotating credentials and destinations

Both access files must be regular files. Symlinks to regular files are
supported. The Linux command uses inotify to watch ordinary symlinks and
their targets. It rebuilds the watches before each reload, including after
a queue overflow, so switching a link also changes which target it tracks.
A lost watch or a failure to reestablish coverage stops the proxy for restart.

A write, replacement, removal or Kubernetes `..data` swap triggers a reload
after 100 ms of quiet. Continuous edits can delay it for up to one second
from the first event. Replace files by atomic rename to avoid partial reads.
There is no periodic read. Use `-watch=false` for startup-only loading.

Mount directories without `subPath`. The watcher tracks the projection root
even for nested keys. Allow time for Kubernetes to project each volume.
Separate volumes may update at different times. For related changes, project
both keys from one Secret in one volume. If a generation changes during the
read, the swap event triggers another reload.

Each request uses one snapshot. A read or validation failure logs an error
and keeps both previous files in effect, including previous passwords, until
another change succeeds. An empty allow list is valid and denies all
destinations in enforcement mode. Existing tunnels are unaffected. Library callers use `NewWithFiles(Files{Auth: path,
AllowList: list})` and call `Reload()` to refresh the policy.

## Destination allow list

Use both files to restrict HTTP and CONNECT destinations per user.

```sh
go run ./cmd/forwardproxy -auth-file /auth/users -allow-list ./allowed-hosts.json
```

The top-level JSON keys are usernames. Each user has a map of
domains to port rules. In this example both users can reach `example.com` on
port 443. Only `alice` can reach it on port 80. Only `bob` can reach
`api.example.com`, on any port.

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

- Each domain requires exactly one field. Use `{"ports": [443]}` for selected
  ports or `{"all": true}` for every port. Combining `all` and `ports` is invalid,
  even if the list is empty. Unknown fields and `"all": false` are invalid.
- Ports must be integers from 1 to 65535. An empty `ports` array allows no
  ports. HTTP defaults to port 80. CONNECT requires
  an explicit port. Request ports match numerically, including leading zeros.
- Domain matching ignores case and a trailing dot. List subdomains separately.
  URLs, wildcard domains and IP literals are invalid. Two distinct keys such
  as `example.com` and `EXAMPLE.COM.` cannot identify the same domain for one user.
- Usernames match exactly, including case and spaces. A missing user or
  an empty domain map grants no access. Rules for absent accounts are inactive, so you
  can revoke credentials independently of allow-list updates. Remove stale
  rules before reusing a username.

For local testing, you can omit `-auth-file` only when listening on a literal
loopback IP such as `127.0.0.1` or `::1`. All requests then use the `anonymous`
entry, regardless of any proxy credentials sent by the client.

```json
{
  "anonymous": {
    "example.com": {"ports": [80, 443]}
  }
}
```

If the allow list omits `anonymous`, enforcement blocks all such requests.
With `-auth-file`, missing or invalid credentials always receive 407. The
proxy never falls back to anonymous access after an authentication failure.

Use `{}` to deny all destinations in either mode. Missing permissions yield
403 in enforcement mode. Omitting `-allow-list` allows all valid hostnames.
Go matches the `ports` and `all` field names case-insensitively. For repeated
JSON keys, the last value replaces the earlier value, including any nested
rules. Every value must decode to its expected type. An unreadable file,
empty file, comments or `null` prevent startup. A failed reload leaves the
last valid policy in effect.

When upgrading, convert line-based rules to JSON. In Kubernetes, keep
`username:password` lines in the Secret. Update the proxy image and the
ConfigMap together. Set `allowed-hosts: '{}'` in the ConfigMap to start
with no access.

Hostname validation runs before allow-list evaluation. Invalid hostnames and IP
literals are rejected without producing allow-list miss logs.
Every allow-list miss for a valid hostname is logged at warning level with the username, destination hostname,
port, request method, client address, and evaluation mode, whether or not it is blocked.
To evaluate a list without enforcing it, run:

```sh
go run ./cmd/forwardproxy -auth-file /auth/users -allow-list ./allowed-hosts.json -evaluate
```

`-evaluate` requires `-allow-list`. It allows unlisted hostnames through but still
rejects IP literals and invalid hostnames. File validation still applies.
