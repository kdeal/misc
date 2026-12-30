# kube-utils

Run each image as a one-shot Kubernetes Job with an in-cluster service account.
Both read namespaced custom resources across all namespaces. Grant the account
`list` on the relevant resource. Set environment variables on each Job and
supply credentials via Kubernetes Secret references.

| Variable | Certificate job | Pi-hole job |
| --- | --- | --- |
| CRD_GROUP | Required API group | Required API group |
| CRD_VERSION | Default `v1alpha1` | Default `v1alpha1` |
| CRD_PLURAL | Default `certificates` | Default `dnsentries` |

## Custom resource definitions

The [Certificate](crds/certificates.yaml) and [DnsEntry](crds/dnsentries.yaml)
manifests use the existing `kyledeal.com` API group. On a new cluster, run
`kubectl apply -f crds/` from this directory and set `CRD_GROUP=kyledeal.com`
on both Jobs. To use another group, change both `spec.group` and the group
suffix in `metadata.name` before installation, then set `CRD_GROUP` accordingly.

## Certificates

`ghcr.io/kdeal/kube-utils-certbot` runs generate.py. Set `CERT_DOMAIN` to
the DNS suffix (e.g. `example.org`), `DNSIMPLE_TOKEN` to the DNSimple API
token and `LETSENCRYPT_EMAIL` to the ACME contact. Mount persistent storage
at `/etc/letsencrypt` to reuse certificates and account data.

For a resource named `web`, Certbot requests `web.example.org`. The job
creates or patches the TLS Secret `cert-web` in each namespace requesting it.
Override `SECRET_PREFIX` to change the default `cert-`. Choose a dedicated
prefix because the job **deletes matching Certbot-labeled TLS Secrets in other namespaces**
for each certificate it processes. Grant list, create, patch and delete on Secrets.

## Pi-hole

`ghcr.io/kdeal/kube-utils-pihole` runs the Go binary `pihole-sync`. Set `PIHOLE_BASE_URL`
to the server URL without `/api` and `PIHOLE_API_KEY` to the Pi-hole v6 password or app password.
The job signs in for each run and closes its session afterward. Omit the
credential only for a passwordless server. The job requires HTTPS whenever a password is set, including dry runs.

With an app password, leave [`webserver.api.app_sudo`](https://docs.pi-hole.net/ftldns/configfile/#app_sudo)
at its default `false` for dry runs. Before enabling writes, set it to `true`
on Pi-hole to allow app passwords to modify configuration. Otherwise writes
return HTTP 403 even after a successful login.

Resources need `spec.host`, `spec.target` and `spec.type` (A or CNAME).
An incomplete entry or invalid IP address for an A record aborts the run before any DNS changes.
Start with Job args `["--dry-run"]`. The job replaces the contents of both
local DNS lists by adding missing records and **removing all unlisted records**,
including manual entries. An empty resource list clears both lists.

## Operational limits

Restrict writes to both CRDs to trusted operators. A Certificate request in
any namespace can obtain the private key for that name, shared across all
requesting namespaces. Rotate exposed keys after an unauthorized request.
DnsEntry writers in any namespace can change the entire shared DNS view.

Run a single writer for each job and prevent overlapping runs, including manual
runs. Each job acts on a snapshot. A stale run can overwrite newer DNS changes
or delete a Secret after its namespace requests the certificate again. Certbot
only checks for stale Secrets after successful issuance for a still-requested
name. Audit and remove orphaned Secrets when the last request disappears.

Back up both DNS lists before enabling writes. Host updates and CNAME replacement
are separate operations. If a run fails, inspect both lists for partial changes
and review a fresh dry run before retrying.

## Build and publish

Run `go test ./...` with Go 1.26 to exercise the Pi-hole sync against local
mock servers. The Pi-hole image build also runs these tests before compiling
the static binary for the target architecture.

From this directory run

```sh
docker build --target certbot -t kube-utils-certbot .
docker build --target pihole -t kube-utils-pihole .
```

Pushes to main touching this directory or the kube-utils workflow publish both
images to GHCR with `latest` and full commit SHA tags.
