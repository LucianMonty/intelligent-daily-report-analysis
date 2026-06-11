# ── Build stage ──────────────────────────────────────────────────────────────
FROM golang:1.26-alpine AS builder

WORKDIR /app

# Download dependencies first (layer-cached unless go.mod/go.sum change)
COPY go.mod go.sum ./
RUN GOPROXY=https://goproxy.cn,direct go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /app/server ./cmd/server

# ── Runtime stage ─────────────────────────────────────────────────────────────
FROM alpine:3.21

# tzdata required for time.LoadLocation (Asia/Shanghai etc.)
RUN apk add --no-cache tzdata ca-certificates && \
    addgroup -S app && adduser -S -G app app

WORKDIR /app

COPY --from=builder /app/server .

# Config and data are supplied at runtime via volume mounts
VOLUME ["/app/data"]

USER app
EXPOSE 8080

ENTRYPOINT ["./server", "-config", "/app/config.yaml"]
