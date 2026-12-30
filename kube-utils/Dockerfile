FROM python:3.13-slim AS base
WORKDIR /app
ENV PYTHONUNBUFFERED=1
RUN pip install --no-cache-dir kubernetes

FROM base AS certbot
RUN pip install --no-cache-dir certbot-dns-dnsimple==5.10.0
COPY generate.py .
ENTRYPOINT ["python", "generate.py"]

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod *.go ./
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go test ./...
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -o /pihole-sync .

FROM scratch AS pihole
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /pihole-sync /pihole-sync
USER 65532:65532
ENTRYPOINT ["/pihole-sync"]
