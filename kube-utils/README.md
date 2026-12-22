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

`ghcr.io/kdeal/kube-utils-pihole` runs pihole_generate.py. Set `PIHOLE_BASE_URL`
to the server URL without `/api` and `PIHOLE_API_KEY` to the Pi-hole v6 password or app password.
The job signs in for each run and closes its session afterward. Omit the
credential only for a passwordless server. Use HTTPS for credentials in transit.

With an app password, leave [`webserver.api.app_sudo`](https://docs.pi-hole.net/ftldns/configfile/#app_sudo)
at its default `false` for dry runs. Before enabling writes, set it to `true`
on Pi-hole to allow app passwords to modify configuration. Otherwise writes
return HTTP 403 even after a successful login.

Resources need `spec.host`, `spec.target` and `spec.type` (A or CNAME).
An incomplete entry aborts the run before any DNS changes.
Start with Job args `["--dry-run"]`. The job replaces the contents of both
local DNS lists by adding missing records and **removing all unlisted records**,
including manual entries. An empty resource list clears both lists.

## Build and publish

From this directory run

```sh
docker build --target certbot -t kube-utils-certbot .
docker build --target pihole -t kube-utils-pihole .
```

Pushes to main touching this directory or the kube-utils workflow publish both
images to GHCR with `latest` and full commit SHA tags.
