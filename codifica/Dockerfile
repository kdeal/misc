FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY cmd/forwardproxy ./cmd/forwardproxy
COPY internal/forwardproxy ./internal/forwardproxy
COPY internal/httpserver ./internal/httpserver
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -buildvcs=false -ldflags="-s -w" -o /forwardproxy ./cmd/forwardproxy

FROM scratch
LABEL org.opencontainers.image.source="https://github.com/kdeal/misc"
COPY --from=build /forwardproxy /forwardproxy
USER 65532:65532
EXPOSE 8081 8082
ENTRYPOINT ["/forwardproxy"]
