FROM golang:1.26.11-bookworm AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal

RUN go test ./...
RUN CGO_ENABLED=0 go build \
    -trimpath \
    -buildvcs=false \
    -o /out/page-analyzer \
    ./cmd/web

FROM scratch

COPY --from=build \
    /etc/ssl/certs/ca-certificates.crt \
    /etc/ssl/certs/ca-certificates.crt

COPY --from=build \
    /out/page-analyzer \
    /app/page-analyzer

WORKDIR /app

ENV HTTP_ADDR=0.0.0.0:8080

USER 65532:65532

EXPOSE 8080
STOPSIGNAL SIGTERM

ENTRYPOINT ["/app/page-analyzer"]