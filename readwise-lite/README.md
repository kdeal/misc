# Readwise Lite

Run this single-user Go server on a computer and open it in the Kindle
Paperwhite's web browser. Browse saved Reader articles by location, open a
scrollable text view, and resume approximately where you left off on another
device. The binary embeds the templates and JavaScript. It needs an internet
connection to Reader and no database.

## Run

From `readwise-lite/` with Go 1.26.5 or newer, get a
[Readwise access token](https://readwise.io/access_token). In Bash, enter
it at the hidden prompt so it stays out of shell history. At the second
prompt enter a JSON array such as `["first password","second password"]`.
Use your own strong passwords. A single password uses a one-item array.

```sh
read -rs -p 'Readwise token: ' READWISE_TOKEN
echo
read -rs -p 'Library passwords (JSON array): ' READWISE_LITE_PASSWORDS
echo
export READWISE_TOKEN READWISE_LITE_PASSWORDS
go run ./cmd/readwise-lite
```

Open <http://127.0.0.1:8090/> on the computer. For a standalone binary,
run `go build -o readwise-lite ./cmd/readwise-lite` and start
`./readwise-lite` with the same environment.

**Only use a trusted private network.** The default listener is loopback only.
Log in with your library password. Choose a strong password distinct from
the API token. Existing deployments must set `READWISE_LITE_PASSWORDS`
before upgrading. Allow cookies in the browser. All passwords grant the same access to one library.
Signed session cookies last until the browser clears them or 30 days pass.
Servers with the same token and passwords share sessions across restarts
without storing session data. Remove a password and redeploy all instances
to revoke its cookies. Rotating the Readwise token invalidates all cookies.

Plain HTTP exposes passwords and cookies to network observers. Use an HTTPS
reverse proxy that sets `X-Forwarded-Proto` to `https` for secure cookies.
Restrict the port to your Kindle with your
firewall and keep it off the public internet. The Go server sends the token
only to Readwise over HTTPS. Never enter it on the Kindle.

## Docker

From `readwise-lite/`, export both variables as above. Build and run
locally without installing Go on the host.

```sh
docker build -t readwise-lite:local .
docker run --rm --read-only -e READWISE_TOKEN -e READWISE_LITE_PASSWORDS -p 127.0.0.1:8090:8090 readwise-lite:local
```

Open <http://127.0.0.1:8090/>. The container listens on port 8090 on all
internal interfaces. To connect a Kindle, replace the host-side `127.0.0.1`
with the computer's private LAN address and restrict access to the device.
The image runs as an unprivileged user and needs no volume. Pass the token
only at runtime.

On changes to this project on `main`, GitHub Actions publishes Linux images
for AMD64 and ARM64 to `ghcr.io/kdeal/readwise-lite`. Both architectures
share the `latest` and full commit SHA tags. Docker selects the matching
image automatically. To skip the local build, use
`ghcr.io/kdeal/readwise-lite:latest` in place of `readwise-lite:local`.

## Manage an article

Tap **Manage** in the reading bar. Enter one tag name and tap **Add tag**,
or tap **Remove** beside a tag. **Archive article** moves the item to
**Archive** and returns you to the same reading list filter and page.
Tags and reading progress stay intact. Tap **Resume
reading** to return to your place. You can try all three actions in the
sample library.

Reader replaces tags as a list. The server fetches the latest tag names
before each change. Avoid simultaneous edits on two devices because a
change between that read and the update can be overwritten.

## Try the sample library

Use **demo** as the sample library password. The fake API keeps its own demo token.

Run `go run ./cmd/fake-readwise` from this directory and open
<http://127.0.0.1:8091/>. This starts the Kindle frontend and a fake Reader
API together. It ignores `READWISE_TOKEN` and uses only local sample data.
For a physical Kindle on your private network, pass `-addr 192.168.1.20:8091`
with your computer's LAN address and open that address on the Kindle.

Choose **Later**, open **The hour between tides**, scroll a few screens and
wait for **Saved**. Return to **Reading list** and reopen the article in a
second browser connected to the same server. The position should match.
The sample library includes 13 articles, so **All** also exercises pagination.
Restart the fake server to reset progress.

The fake implements the subset of Reader v3 used here. The list accepts
`id`, `category`, `location`, `limit`, `pageCursor` and `withHtmlContent`.
To simulate a save from a second device and inspect the result, run

```sh
api=http://127.0.0.1:8091/api/v3
curl -H 'Authorization: Token demo' -H 'Content-Type: application/json' \
  -X PATCH -d '{"reading_progress":0.42}' "$api/update/tide/"
curl -H 'Authorization: Token demo' "$api/list/?id=tide&withHtmlContent=true"
```

## Verify on a Paperwhite

1. Connect the Kindle and computer to the same Wi-Fi. Stop the loopback
   server and run `go run ./cmd/readwise-lite -addr 192.168.1.20:8090`,
   replacing the example IP with the computer's LAN address. Keep the
   computer awake. Open `http://192.168.1.20:8090/` in the Kindle browser.
2. Enable JavaScript and use the normal browser view. Choose a long article
   you can use for testing. Record its starting percentage in Reader and
   close that copy to avoid competing saves. Open it on the Kindle. The
   top button should change from **Reader** to **Saved** and show roughly
   the starting percentage. Merely opening an article should leave it unchanged.
3. Swipe several screens down, then pause. The percentage should rise,
   show **Saving**, then **Saved** after a few seconds. Scroll back up and
   check that it decreases. At the very top and bottom expect 0% and 100%.
   A one-screen article has no scroll range and keeps its original value.
4. Stop around a recognizable paragraph halfway through. Wait for **Saved**,
   tap **Reading list**, and check the percentage there. Reopen the article
   and check that the same passage is nearby.
5. Refresh Reader on a phone or desktop and open the same article. Check
   the percentage and position. Move to a different point in Reader, let it
   sync, close it, then open the article afresh from the Kindle reading list.
   Expect the new percentage. Return to the original percentage if desired.

For an independent check from the server, copy the ID from the Kindle
article URL (`/articles/ID`, excluding the query string). With `jq` installed,
run this after each device saves. The token goes to curl via standard input.

```sh
id='replace-with-article-id'
printf 'Authorization: Token %s\n' "$READWISE_TOKEN" |
  curl -fsS -H @- --get --data-urlencode "id=$id" https://readwise.io/api/v3/list/ |
  jq '.results[0] | {id, reading_progress}'
```

Expect a fraction such as `0.42` for 42%. Reader and the Kindle can wrap
lines differently. A percentage cannot identify an exact sentence.

## How sync works

- The server uses the [public Reader API](https://readwise.io/reader_api).
  `GET /api/v3/list/` requests 12 articles at a time using `category=article`,
  optional `location`, and `pageCursor`. Opening an article requests its
  `id` with `withHtmlContent=true` and reads the current `reading_progress`.
- The reading view preserves basic formatting and link text. It strips
  scripts, attributes, images, and external resources. Lists and article
  text work without JavaScript. Automatic resume requires JavaScript. Saving also requires `fetch`.
  Browsers without it show **Read only** and can still restore your position.
- The listener divides vertical scroll offset by scrollable height, clamps
  to 0–1, and saves after a 900 ms pause. Automatic saves are spaced at
  least three seconds apart. The browser posts JSON to the same origin at
  `/articles/{id}/progress`. For progress updates the server validates the fraction and sends only
  `{"reading_progress":0.42}` to `PATCH /api/v3/update/{id}/`.
- **Saved** means the initial position came from Reader or Reader accepted
  the update. Tap the percentage to measure and save manually if swipes
  are missed. For **Retry**, check Wi-Fi and the server, then tap the button.
  If rate limited, wait a minute. Reader allows 20 list requests and 50
  updates per minute per token.
- Use **Reading list** to flush a pending save. Browser Back, sleep, and
  closing the browser can interrupt a request. Wait for **Saved** before
  switching devices. There is no offline queue. The last successful update
  wins, including when scrolling backwards.

## Development

Run `just ci` or check `gofmt -l .` is empty, then run `go vet ./...` and
`go test -race ./...`. Tests use fakes and require no Reader credentials.

## Optional Codifica forward proxy

Set both variables to route Reader API requests through Codifica. Leave both
unset to keep the default Go HTTP transport.

- `CODIFICA_PROXY=http://codifica.codifica.svc:8081`
- `CODIFICA_TOKEN_FILE=/var/run/codifica/token`

Use a projected service account token with the proxy audience, mounted as a
directory so kubelet can rotate it. Allow `readwise.io:443` for that account.
Each new CONNECT reads the current file. A token or proxy failure fails the
request without a direct fallback. The proxy hop carries the bearer token in
plaintext and requires a trusted network. The Reader API token stays inside TLS.
