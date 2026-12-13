# syntax=docker/dockerfile:1.4

FROM golang:1.26-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .

ARG VERSION
RUN build_version="${VERSION:-$(cat VERSION)}" \
    && CGO_ENABLED=0 GOOS=linux go build -trimpath \
       -ldflags "-s -w -X main.version=${build_version}" \
       -o /out/domain-exporter ./cmd/domain-exporter

FROM alpine:3.22

RUN apk add --no-cache ca-certificates \
    && addgroup -S -g 65532 app \
    && adduser -S -D -H -u 65532 -G app app

COPY --from=build /out/domain-exporter /usr/local/bin/domain-exporter

USER app
WORKDIR /

ENV LISTEN_ADDR=0.0.0.0 \
    LISTEN_PORT=9988

EXPOSE 9988

ENTRYPOINT ["/usr/local/bin/domain-exporter"]
