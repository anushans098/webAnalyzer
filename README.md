# Web Page Analyzer

A Go web application that analyzes one public HTTP or HTTPS web page.

## Features

The application displays:

- The declared HTML version.
- The page title.
- Counts of H1–H6 headings.
- Internal and external link counts.
- Link accessibility results.
- Whether the document contains a likely login form.

The application accepts one URL per submission. It fetches the submitted
page once, parses it once, and checks discovered links concurrently.

## Requirements

- Go 1.26 or later.
- GNU Make for the provided development commands.
- Git.
- Docker Engine for container builds and execution.
- A working C compiler for Go race-detector checks on supported platforms.

Public-page analysis requires outbound DNS and HTTP/HTTPS access.

## Technologies

- Go: https://go.dev/
- HTML parser: https://pkg.go.dev/golang.org/x/net/html
- Docker: https://docs.docker.com/
- GNU Make: https://www.gnu.org/software/make/

The UI uses server-rendered HTML and CSS, embedded in the Go binary.
There is no JavaScript framework, database, or separate frontend build.

Dependency versions are recorded in go.mod and go.sum.

## Run locally

From the repository root:

```sh
go mod download
make verify
make run
```

Open:

http://127.0.0.1:8080

The default listening address is 127.0.0.1:8080.

To use another address:

```sh
HTTP_ADDR=127.0.0.1:9090 make run
```

Stop the application with Ctrl+C.

## Build

```sh
make build
./bin/page-analyzer
```

Templates and CSS are embedded. The executable does not require a
templates directory beside it.

## Run with Docker

```sh
make docker-build
make docker-run
```

Open:

http://127.0.0.1:8080

The process listens on 0.0.0.0:8080 inside the container. The Make target
publishes it on the host loopback address.

To use another host port:

```sh
make docker-run HOST_PORT=8081
```

In another terminal:

```sh
make docker-logs
make docker-stop
```

The image uses a multi-stage build and a scratch runtime. It includes the
application and trusted CA certificates, and runs as a non-root user.

The Docker build runs unit tests. Race and integration checks are run
separately through Make.

## HTTP interface

| Method | Path | Purpose |
|---|---|---|
| GET, HEAD | / | Display the URL form |
| POST | /analyze | Validate and analyze one submitted URL |
| GET, HEAD | /static/style.css | Serve embedded CSS |

POST /analyze accepts an application/x-www-form-urlencoded body containing
exactly one url field value.

Responses are HTML. The application does not expose a JSON API.

## Architecture

- cmd/web: application wiring, server configuration, logging and shutdown.
- internal/web: form handling, admission control, analysis orchestration
  and template rendering.
- internal/fetch: safe HTTP fetching, address policy, DNS validation,
  redirect validation and link requests.
- internal/analyzer: HTML findings, link extraction and concurrent
  accessibility checks.

Request flow:

1. Validate the submitted form and URL.
2. Acquire an analysis slot.
3. Fetch the public HTML document.
4. Parse the document once.
5. Extract document findings and link destinations.
6. Check eligible unique destinations with bounded concurrency.
7. Render the results through html/template.

## Input rules

- Exactly one URL is accepted.
- The URL must be an absolute HTTP or HTTPS URL.
- Embedded usernames and passwords are rejected.
- Hostname and port syntax must be valid.
- Empty input, URL lists and repeated url values are rejected.
- The submitted value is preserved when displaying validation errors.
- Server validation is authoritative.

## Analysis decisions

### HTML version

The application inspects the parsed doctype declaration.

It distinguishes:

- HTML5.
- Recognized legacy declarations.
- Missing doctype.
- Unrecognized doctype.

Supported legacy public declarations:

- HTML 4.01 Strict.
- HTML 4.01 Transitional.
- HTML 4.01 Frameset.
- XHTML 1.0 Strict.
- XHTML 1.0 Transitional.
- XHTML 1.0 Frameset.
- XHTML 1.1.

HTML5 includes the about:legacy-compat system identifier.

The application reports the declaration. It does not infer a version
from tags and does not validate the document against a DTD.

The parser is an HTML parser, including when an XHTML declaration is
recognized. It is not an XML conformance validator.

### Page title

The first HTML title element is used. Its text has whitespace normalized.

An absent or empty title displays "No title found".

Titles are rendered as escaped text.

### Headings

All parsed H1–H6 elements are counted, including empty headings and
headings hidden through CSS.

All six levels are displayed, including zero counts.

### Link counts

HTTP and HTTPS anchor links are analyzed.

Relative links are resolved against the final page URL and the first
valid HTTP(S) base URL, when present.

Internal links have the same hostname as the final fetched page.
Hostname comparison is case-insensitive. Subdomains and www-prefixed
hosts are distinct. Scheme and port differences do not change this
classification.

Counts represent link occurrences. Accessibility checks operate on
unique normalized destinations.

Fragments are removed for destination deduplication. Paths and queries
remain significant.

Empty, fragment-only, malformed and non-HTTP(S) references are excluded.
Anchors without href are ignored.

A link can appear in the counts while its destination is blocked by the
public-address policy.

### Link accessibility

Unique destinations are checked using GET requests through the same safe
HTTP client used for page fetching.

