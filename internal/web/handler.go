package web

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"mime"
	"net/http"
	"time"
	"webAnalyzer/internal/analyzer"
	"webAnalyzer/internal/fetch"
)

//go:embed templates/page.html static/style.css
var assets embed.FS

const (
	maxFormBytes      int64 = 8 * 1024
	analysisTimeout         = 60 * time.Second
	maxActiveAnalyses       = 4
)

// Production supplies *fetch.Client.
// Tests supply controlled results without network requests.
type PageFetcher interface {
	Fetch(context.Context, string) (*fetch.Page, error)
	Check(context.Context, string) (int, error)
}

type pageData struct {
	URL            string
	Error          string
	InputInvalid   bool
	Page           *fetch.Page
	Analysis       *analyzer.Result
	Checks         *analyzer.AccessibilitySummary
	UpstreamStatus int
	UpstreamText   string
	FetchFailed    bool
	AnalysisFailed bool
}

func NewHandler(
	logger *slog.Logger,
	fetcher PageFetcher,
) (http.Handler, error) {
	return NewHandlerWithTimeout(logger, fetcher, analysisTimeout)
}

// NewHandlerWithTimeout applies one deadline to fetching, parsing,
// and checking the discovered links.
func NewHandlerWithTimeout(
	logger *slog.Logger,
	fetcher PageFetcher,
	timeout time.Duration,
) (http.Handler, error) {
	if timeout <= 0 {
		return nil, fmt.Errorf("analysis timeout must be greater than zero")
	}

	return newHandler(logger, fetcher, timeout)
}

func newHandler(
	logger *slog.Logger,
	fetcher PageFetcher,
	timeout time.Duration,
) (http.Handler, error) {
	// Shared across all requests handled by this router.
	active := make(chan struct{}, maxActiveAnalyses)

	page, err := template.ParseFS(assets, "templates/page.html")
	if err != nil {
		return nil, err
	}

	css, err := assets.ReadFile("static/style.css")
	if err != nil {
		return nil, err
	}

	render := func(
		w http.ResponseWriter,
		status int,
		data pageData,
	) {
		var body bytes.Buffer

		if err := page.ExecuteTemplate(
			&body,
			"page.html",
			data,
		); err != nil {
			logger.Error("rendering page failed", "error", err)
			http.Error(
				w,
				"Unable to display the page.",
				http.StatusInternalServerError,
			)
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)

		if _, err := body.WriteTo(w); err != nil {
			logger.Debug("writing response failed", "error", err)
		}
	}

	mux := http.NewServeMux()

	mux.HandleFunc(
		"GET /{$}",
		func(w http.ResponseWriter, r *http.Request) {
			render(w, http.StatusOK, pageData{})
		},
	)

	mux.HandleFunc(
		"GET /static/style.css",
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(
				"Content-Type",
				"text/css; charset=utf-8",
			)
			w.Header().Set("X-Content-Type-Options", "nosniff")

			if _, err := w.Write(css); err != nil {
				logger.Debug(
					"writing stylesheet failed",
					"error",
					err,
				)
			}
		},
	)

	mux.HandleFunc(
		"POST /analyze",
		func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)

			mediaType, _, err := mime.ParseMediaType(
				r.Header.Get("Content-Type"),
			)
			if err != nil ||
				mediaType != "application/x-www-form-urlencoded" {
				render(w, http.StatusUnsupportedMediaType, pageData{
					Error: "Submit the URL using the page form.",
				})
				return
			}

			if err := r.ParseForm(); err != nil {
				var sizeError *http.MaxBytesError

				if errors.As(err, &sizeError) {
					render(
						w,
						http.StatusRequestEntityTooLarge,
						pageData{
							Error: "The submitted form is too large.",
						},
					)
					return
				}

				render(w, http.StatusBadRequest, pageData{
					Error: "Unable to read the submitted form.",
				})
				return
			}

			values := r.PostForm["url"]

			data := pageData{}
			if len(values) > 0 {
				data.URL = values[0]
			}

			if len(values) != 1 {
				data.Error = "Submit exactly one URL."
				data.InputInvalid = true
				render(w, http.StatusBadRequest, data)
				return
			}

			if _, err := validateURL(data.URL); err != nil {
				data.Error = err.Error()
				data.InputInvalid = true
				render(w, http.StatusBadRequest, data)
				return
			}

			// Acquire immediately or reject. Do not queue unlimited work.
			select {
			case active <- struct{}{}:
				defer func() {
					<-active
				}()

			default:
				w.Header().Set("Retry-After", "5")
				data.Error = "The analyzer is busy. Please try again shortly."
				render(w, http.StatusServiceUnavailable, data)
				return
			}

			ctx, cancel := context.WithTimeout(
				r.Context(),
				timeout,
			)
			defer cancel()

			started := time.Now()

			result, err := fetcher.Fetch(ctx, data.URL)
			if err != nil {
				// The browser has disconnected or canceled its request.
				if r.Context().Err() != nil {
					return
				}

				var problem *fetch.Error

				if !errors.As(err, &problem) {
					problem = &fetch.Error{
						Kind:  fetch.Network,
						Cause: err,
					}
				}

				data.Error = problem.Error()
				data.FetchFailed = true
				data.UpstreamStatus = problem.StatusCode
				data.UpstreamText = http.StatusText(problem.StatusCode)

				// Do not log raw errors or submitted URLs.
				logger.Warn(
					"page fetch failed",
					"kind", problem.Kind,
					"upstream_status", problem.StatusCode,
					"cause_type", problem.DiagnosticType(),
					"duration", time.Since(started),
				)

				status := http.StatusBadGateway

				switch problem.Kind {
				case fetch.InvalidURL:
					status = http.StatusBadRequest

				case fetch.Blocked:
					status = http.StatusForbidden

				case fetch.Timeout, fetch.Canceled:
					status = http.StatusGatewayTimeout
				}

				render(w, status, data)
				return
			}

			analysis, err := analyzer.Analyze(
				ctx,
				result.Body,
				result.FinalURL,
			)
			if err != nil {
				if r.Context().Err() != nil {
					return
				}

				data.Error = "Unable to parse the fetched HTML."
				data.AnalysisFailed = true
				data.UpstreamStatus = result.StatusCode
				data.UpstreamText = http.StatusText(result.StatusCode)

				status := http.StatusBadGateway

				if errors.Is(err, context.DeadlineExceeded) {
					data.Error = "The analysis timed out."
					status = http.StatusGatewayTimeout
				}

				logger.Warn(
					"HTML analysis failed",
					"upstream_status", result.StatusCode,
					"duration", time.Since(started),
				)

				render(w, status, data)
				return
			}

			//data.Page = result
			//data.Analysis = &analysis
			//
			//render(w, http.StatusOK, data)
			checks := analyzer.CheckLinks(
				ctx,
				fetcher,
				analysis.Links.Destinations,
			)

			if r.Context().Err() != nil {
				return
			}

			data.Page = result
			data.Analysis = &analysis
			data.Checks = &checks

			render(w, http.StatusOK, data)
		},
	)

	return mux, nil
}
