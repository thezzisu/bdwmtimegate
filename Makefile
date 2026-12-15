SHELL := /bin/sh
GO ?= go
VERSION ?= dev
BIN ?= $(CURDIR)/bin/bdwmtimegate
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all build check test clean

all: check test

build:
	mkdir -p "$(dir $(BIN))"
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o "$(BIN)" ./cmd/bdwmtimegate

check:
	@unformatted=$$(gofmt -l cmd internal); test -z "$$unformatted" || { echo "$$unformatted"; exit 1; }
	$(GO) mod tidy -diff
	CGO_ENABLED=0 $(GO) vet ./...

test: build
	CGO_ENABLED=0 $(GO) test -count=1 ./...

clean:
	rm -rf bin dist THIRD_PARTY_NOTICES
