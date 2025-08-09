# Build stage
FROM golang:1.22-alpine AS builder

WORKDIR /src
COPY go/go.mod ./go.mod
# If go.sum exists, copy for better cache; ignore if missing
# RUN --mount=type=cache,target=/go/pkg/mod go mod download
RUN go mod download

COPY go/ .

# Build static binary
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /out/server ./main.go

# Runtime stage
FROM alpine:3.20
RUN apk add --no-cache ca-certificates

ENV PORT=3001
WORKDIR /app
COPY --from=builder /out/server /app/server

USER 65532:65532
EXPOSE 3001
HEALTHCHECK --interval=30s --timeout=5s --retries=3 CMD wget -qO- http://localhost:${PORT}/healthz >/dev/null 2>&1 || exit 1

ENTRYPOINT ["/app/server"]
