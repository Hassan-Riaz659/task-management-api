# ---- Build stage ----
# Uses the full Go toolchain to compile a static binary. Kept separate
# from the runtime stage so none of the Go compiler/toolchain (hundreds of
# MB) ends up in the final image.
FROM golang:1.24-alpine AS builder

WORKDIR /build

# Leverages Docker layer caching: dependencies are only re-downloaded when
# go.mod/go.sum actually change, not on every source edit.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# CGO_ENABLED=0 produces a fully static binary that can run on the
# minimal "scratch"-like distroless/alpine runtime image with no libc
# dependency surprises.
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /build/api ./cmd/api

# ---- Runtime stage ----
FROM alpine:3.20

# ca-certificates is needed for any outbound TLS calls; tzdata so
# time.LoadLocation / log timestamps behave correctly.
RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -S app && adduser -S app -G app

WORKDIR /app

COPY --from=builder /build/api /app/api
COPY --from=builder /build/migrations /app/migrations

# Run as a non-root user — a basic container hardening practice.
USER app

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
    CMD wget -qO- http://localhost:8080/health/live || exit 1

ENTRYPOINT ["/app/api"]