- HTTP 200–399: accessible.
- HTTP 400–599: inaccessible.
- DNS, connection, TLS and individual request timeout failures:
  inaccessible.
- Forbidden destinations: blocked.
- Destinations beyond the checking limit or overall deadline: unchecked.

Link checks do not require HTML content. Final response bodies are closed
without downloading their contents.

Results distinguish unique destinations from affected link occurrences.
They are displayed in document order.

### Login form detection

A form containing a descendant password input is treated as a likely
login form.

This is a heuristic. Registration and password-reset forms can match.
JavaScript-generated forms, passwordless login and inputs associated
only through a form attribute can be missed.

No credentials are submitted and no login is attempted.

## Network safeguards and limits

Only public destinations are allowed.

The policy validates literal IP addresses and all DNS answers, including
IPv4, IPv6 and mapped addresses. Mixed public and disallowed DNS answers
are rejected.

Connections dial validated addresses directly while preserving the
original hostname for HTTP and TLS.

Environment-configured proxies are disabled. TLS certificate verification
remains enabled. Every redirect is validated.

| Limit | Value |
|---|---:|
| Submitted URLs | 1 |
| URL length | 2048 bytes |
| Form request body | 8 KiB |
| Main page request timeout | 15 seconds |
| Overall analysis deadline | 45 seconds |
| Main page body after decompression | 2 MiB |
| Redirects | At most 5 |
| Concurrent analyses | 4 |
| Link workers per analysis | At most 8 |
| Unique destinations checked | First 200 |
| Individual link request timeout | 5 seconds |

Browser-request cancellation cancels associated work.

Link-check workers finish before the handler returns. Work stopped by the
overall deadline is represented as unchecked where appropriate.

The application stores no analysis history.

## Errors and logging

Validation errors preserve the submitted input.

The application distinguishes:

- Invalid input.
- Oversized form submissions.
- Unsupported form content types.
- Forbidden destinations.
- Upstream HTTP errors.
- DNS, connection and TLS failures.
- Timeouts.
- Excessive redirects.
- Unsupported page content.
- Oversized page responses.
- Analysis capacity being exhausted.

An upstream HTTP status is shown only when a response was received.

The application's response status and the upstream status are separate.
For example, an upstream 404 may be reported within an application 502
response.

Excess analysis submissions receive HTTP 503 and Retry-After.

Structured logs use slog. Full submitted URLs and sensitive query values
are not logged. Internal diagnostics are kept out of user-facing errors.

The server handles termination with graceful shutdown.

## Verification

```sh
make fmt-check
make vet
make test
make test-race
make integration
make verify
make build
make coverage
```

make verify runs formatting checks, vet, and the race-enabled test suite
with integration tests included.

Unit tests use controlled transports and do not make real HTTP requests.

Separate integration tests exercise actual local HTTP behavior. Their
test-only networking arrangements are not a production policy bypass.

Coverage reports:

- coverage/unit.out
- coverage/unit.html

Open the visual report:

```sh
xdg-open coverage/unit.html
```

### Coverage review

Measured on 2026-12-03 using Go 1.26.8 and module-wide unit coverage:

- Statement coverage: 87.8%.
- Reported named functions with covered statements: 36 of 39, or 92.3%.

The named-function figure is derived from go tool cover output. It is not
a separate built-in Go metric.

The uncovered named functions were main, run and fetch.Error.Unwrap.
Application startup and shutdown have manual verification, but no
automated coverage is claimed for those lifecycle functions.

Coverage is an aggregate measurement, not proof that every branch or
function is fully tested.

## Manual acceptance review

Verify:

1. The initial form is usable at desktop and narrow-screen widths.
2. Invalid input displays an error and preserves the submitted value.
3. A reachable public HTML page displays all document findings.
4. Heading levels with zero matches remain visible.
5. Link totals and accessibility categories are understandable.
6. Private and loopback destinations are rejected.
7. Long URLs and titles wrap without breaking the page.
8. Labels, keyboard focus and error messages remain usable.
9. Docker can fetch a public HTTPS page successfully.
10. Ctrl+C and Docker stop shut down the application cleanly.

Public websites can change or restrict automated requests. Controlled
tests provide repeatable acceptance evidence.

## Implementation considerations

The main implementation considerations were:

- Validating URL syntax independently from browser validation.
- Keeping HTTP method handling distinct from unknown-route handling.
- Reusing one parsed document for all document findings.
- Sharing the same destination policy between page and link requests.
- Bounding concurrency and joining workers during cancellation.
- Separating link occurrence counts from unique accessibility checks.
- Reporting upstream statuses without inventing statuses for failures.

## Limitations and possible improvements

- Add automated subprocess tests for startup and graceful shutdown.
- Expand tests for remaining error and cancellation branches.
- Add charset decoding beyond the current UTF-8 assumption.
- Improve login-form classification while documenting false positives
  and false negatives.
- Maintain the special-purpose address policy as address registries evolve.
- Add per-host request pacing for large pages.
- Add metrics and profiling when operational needs justify them.
- Consider optional JavaScript rendering as a separately scoped feature.
- Pin container image digests for stronger build reproducibility.

JavaScript execution, recursive crawling, authentication and persistent
history are outside the current scope.

## Development disclosure

AI assistance was used during development. The submitted implementation
and its documented limitations remain the author's responsibility.