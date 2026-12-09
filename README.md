# Web Page Analyzer

A responsive, server-rendered Go application that analyzes **one public HTTP(S) URL** per submission.

It reports the declared HTML version, page title, H1–H6 counts, internal/external link counts, link accessibility, and a likely login form. Discovered link checks run concurrently; the input does not accept URL batches.

## Prerequisites and dependencies

- [Go](https://go.dev/dl/) 1.26 or later; the module declares Go 1.26.0.
- [GNU Make](https://www.gnu.org/software/make/) for the provided commands.
- Git for source control and submission.
- A C compiler and a platform supported by Go's race detector for race-enabled checks.
- [Docker Engine](https://docs.docker.com/engine/install/) when building/running the container.
- Outbound DNS and HTTP/HTTPS access to analyze public websites.

The application uses the Go standard library and `golang.org/x/net v0.63.0`: [html](https://pkg.go.dev/golang.org/x/net/html) for parsing and [publicsuffix](https://pkg.go.dev/golang.org/x/net/publicsuffix) for domain classification. Exact module checksums are in `go.sum`.

There is no separate frontend toolchain, JavaScript framework, database, authentication, or persistent analysis history. HTML templates and CSS are embedded in the executable.

## Build and run locally

Run commands from the repository root:

```sh
go mod download
make verify
make run
```

Open <http://127.0.0.1:8080>. Enter one complete URL and select **Analyze**. Results are returned on the same server-rendered page. Stop the server with Ctrl+C.

To build and execute directly:

```sh
make build
./bin/page-analyzer
```

An alternative listening address can be supplied at startup:

```sh
HTTP_ADDR=127.0.0.1:9090 make run
```

Templates and CSS do not need to be copied beside the binary.

## Configuration

Configuration is read at startup; restart the process after changing it.

| Environment variable | Default | Meaning |
|---|---|---|
| `HTTP_ADDR` | `127.0.0.1:8080` locally | HTTP listening address; the Docker image sets `0.0.0.0:8080` |
| `PAGE_TIMEOUT` | `30s` | Complete main-page request, including redirects and body reading |
| `ANALYSIS_TIMEOUT` | `60s` | Fetching, parsing and checking discovered links |

Timeout values use Go duration syntax, for example `45s`, `90s`, or `2m`. Empty values use defaults. Malformed, nonpositive, overflowing values and an analysis timeout less than or equal to the page timeout stop startup with an error. The analysis duration must also leave room for the derived server write timeout.

```sh
PAGE_TIMEOUT=45s ANALYSIS_TIMEOUT=90s make run
```

The response-header timeout follows `PAGE_TIMEOUT`. Connection establishment and TLS handshakes retain five-second limits, and each discovered-link check retains its own five-second limit. A parent deadline or browser cancellation can end work earlier.

The server write timeout is the analysis timeout plus ten seconds for request reading and ten seconds for writing the result (80 seconds with defaults). Header reading is limited to five seconds, request reading to ten seconds, and idle connections to sixty seconds. Graceful shutdown allows ten seconds before forcing connections closed; shutdown does not wait indefinitely for long analyses.

## Docker

```sh
make docker-build
make docker-run
```

Open <http://127.0.0.1:8080>. The Make target publishes the container on the host loopback address.

```sh
make docker-run HOST_PORT=8081 PAGE_TIMEOUT=45s ANALYSIS_TIMEOUT=90s
```

From another terminal:

```sh
make docker-logs
make docker-stop
```

The multi-stage Dockerfile uses `golang:1.26.11-bookworm` to run unit tests and build a static binary, then copies it and CA certificates into a `scratch` runtime. The process runs as UID/GID 65532. Race and integration tests are separate verification commands, not Docker build steps.

The Make target explicitly forwards timeout values into the container. For direct Docker usage:

```sh
docker run --rm --name web-analyzer \
  --stop-timeout 15 \
  -p 127.0.0.1:8080:8080 \
  -e PAGE_TIMEOUT=45s \
  -e ANALYSIS_TIMEOUT=90s \
  web-analyzer:local
```

This image has no shell. Container image tags are not immutable; pin a reviewed digest when stronger build reproducibility is required.

## HTTP interface and validation

| Method | Route | Behavior |
|---|---|---|
| GET, HEAD | `/` | URL form |
| POST | `/analyze` | Validate and analyze a single URL |
| GET, HEAD | `/static/style.css` | Embedded stylesheet |

The submission uses `application/x-www-form-urlencoded` and exactly one `url` field value. Responses are HTML; there is no JSON API or separate frontend service. Unsupported route methods receive 405, unknown paths receive 404.

Server validation requires a nonempty absolute HTTP(S) URL, a valid hostname and port, and no embedded credentials. URL lists and repeated field values are rejected. Input is limited to 2048 bytes and the form body to 8 KiB. Invalid input is preserved and escaped through `html/template`. Browser field validation supplements server checks.

## Architecture

```mermaid
flowchart TD
    Browser["Browser: one URL form"]
    Startup["cmd/web: configuration and HTTP server"]
    Routes["internal/web: routes and submission validation"]
    Admission["Admission: at most four active analyses"]
    Flow["Analysis orchestration: one overall deadline"]
    Fetch["internal/fetch: reusable HTTP client"]
    Policy["DNS, IP and redirect policy; direct approved-IP dialing"]
    Internet["Public websites"]
    Parser["internal/analyzer: parse once and extract findings"]
    Workers["Link checks: up to eight workers, first 200 destinations"]
    Render["Embedded templates: escaped results and explicit errors"]

    Startup -->|"Construct and configure"| Routes
    Browser -->|"GET / or POST /analyze"| Routes
    Routes -->|"Valid submission"| Admission
    Routes -->|"Invalid submission"| Render
    Admission -->|"Admitted"| Flow
    Admission -->|"Busy: 503"| Render
    Flow -->|"Fetch page"| Fetch
    Fetch --> Policy
    Policy -->|"Validated request"| Internet
    Fetch -->|"HTML body and final URL"| Parser
    Parser -->|"Document findings"| Flow
    Parser -->|"Unique destinations"| Workers
    Workers -->|"Check through the same client"| Fetch
    Workers -->|"Accessibility findings"| Flow
    Flow -->|"Findings or failure"| Render
    Render -->|"HTML response"| Browser
```

The diagram shows control and data flow within one Go process; boxes are not independently deployed services.

| Package | Responsibility |
|---|---|
| `cmd/web` | Environment configuration, client/handler wiring, server timeouts, structured logs and signal shutdown |
| `internal/web` | Routing, bounded form parsing, admission, orchestration, error status mapping and rendering |
| `internal/fetch` | Reusable transport, public-address policy, DNS/IP validation, redirects, TLS and bounded response reading |
| `internal/analyzer` | HTML findings, reference resolution, domain classification and concurrent link checking |

`handler.go` constructs the router and renders responses. `analyze.go` separates submission reading, admission, analysis execution and failure handling into smaller functions. The injected `PageFetcher` interface enables controlled tests; production supplies the safe fetch client.

### Key decisions

| Decision | Reason and trade-off |
|---|---|
| One submitted URL | Meets the input requirement; concurrency applies to discovered links |
| Server-rendered HTML and embedded CSS | Keeps deployment to one binary with no frontend build |
| Fetch the main document once and parse it once | Reuses one parsed tree for the required findings |
| Registrable-domain classification | Groups root domains and subdomains while respecting Public Suffix List hosting boundaries |
| Occurrence counts separate from unique destinations | Preserves document counts without repeatedly checking the same normalized URL |
| Bounded worker pool and four analysis slots | Limits active outbound work and rejects excess analyses immediately |
| Shared safe client for fetching and checking | Keeps address and redirect restrictions consistent |
| Validate DNS and dial approved addresses directly | Ties the connection to the validated address rather than resolving it again |
| Configurable deadlines | Allows slower sites while bounding resource use |
| Separate analyzer/upstream HTTP statuses | Explains our response without inventing a website response |
| No JavaScript execution or persistence | Keeps the requested scope small; browser-only content and challenges cannot be processed |

## Findings and assumptions

### HTML version

The parsed doctype determines the reported version. HTML5 includes `about:legacy-compat`. Missing and unrecognized declarations have separate findings. Tags and browser rendering behavior do not determine a version.

Supported legacy public declarations:

- HTML 4.01 Strict, Transitional and Frameset.
- XHTML 1.0 Strict, Transitional and Frameset.
- XHTML 1.1.

Recognition reports the declaration; it is not DTD validation. XHTML declarations are still parsed using an HTML parser, not an XML conformance validator. Input decoding currently assumes UTF-8.

### Title and headings

The first HTML title is extracted with normalized whitespace. An absent or empty title displays **No title found**. Title text is escaped. SVG title elements are not page titles.

All parsed H1–H6 elements count, including empty elements and elements hidden by CSS. All six levels appear, including zero counts. The application does not execute CSS or JavaScript.

### Internal and external links

Only HTTP(S) anchor references are included. Relative references use the final fetched URL and the first valid HTTP(S) base URL. A base applies to earlier anchors too; classification remains relative to the final fetched page's domain.

Internal links share a registrable domain, calculated with `publicsuffix.EffectiveTLDPlusOne`. For example, `en-gb.facebook.com`, `www.facebook.com` and `facebook.com` are internal to one another. `example.co.uk` and `other.co.uk` are external. Private suffixes are respected: `alice.github.io` and `bob.github.io` are external to one another.

Hostname comparison ignores case and a terminal DNS dot. IP literals are compared as addresses, including mapped IPv4 representations. When registrable-domain lookup fails, only an exact normalized hostname match is internal. Scheme and port differences do not affect classification. This rule is a counting convention, not proof of ownership or trust.

Counts represent occurrences. Accessibility checks use unique destinations with fragments removed and scheme/host lowercased. Paths and queries remain significant. Root-domain and subdomain URLs stay distinct destinations even when both are internal.

Empty, fragment-only, malformed and non-HTTP(S) references are excluded; anchors without `href` are ignored. A destination can be counted but later blocked by the network policy.

### Accessibility

Checks issue GET requests through the same safe client. Any content type can be accessible; final response bodies are closed without being downloaded.

- HTTP 200–399: accessible.
- HTTP 400–599, DNS, connection, TLS and individual check timeouts: inaccessible.
- Forbidden or invalid destinations: blocked.
- Destinations beyond the checking cap or overall deadline: unchecked.

The UI distinguishes unique inaccessible destinations from affected occurrences and displays destination results in document order. Partial checking retains document findings and uses HTTP 200 with an explicit incomplete-results message. Workers are joined before the handler returns.

### Login form heuristic

A descendant password input inside an HTML form indicates a likely login form. Hidden, disabled and nested inputs still count. Registration and password-reset forms can be false positives. JavaScript-generated forms, passwordless login and inputs associated only through the `form` attribute can be missed. No credentials are sent and no login is attempted.

## Network safeguards and limits

Only public HTTP(S) destinations are permitted. Literal addresses and all DNS answers are checked, including IPv4, IPv6, mapped and special-purpose addresses. Mixed public/disallowed DNS answers are rejected.

Connections dial approved addresses directly while preserving the original hostname for HTTP and TLS. Environment proxies are disabled, certificate verification remains enabled and every redirect is validated. Internal classification never bypasses this policy.

| Limit | Value |
|---|---:|
| Submitted URLs | 1 |
| URL length | 2048 bytes |
| Submitted form | 8 KiB |
| Main page request | 30s default, configurable |
| Overall analysis | 60s default, configurable |
| Decompressed main page body | 2 MiB |
| Redirects | At most 5 |
| Active analyses | 4 |
| Link workers per analysis | At most 8 |
| Checked unique destinations | First 200 |
| Individual link check | 5 seconds |

Browser cancellation propagates to work. Busy submissions receive 503 with `Retry-After: 5`. Limits bound each request; the service does not provide per-user quotas or distributed rate limiting.

## Errors and logging

Errors appear in one alert with a friendly explanation and a suggested next step. The analyzer HTTP status is included in that alert; a separate website status is included only when an HTTP response was actually received. There is no additional technical no-response message.

| Failure | Analyzer response | Upstream status |
|---|---|---|
| Invalid input | 400 Bad Request | No request made |
| Oversized form | 413 Request Entity Too Large | No request made |
| Unsupported form encoding | 415 Unsupported Media Type | No request made |
| Destination policy rejection | 403 Forbidden | None, or the last received redirect status |
| DNS, connection or TLS failure | 502 Bad Gateway | None, or a previous response status |
| Page request timeout | 504 Gateway Timeout | Only when a response was actually received |
| Upstream rejection | 502 Bad Gateway | Actual website status, such as 403 or 404 |
| Unsupported/oversized page | 502 Bad Gateway | Actual received status |
| Analysis deadline before findings are available | 504 Gateway Timeout | Actual received status, if available |
| Analysis capacity exhausted | 503 Service Unavailable | No request made |

A timeout during link checks can instead produce partial findings with HTTP 200. A browser-disconnected request is not rendered.

Some sites, including Elakiri in an observed request, can return Cloudflare browser challenges. The client does not execute JavaScript or complete interactive challenges. Increasing the timeout cannot fix an immediate HTTP rejection, and public sites may vary by IP, geography, cookies and time.

Structured `slog` logs record failure categories, received status codes, cause types and elapsed time. Full submitted URLs and raw outbound errors are not logged; diagnostic details are kept out of user-facing messages. The submitted URL remains visible in the form, and discovered destination URLs appear in link results. Successful findings omit submitted/final URL metadata, upstream status and content type; errors retain status details.

## Tests and coverage

```sh
make verify
make build
go mod verify
```

`make verify` checks formatting, runs vet and executes the race-enabled suite with the integration build tag. Individual targets are available:

```sh
make test
make test-race
make integration
make coverage
```

Unit tests use controlled fetchers/transports without real HTTP requests. Separate `integration`-tagged tests run actual HTTP/TLS fixtures on loopback, including redirects, gzip, certificate/hostname verification, cancellation, deadlines, size limits and body closure. Test-only DNS/dial mappings are confined to tests; production does not permit loopback fetching.

Regression coverage includes registrable-domain boundaries, Facebook subdomains, configurable timeout validation/enforcement, HTTP status rendering, escaping, routing, four-slot admission, cancellation and partial accessibility findings.

`make coverage` writes `coverage/unit.out` and `coverage/unit.html` using Go's default package instrumentation. For a module-wide report that also counts cross-package test execution:

```sh
mkdir -p coverage
go test -coverpkg=./... -covermode=atomic \
  -coverprofile=coverage/module.out -count=1 ./...
go tool cover -func=coverage/module.out
go tool cover -html=coverage/module.out -o coverage/module.html
```

On 2026-12-09, module-wide unit coverage measured **88.6% of statements** using Go 1.26.8. This excludes integration-tagged tests.

The HTML report identifies uncovered statements. Coverage percentages are aggregate statement measurements, not proof of branch completeness. Startup/shutdown wiring still benefits from automated subprocess tests. Recompute coverage after changes rather than relying on older snapshots.

## Manual acceptance and submission

1. Check the form and results at desktop and narrow-screen widths, including long URLs/titles, labels, keyboard focus and zero heading counts.
2. Confirm an ordinary public HTML URL returns all findings and a private destination is blocked.
3. Confirm error pages distinguish analyzer status from upstream status.
4. Check custom timeouts in startup logs and reject invalid configuration.
5. Rebuild Docker, verify public HTTPS fetching, then stop it cleanly.
6. Run the verification commands, review `git diff --check`, commit intended source/docs and confirm `git status --short` is clean.
7. Verify a fresh clone before submission; generated binaries and coverage files are not needed.

To preserve local Git history in an offline submission:

```sh
git bundle create ../webAnalyzer.bundle --all
git bundle verify ../webAnalyzer.bundle
```

A reviewer can restore it with `git clone webAnalyzer.bundle webAnalyzer`, then follow the build/run steps above. Pushing the existing branch to GitHub also preserves reachable history; no reinitialization or squashing is needed.

## Improvements

- Add subprocess tests for server startup and graceful shutdown.
- Expand remaining error and cancellation branches based on coverage review.
- Support character encodings beyond the current UTF-8 assumption.
- Improve login classification while retaining documented false positives/negatives.
- Maintain the special-purpose IP policy and Public Suffix List dependency as registries evolve.
- Add per-host request pacing and per-user quotas if deployed as a shared service.
- Add metrics/profiling when operational needs justify them.
- Consider optional JavaScript rendering as a separately scoped feature with equivalent network safeguards.
- Pin reviewed container image digests for stronger reproducibility.

Recursive crawling, authentication, JavaScript execution and persistent history remain outside the current scope.

## Development disclosure

AI assistance was used during development. The author remains responsible for reviewing the implementation, running verification and understanding the documented limitations.
