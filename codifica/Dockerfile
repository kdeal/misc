FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
ARG TARGETOS
ARG TARGETARCH
RUN --mount=type=bind,target=/src \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/ ./cmd/forwardproxy ./cmd/forwardproxy-sidecar

FROM scratch
LABEL org.opencontainers.image.source="https://github.com/kdeal/misc"
COPY --from=build /out/ /
USER 65532:65532
EXPOSE 8081 8082
ENTRYPOINT ["/forwardproxy"]
