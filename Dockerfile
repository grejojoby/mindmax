FROM --platform=$BUILDPLATFORM node:24.22.3-bookworm-slim@sha256:dc26ae92c9fb15cf6b1d63e20f0944b2efe0f115b20e00be48fb23fceb061c54 AS web-build
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
# Public registry URL only: build arguments are not secret storage.
ARG NPM_REGISTRY=https://registry.npmjs.org
RUN node -e 'const u = new URL(process.env.NPM_REGISTRY); if (!["https:", "http:"].includes(u.protocol) || u.username || u.password || u.search || u.hash) process.exit(1)' \
    && npm ci --ignore-scripts --registry="$NPM_REGISTRY"
COPY web/index.html web/tsconfig.json web/vite.config.ts ./
COPY web/src ./src
COPY web/scripts ./scripts
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.25.5-bookworm@sha256:d9132cce84391efab786495288756d60e1da215b1f94e87860aeefc3d4c45b6d AS go-build
WORKDIR /src
ENV GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY db ./db
COPY web/embed.go ./web/embed.go
COPY --from=web-build /src/web/dist ./web/dist
RUN mkdir /data && chown 65532:65532 /data
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/mindmax ./cmd/mindmax

FROM scratch
COPY --from=go-build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=go-build /out/mindmax /mindmax
COPY --from=go-build --chown=65532:65532 /data /data
USER 65532:65532
EXPOSE 9766
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=6 CMD ["/mindmax", "healthcheck"]
ENTRYPOINT ["/mindmax"]
CMD ["serve", "-listen", "0.0.0.0:9766"]
