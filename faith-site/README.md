# Catholic Faith

A mobile-first static site generated with Go's standard library. Go 1.22 or later is the only build requirement. The artwork, icons, styles and scripts are local.

## Build and preview

From `faith-site/`, run `go run .` to generate `dist/`. To build and serve the same files locally, run

```sh
go run . -serve localhost:3000
```

Open [localhost:3000](http://localhost:3000). Restart the command after editing the templates or assets. Run `go test ./...` to check the generated site.

## Cloudflare Pages

Connect the GitHub repository and use these build settings.

| Setting | Value |
| --- | --- |
| Framework preset | None |
| Root directory | `faith-site` |
| Build command | `go run .` |
| Build output directory | `dist` |

Serve the output at the root of its own HTTPS origin. The service worker and manifest both use `/` as their scope.

## Install and use offline

Tap **Install app** in a supported browser. On iPhone or iPad, open the site in Safari, tap **Share**, then **Add to Home Screen**.

On the first online visit, the service worker saves the home page, `/rosary/prayers/` and all files from `static/`. Each build derives the cache version from the generated page and assets. After an update downloads, close all open tabs and app windows for the site and reopen it to use the new version.

## Prayers of the Rosary

The United States Conference of Catholic Bishops lists the first five prayers in [Prayers of the Rosary](https://www.usccb.org/prayers/prayers-rosary). The dialogue after the Hail Holy Queen and the final prayer come from [How to Pray the Rosary](https://www.usccb.org/how-to-pray-the-rosary). The text lives in `templates/rosary-prayers.html` so the build and the app work without fetching content from the USCCB.
