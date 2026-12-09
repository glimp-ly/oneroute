FROM golang:1.23-alpine3.21 AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY cmd/api/ ./cmd/api/
COPY internal/ ./internal/
COPY migrations/ ./migrations/
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=false -ldflags="-s -w" -o /out/oneroute-api ./cmd/api

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata
ENV TZ=America/Lima

WORKDIR /app
COPY --from=builder /out/oneroute-api /usr/local/bin/oneroute-api
COPY --from=builder /src/migrations /app/migrations

USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 CMD wget -qO- http://127.0.0.1:8080/livez >/dev/null 2>&1 || exit 1
ENTRYPOINT ["/usr/local/bin/oneroute-api"]
