.DEFAULT_GOAL := help

GO ?= go
DOCKER ?= docker
IMAGE ?= web-analyzer:local
CONTAINER ?= web-analyzer
HOST_PORT ?= 8080
PAGE_TIMEOUT ?= 30s
ANALYSIS_TIMEOUT ?= 60s

.PHONY: help fmt fmt-check vet test test-race integration verify build run coverage docker-build docker-run docker-logs docker-stop

help:
	@printf '%s\n' \
	  'make fmt           Format Go source' \
	  'make verify        Check formatting, vet, and full race/integration suite' \
	  'make build         Build bin/page-analyzer' \
	  'make run           Build and run locally' \
	  'make test          Run unit tests' \
	  'make test-race     Run unit tests with race detection' \
	  'make integration   Run local HTTP/TLS integration tests with race detection' \
	  'make coverage      Generate unit coverage reports' \
	  'make docker-build  Build the container image' \
	  'make docker-run    Run the container in the foreground' \
	  'make docker-logs   Follow container logs' \
	  'make docker-stop   Stop the container'

fmt:
	gofmt -w cmd internal

fmt-check:
	@files="$$(gofmt -l cmd internal)" || exit $$?; \
	if [ -n "$$files" ]; then \
	  printf '%s\n' "$$files"; \
	  exit 1; \
	fi

vet:
	$(GO) vet ./...

test:
	$(GO) test -count=1 ./...

test-race:
	$(GO) test -race -count=1 ./...

integration:
	$(GO) test -tags=integration -race -run '^TestIntegration' -count=1 ./...

verify: fmt-check vet
	$(GO) test -tags=integration -race -count=1 ./...

build:
	mkdir -p bin
	$(GO) build -trimpath -buildvcs=false -o bin/page-analyzer ./cmd/web

run: build
	./bin/page-analyzer

coverage:
	mkdir -p coverage
	$(GO) test -coverprofile=coverage/unit.out -count=1 ./...
	$(GO) tool cover -func=coverage/unit.out
	$(GO) tool cover -html=coverage/unit.out -o coverage/unit.html

docker-build:
	$(DOCKER) build --pull -t "$(IMAGE)" .

docker-run:
	$(DOCKER) run --rm \
	  --name "$(CONTAINER)" \
	  --stop-timeout 15 \
	  -e "PAGE_TIMEOUT=$(PAGE_TIMEOUT)" \
	  -e "ANALYSIS_TIMEOUT=$(ANALYSIS_TIMEOUT)" \
	  -p "127.0.0.1:$(HOST_PORT):8080" \
	  "$(IMAGE)"

docker-logs:
	$(DOCKER) logs -f "$(CONTAINER)"

docker-stop:
	$(DOCKER) stop --timeout 15 "$(CONTAINER)"