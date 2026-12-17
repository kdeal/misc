FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
COPY . .
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /readwise-lite ./cmd/readwise-lite

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /readwise-lite /readwise-lite
USER 65532:65532
EXPOSE 8090
ENTRYPOINT ["/readwise-lite"]
CMD ["-addr", ":8090"]
