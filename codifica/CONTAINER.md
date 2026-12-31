# Forward proxy images

The `codifica-forwardproxy` GitHub Actions workflow publishes two images
when Codifica or its workflow changes on `main`.

| Image | Docker target | Entry point |
| --- | --- | --- |
| `ghcr.io/kdeal/codifica-forwardproxy` | `forwardproxy` (default) | `/forwardproxy` |
| `ghcr.io/kdeal/codifica-forwardproxy-sidecar` | `forwardproxy-sidecar` | `/forwardproxy-sidecar` |

Each image has its own Linux AMD64 and ARM64 index tagged with the commit
SHA and `latest`. For Kubernetes, pin each image by its index digest and
give nodes pull access to both GHCR packages.

Build from the repository root with Docker Buildx. The Go builder runs on
the build host and cross-compiles both binaries without emulation.

```sh
docker buildx build --load -t codifica-forwardproxy:local codifica
docker buildx build --load --target forwardproxy-sidecar -t codifica-forwardproxy-sidecar:local codifica
docker run --rm --read-only --cap-drop=ALL codifica-forwardproxy:local -help
docker run --rm --read-only --cap-drop=ALL codifica-forwardproxy-sidecar:local -help
```

Each image contains one static binary and runs as UID and GID 65532.
Pass flags as container arguments. The main proxy's default listeners are
loopback only. The proxy watches `ForwardProxy` resources across all
namespaces. Use the pod's projected service account volume
for Kubernetes API access. Keep the admin port private and protect client
traffic carrying Bearer tokens. See the [setup guide](internal/forwardproxy/README.md)
for the CRD, permissions and client token projection.

In an application pod, use the `codifica-forwardproxy-sidecar` image.
It listens on `127.0.0.1` only (`-port 8081`), reads `-token-file /var/run/codifica/token`
and forwards to `-upstream codifica.codifica.svc:8081`. For an exec readiness
probe, run `/forwardproxy-sidecar -check` with the same port and token file.
This checks local token availability and the listener. Codifica verifies the
token when the pod makes a request.
