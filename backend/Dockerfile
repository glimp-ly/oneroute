FROM golang:1.26.11-alpine3.24 AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY cmd/api/ ./cmd/api/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=false -ldflags="-s -w" -o /out/oneroute-api ./cmd/api

FROM alpine:3.24.4

RUN apk add --no-cache ca-certificates tzdata
ENV TZ=America/Lima

WORKDIR /app
COPY --from=builder /out/oneroute-api /usr/local/bin/oneroute-api

USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/oneroute-api"]
