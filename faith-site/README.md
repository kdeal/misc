# Catholic Faith

A mobile-first static site generated with Go's standard library. Go 1.22 or later is the only build requirement. The artwork, icons, styles and scripts are local.

## Build and preview

From `faith-site/`, run `go run .` to generate `dist/`. To build and serve the same files locally, run

```sh
go run . -serve localhost:3000
```

Open [localhost:3000](http://localhost:3000). Restart the command after editing the templates or assets. Run `go test ./...` to check the generated site.

## Regenerate the artwork (optional)

Open [artwork/index.html](artwork/index.html) locally in Chrome or Chromium. Choose an image, click **Download WebP**, and replace the matching file in `static/`. Run `go run .` to rebuild the site.

The scripts in `artwork/` draw both orientations of each scene. `dawn.js` draws the sunrise and birds. `moonlight.js` draws the moon and stars, including the separate transparent `stars.webp` overlay. Both use `landscape.js` for the terrain, lake, and trees.

`marble.js` draws the Rosary beads in a single image. The first two rows contain twelve green marble patterns for the Hail Mary beads. The third row contains six honey marble patterns for the Our Father beads.

The Go build uses the saved WebPs. It leaves the entire `artwork/` directory out of `dist/` and the offline cache.

## Deploy with Buildkite

[The repository pipeline](../.buildkite/pipeline.yaml) runs `go test ./...` and `go run .` when `faith-site/` or the pipeline changes. It archives only the contents of `dist/`. On successful builds of `main` outside pull requests and tags, a separate step downloads that archive and deploys it to the existing Cloudflare Pages project `faith-kyledeal`. Node and Wrangler run only in the deployment container.

Before the first deployment, confirm that the Pages production branch is `main`. If Pages also builds from GitHub, disable automatic Git deployments to avoid publishing each change twice.

Add these [Buildkite secrets](https://buildkite.com/docs/pipelines/security/secrets/buildkite-secrets) to the pipeline's cluster. Restrict each secret to this pipeline and the `main` branch using `pipeline_slug` and `build_branch` in the same access policy rule. Only the deploy step requests them. Step-level secrets require Buildkite agent 3.106.0 or later.

| Secret | Value |
| --- | --- |
| `CLOUDFLARE_ACCOUNT_ID` | ID of the Cloudflare account that owns `faith-kyledeal` |
| `CLOUDFLARE_API_TOKEN` | API token scoped to that account with **Account → Cloudflare Pages → Edit** permission |

Serve the output at the root of its own HTTPS origin. The service worker and manifest both use `/` as their scope.

## Color theme

Use the circle in the upper right of any page to choose **System**, **Light**, or **Dark**. System is the default and follows changes to the device setting. The browser remembers the selection locally. Both the sunrise and moonlit scenes are available offline.

## Install and use offline

Tap **Install app** in a supported browser. On iPhone or iPad, open the site in Safari, tap **Share**, then **Add to Home Screen**.

On the first online visit, the service worker saves the home page, `/rosary/`, `/rosary/prayers/`, `/rosary/practice/` and all files from `static/`. Each build derives the cache version from the generated pages and assets. After an update downloads, close all open tabs and app windows for the site and reopen it to use the new version.

## Pray the Rosary

Choose **Pray the Rosary** and select a set of mysteries. The page highlights the usual set for your local weekday. Sunday defaults to Glorious year-round. You can choose Joyful during Advent or Sorrowful during Lent.

Tap **Begin Rosary**. The strand slides upward through a fixed gold ring as you advance. At the medal, the other side of the loop curves off to the right. After the final prayer, the four opening beads pass through the ring on the way back to the crucifix.

Swipe up to advance one prayer or down to go back. You can also use **Next** and the back arrow. Each decade starts on a large bead where you announce the mystery and pray the Our Father. **Next decade** jumps to the next large bead. After the fifth decade the shortcut leads to the closing prayers.

Tap **Show prayer** to slide the beads to the right. Swipe the beads with your thumb or scroll through the prayer on the left without moving the beads. Each decade’s Glory Be also includes the optional Fatima Prayer. You can hide or show the mystery independently during a decade. Tap the name of the set at the top to choose a different one or resume your current Rosary while the page stays open.

## Prayers of the Rosary

Choose **Practice prayers** and read the first phrase aloud. Tap **Hide and recite**, say it from memory, and tap **Show text** to check yourself. Use **Try again** to repeat it. Each new phrase appears with up to two preceding phrases so you can practice the transitions. You can also try the whole prayer at any time.

For a hint, tap any blank or use **Reveal next word**. Hold that button to reveal one word every 450 milliseconds. Release to pause.

The United States Conference of Catholic Bishops lists the first five prayers in [Prayers of the Rosary](https://www.usccb.org/prayers/prayers-rosary). The prayer sequence, mysteries, optional Fatima Prayer, dialogue after the Hail Holy Queen and final prayer follow [How to Pray the Rosary](https://www.usccb.org/how-to-pray-the-rosary). The virtual Rosary, reading and practice pages share the six prayers in `prayers.json` at build time.
