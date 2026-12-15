# Readwise Lite

Run this single-user Go server on a computer and open it in the Kindle
Paperwhite to browse saved Reader articles by location.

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

## Development

Run `just ci` or check `gofmt -l .` is empty, then run `go vet ./...` and
`go test -race ./...`. Tests use fakes and require no Reader credentials.
