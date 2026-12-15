# Readwise Lite

Run this single-user Go server on a computer and open it in the Kindle
Paperwhite's web browser. Browse saved Reader articles by location, open a
scrollable text view, and resume approximately where you left off on another
device. The binary embeds the templates and JavaScript. It needs an internet
connection to Reader and no database.

## Run

From `readwise-lite/` with Go 1.26.5 or newer, get a
[Readwise access token](https://readwise.io/access_token). In Bash, enter
it at the hidden prompt so it stays out of shell history.

```sh
read -rs -p 'Readwise token: ' READWISE_TOKEN
echo
export READWISE_TOKEN
go run ./cmd/readwise-lite
```

Open <http://127.0.0.1:8090/> on the computer. For a standalone binary,
run `go build -o readwise-lite ./cmd/readwise-lite` and start
`./readwise-lite` with the same environment.

**Only use a trusted private network.** The default listener is loopback only.
There is no app login or TLS. Anyone who can reach the server can read your
library, change progress, edit tags and archive articles. Restrict the port to your Kindle with your
firewall and keep it off the public internet. The Go server sends the token
only to Readwise over HTTPS. Never enter it on the Kindle.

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

## Capture the Paperwhite preview

The optional capture script needs Go, Node.js 20+, Playwright with Chromium,
and FFmpeg with libx264. From this directory, run

```sh
npm install --no-save --no-package-lock playwright@1.62.1
npx playwright install chromium
just capture
```

Without `just`, use `node scripts/capture.cjs`. You can pass an output
directory as the first argument. To use an existing Chromium installation,
set `CHROMIUM_PATH` to its executable path and skip the browser installation.

The script starts a fresh fake server on an ephemeral loopback port and
writes `library.png`, `article.png` `manage.png` and `walkthrough.mp4` under `captures/`.
It drives the real page in Chromium, records two scrolls and checks that
reopening the article restores the last saved offset. It then adds and removes tags and archives the article. The video combines
browser screenshots with timed pauses. Each image and video frame is
1264 × 1680 pixels, approximating a 7-inch, 300 ppi Paperwhite Signature
Edition with a 632 × 840 CSS viewport at 2× scale. Browser controls, Kindle
font rendering and e-ink refresh behavior need a real device to verify.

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
