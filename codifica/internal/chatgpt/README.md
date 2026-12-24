# ChatGPT subscription proxy

This is a Linux-only, single-user, local Responses API proxy, separate from the
website and forward proxy. It uses direct ChatGPT subscription OAuth credentials,
not a manually supplied OpenAI API key. It requests the `chatgpt.tokens.use.direct`
entitlement; eligibility, available models, rate limits, and billing rules are
determined by OpenAI. Signing in does not guarantee access to every model or
entitlement.

## Sign in and make a request

```sh
go run ./cmd/openaiproxy login
# Open the printed URL in a browser. The command waits for the callback.
go run ./cmd/openaiproxy serve
```

With the serving process running:

```sh
curl -N http://127.0.0.1:8083/v1/responses \
  -H 'Content-Type: application/json' \
  -d '{"model":"gpt-5.1","instructions":"Be concise.","input":"Say hello.","stream":true}'
```

Choose a model available to your account. The proxy sends the JSON body unchanged
to the Responses API. Set `stream: true` for SSE, or omit it/set it to false for
JSON. It does not translate Chat Completions or buffer SSE into a non-streaming
response. Unsupported parameters are left for the upstream to reject.

Both commands accept `-credentials /private/path/auth.json`. Credentials default
to `$XDG_CONFIG_HOME/codifica/auth.json`, or `~/.config/codifica/auth.json` when
`XDG_CONFIG_HOME` is unset, not Pi's file. Existing `~/.codifica/auth.json` files
are not migrated automatically; move the file after stopping all proxy processes
or select it explicitly with `-credentials`. An explicit path does not require
`HOME` or `XDG_CONFIG_HOME` to be set.

The existing `providers.openai` credential entry remains compatible. Access
tokens, refresh tokens, issued client IDs, scopes, expiry, and a stable random host
ID are stored there. This file is owned by Codifica, not a shared credential
registry. Do not add unrelated provider data or custom fields: unknown fields are
not preserved when the file is rewritten.
File replacement uses mode `0600`, syncs the new file, atomically renames it, then
syncs the enclosing directory before reporting success; new directories use mode
`0700`. A failed save stops token use and leaves the manager's pending save
available for retry. Before loading existing credentials, the next process syncs
the directory to confirm any replacement left by a previous writer. There is no recursive durability syncing of newly created
parent directories.

Existing credential and lock files must be regular files owned by the running
user with no group/other access; checks use the opened file descriptor before
credentials are decoded. The immediate enclosing directory must belong to that
user and must not be group/other writable. Final credential and lock symlinks are
not followed. For an imported store, fix ownership if needed and use
`chmod 600 /path/auth.json` and `chmod go-w /path`.

Use a trusted, private config path without `..` components. The command rejects
parent traversal because cleaning a path across a symlink can select another
store. It keeps the locked directory open for loading and saving, even if a
directory symlink is redirected. Keep ancestor directories trusted, and do not use hard-linked
credential aliases or choose another credential store's `.lock` sidecar as a
credential filename.

Login and serving commands acquire an exclusive OS advisory lock **before
loading** the store and hold it for their entire lifetime. A second command using
that file fails rather than overwriting a stale snapshot. Stop serving before
logging in again; do not modify credentials with tools that ignore the lock.

The `<credentials>.lock` sidecar is intentionally retained. Do not remove it while
a command is running: the OS releases the lock automatically on exit, including
crashes. The command and credential locking implementation are built for Linux
only; no cross-platform fallback is provided. To sign out, stop the process and
remove the credential JSON file; this does not revoke tokens at OpenAI.

Browser login binds `127.0.0.1:1455` for at most ten minutes. If the port is busy,
or the browser is on another machine, use `login -paste`: open the printed URL
and paste the **complete** final redirect URL into the terminal. The browser may
show a connection error because there is no callback listener in paste mode;
the redirect URL still contains the authorization result. Treat this URL as
sensitive. Both modes validate state, callback location, and grant shape before
exchanging a code. The listener validates the actual callback Host and does not
consume the login on malformed requests or HEAD probes; well-formed authorization
denials end login.

