# ── Stage 1: build the Vue frontend ─────────────────────────────────
FROM node:22-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# ── Stage 2: build the Go binary (pure Go SQLite, no CGO) ───────────
FROM golang:1.23-alpine AS api
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/starfolio ./cmd/starfolio

# ── Stage 3: minimal runtime image ──────────────────────────────────
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=api /out/starfolio ./starfolio
COPY --from=web /web/dist ./web/dist
RUN mkdir -p /app/data /app/logs

ENV PORT=8080 \
    DB_DRIVER=sqlite \
    DB_DSN=/app/data/starfolio.db \
    STATIC_DIR=/app/web/dist \
    LOG_DIR=/app/logs \
    LOG_ROTATE=hour \
    GITHUB_REDIRECT_URL=http://localhost:8080/api/auth/callback \
    COOKIE_SECURE=false

EXPOSE 8080
VOLUME ["/app/data", "/app/logs"]
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s \
  CMD wget -qO- http://127.0.0.1:8080/api/health >/dev/null || exit 1

ENTRYPOINT ["./starfolio"]
