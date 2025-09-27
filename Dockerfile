# syntax=docker/dockerfile:1.4

FROM golang:1.25.1-alpine AS builder

WORKDIR /app
COPY . .

RUN go build -ldflags="-s -w" -o domain_exporter app.go

FROM alpine:latest

RUN apk add --no-cache ca-certificates

WORKDIR /root/
COPY --from=builder /app/domain_exporter .

EXPOSE 9988
ENTRYPOINT ["./domain_exporter"]
