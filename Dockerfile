# mergefs: the service. The web app is built with node, embedded into one static Go binary, and shipped on
# distroless. Multi-arch: docker buildx build --platform linux/amd64,linux/arm64 .
FROM --platform=$BUILDPLATFORM node:22-bookworm-slim AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS build
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
COPY --from=web /web/dist internal/adapters/http/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /mergefs ./cmd/mergefs

# Runs as root: it keeps every copy's owner and reads files written by any user (Samba often writes as root).
FROM gcr.io/distroless/static-debian12
COPY --from=build /mergefs /mergefs
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --retries=3 CMD ["/mergefs", "healthcheck"]
ENTRYPOINT ["/mergefs"]
