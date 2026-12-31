FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
ARG TARGETOS
ARG TARGETARCH
RUN --mount=type=bind,target=/src \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/ ./cmd/forwardproxy ./cmd/forwardproxy-sidecar

FROM scratch AS runtime
LABEL org.opencontainers.image.source="https://github.com/kdeal/misc"
USER 65532:65532
EXPOSE 8081

FROM runtime AS forwardproxy-sidecar
COPY --from=build /out/forwardproxy-sidecar /forwardproxy-sidecar
ENTRYPOINT ["/forwardproxy-sidecar"]

FROM runtime AS forwardproxy
COPY --from=build /out/forwardproxy /forwardproxy
EXPOSE 8082
ENTRYPOINT ["/forwardproxy"]
