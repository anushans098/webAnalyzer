# Web Page Analyzer

A Go web application for analyzing a single web page.

## Current implementation

The application currently provides:

- A basic root page.
- Structured JSON logging using log/slog.
- HTTP server timeouts.
- Graceful shutdown on SIGINT and SIGTERM.
- Handler tests without network requests.

URL submission and page analysis will be implemented in later feature commits.

## Prerequisites

- Go 1.23.0 or newer.
- Git for version control.

This step uses only Go's standard library.

## Run

From the repository root:

    go run ./cmd/web

Open http://127.0.0.1:8080.

The server listens on the local loopback interface only.

## Build

    mkdir -p bin
    go build -o bin/page-analyzer ./cmd/web

Run the executable:

    ./bin/page-analyzer

Press Ctrl+C to stop it gracefully.

For reliable process-signal verification, use the compiled executable.

## Test

    go test ./...

Run tests with the race detector:

    go test -race ./...

Run static checks:

    go vet ./...

Format source files:

    gofmt -w cmd/web

## Routes

| Method | Path | Behavior |
| --- | --- | --- |
| GET, HEAD | / | Basic application page |

Unknown paths return 404. Unsupported methods on the root route return 405.

## Server limits

| Setting | Value |
| --- | --- |
| Read headers | 5 seconds |
| Read request | 10 seconds |
| Write response | 60 seconds |
| Idle connection | 60 seconds |
| Maximum request headers | 1 MiB |
| Graceful shutdown | 10 seconds |

The write timeout accommodates the planned 45-second analysis deadline.

## Design documents

- [Requirements](docs/requirements.md)
- [Architecture](docs/architecture.md)
- [Implementation plan](docs/implementation-plan.md)

## Development disclosure

This project is developed with AI assistance.