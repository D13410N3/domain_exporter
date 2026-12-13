VERSION ?= $(shell cat VERSION)
GO ?= go
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test race vet fmt run clean

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o domain-exporter ./cmd/domain-exporter

test:
	$(GO) test ./...

race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w cmd internal

run:
	$(GO) run ./cmd/domain-exporter

clean:
	rm -f domain-exporter