## Authentication trace

1. Browser authorization starts at
   `https://auth.openai.com/api/accounts/authorize` with PKCE S256, random state
   and nonce, and the `dynamic_agent_client` client ID. It requests offline access,
   `resource.invoke`, and `chatgpt.tokens.use.direct` for resource
   `https://api.openai.com/v1`.
2. The callback uses `http://127.0.0.1:1455/auth/callback`. After validation, the
   code and PKCE verifier are exchanged at
   `https://auth.openai.com/api/accounts/oauth/token`, using the **issued client
   ID from the callback**, not `dynamic_agent_client`. Credentials are persisted.
3. Before a model request, the manager checks expiry. Within one minute of expiry,
   it posts a refresh-token grant to the same token endpoint with the saved issued
   client ID and resource. Rotated refresh tokens are persisted before use; a
   refresh response without a replacement refresh token retains the old one.
4. Model requests go to `https://api.openai.com/v1/responses` with
   `Authorization: Bearer <access token>`. The proxy advertises JSON or SSE according
   to the request's `stream` setting.

Refreshes are serialized. Once a refresh starts, it uses an independent 30-second
context so a caller disconnect cannot interrupt retrieval/persistence of the
replacement token. Shutdown drains an in-flight refresh and retries pending
credential saves before releasing the lock; an unresolved save failure makes the
command exit with an error. Model requests remain tied to caller cancellation.
Network failures, deadlines, or process death after the server consumes a token
can still require re-login; no client can eliminate that ambiguity.

Failed refresh or persistence stops the model request; there is no API-key
fallback. Upstream 401 responses are returned rather than replaying a potentially
billable request. Log in again if credentials were revoked before their expiry.

## Security and limitations

- `serve -listen` defaults to `127.0.0.1:8083` and accepts only literal loopback
  addresses. There is **no local client authentication**: any local process able
  to connect can spend your subscription quota. Do not expose it through another
  proxy or tunnel without adding authentication and access control.
- Browser requests carrying an Origin header are rejected, JSON content type is
  required, and CORS is not enabled. This is not a multi-user web login system.
- Only `POST /v1/responses` and `GET /healthz` are exposed. The caller cannot
  select an upstream host. Caller headers/cookies and upstream cookies are not
  forwarded. Requests are limited to 8 MiB.
- OAuth clients refuse redirects and use a 30-second timeout. Model requests
  stream without a whole-request timeout. Tokens and raw OAuth error responses
  are not logged.
- Unexpected upstream read errors abort the downstream connection rather than
  presenting a truncated response as successful EOF. A syntactically complete SSE
  stream that omits a terminal event is not validated by this proxy.
- No device-code login, automatic browser launch, credential encryption/keychain,
  or chat UI is included. This is a direct subscription sign-in and request path,
  not a full SDK.

## Protocol fixture and live verification

`testdata/openai.json` pins literal authorization queries, redirect URI, token
endpoint, and exchange/refresh forms independently of production constants. The
contract follows the supplied Pi source excerpts, including the issued client ID
and resource on both grants. Callback validation does not treat `localhost` and
`127.0.0.1` as interchangeable.

Tests cover grant wire format, caller cancellation during token rotation,
credential permissions and file locking, failed persistence, callback validation
and complete browser acknowledgment, explicit config overrides without a home
directory, bearer headers, JSON responses, incremental
SSE delivery with mixed-case media types, and broken-upstream termination. A
lifecycle test force-closes HTTP during refresh and checks that the file lock stays
held until the rotation is persisted. Mocked tests do **not** establish live
provider acceptance. Before relying on it, an eligible account should:

1. Run `login` and confirm the browser callback and CLI both finish successfully
   (also check `-paste` if needed).
2. Run `serve` and issue requests with an available model, verifying both JSON
   (`stream:false`) and SSE (`stream:true`, with a `response.completed` event).
3. After the saved token enters its refresh window, make another request and
   confirm it succeeds and credential expiry/rotation is persisted, without
   printing tokens. Stop serving before inspecting the private credential file.

Live sign-in and these smoke checks have not been performed in this environment.
