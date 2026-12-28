# Forward proxy image

The `codifica-forwardproxy` GitHub Actions workflow publishes
`ghcr.io/kdeal/codifica-forwardproxy` for Linux AMD64 and ARM64 on changes to
Codifica or its workflow on `main`. Each push tags one image index with the
commit SHA and `latest`. For Kubernetes deployments, pin the index digest so
both architectures use the same release. Make sure nodes have pull access to
the GHCR package.

Build from the repository root with Docker Buildx. The Go builder runs on
the build host and cross-compiles the target binary without emulation.

```sh
docker buildx build --load -t codifica-forwardproxy:local codifica
docker run --rm --read-only --cap-drop=ALL codifica-forwardproxy:local -help
```

The runtime image contains a static binary running as UID and GID 65532 with
no shell. Pass proxy flags as container arguments. The default listeners are
loopback only. Set `-policy-namespace` to the namespace holding the
`ForwardProxy` resources. Use the pod's projected service account volume
for Kubernetes API access. Keep the admin port private and protect client
traffic carrying Bearer tokens. See the [setup guide](internal/forwardproxy/README.md)
for the CRD, permissions and client token projection.
