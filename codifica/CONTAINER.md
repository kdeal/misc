# Forward proxy image

The `codifica-forwardproxy` GitHub Actions workflow publishes
`ghcr.io/kdeal/codifica-forwardproxy` for Linux AMD64 and ARM64 on changes to
Codifica or its workflow on `main`. Each push tags one image index with the
commit SHA and `latest`. For Kubernetes deployments, pin the index digest so
both architectures use the same release. Make sure nodes have pull access to
the GHCR package.

Build from the repository root with Docker Buildx. The Go builder runs on
the build host and cross-compiles both binaries without emulation.

```sh
docker buildx build --load -t codifica-forwardproxy:local codifica
docker run --rm --read-only --cap-drop=ALL codifica-forwardproxy:local -help
docker run --rm --entrypoint /forwardproxy-sidecar codifica-forwardproxy:local -help
```

The image runs as UID and GID 65532 and has no shell. The default entry point
is `/forwardproxy`. Pass proxy flags as container arguments. The default listeners are
loopback only. The proxy watches `ForwardProxy` resources across all
namespaces. Use the pod's projected service account volume
for Kubernetes API access. Keep the admin port private and protect client
traffic carrying Bearer tokens. See the [setup guide](internal/forwardproxy/README.md)
for the CRD, permissions and client token projection.

In an application pod, use the same image with `command: ["/forwardproxy-sidecar"]`.
It listens on `127.0.0.1` only (`-port 8081`), reads `-token-file /var/run/codifica/token`
and forwards to `-upstream codifica.codifica.svc:8081`. For an exec readiness
probe, run `/forwardproxy-sidecar -check` with the same port and token file.
This checks local token availability and the listener. Codifica verifies the
token when the pod makes a request.
