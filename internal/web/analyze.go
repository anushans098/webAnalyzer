package web

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"time"

	"webAnalyzer/internal/analyzer"
	"webAnalyzer/internal/fetch"
)

func (app *application) analyze(w http.ResponseWriter, r *http.Request) {
	data, status := readSubmission(w, r)
	if status != http.StatusOK {
		app.render(w, status, data)
		return
	}
	if !app.acquireAnalysis() {
		w.Header().Set("Retry-After", "5")
		data.Error = "The analyzer is busy. Please try again shortly."
		app.render(w, http.StatusServiceUnavailable, data)
		return
	}
	defer app.releaseAnalysis()
	ctx, cancel := context.WithTimeout(r.Context(), app.timeout)
	defer cancel()
	data, status = app.analyzePage(ctx, data)
	// A canceled browser request must not receive a rendered response.
	if r.Context().Err() != nil {
		return
	}
	app.render(w, status, data)
}

func readSubmission(w http.ResponseWriter, r *http.Request) (pageData, int) {
	var data pageData
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" {
		data.Error = "Submit the URL using the page form."
		return data, http.StatusUnsupportedMediaType
	}
	if err := r.ParseForm(); err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			data.Error = "The submitted form is too large."
			return data, http.StatusRequestEntityTooLarge
		}
		data.Error = "Unable to read the submitted form."
		return data, http.StatusBadRequest
	}
	values := r.PostForm["url"]
	if len(values) > 0 {
		data.URL = values[0]
	}
	if len(values) != 1 {
		data.Error = "Submit exactly one URL."
		data.InputInvalid = true
		return data, http.StatusBadRequest
	}
	if _, err := validateURL(data.URL); err != nil {
		data.Error = err.Error()
		data.InputInvalid = true
		return data, http.StatusBadRequest
	}
	return data, http.StatusOK
}

func (app *application) acquireAnalysis() bool {
	select {
	case app.active <- struct{}{}:
		return true
	default:
		return false
	}
}

func (app *application) releaseAnalysis() { <-app.active }

func (app *application) analyzePage(ctx context.Context, data pageData) (pageData, int) {
	started := time.Now()
	page, err := app.fetcher.Fetch(ctx, data.URL)
	if err != nil {
		if ctx.Err() == context.Canceled {
			return data, http.StatusGatewayTimeout
		}
		return app.fetchFailure(data, err, started)
	}
	result, err := analyzer.Analyze(ctx, page.Body, page.FinalURL)
	if err != nil {
		if ctx.Err() == context.Canceled {
			return data, http.StatusGatewayTimeout
		}
		return app.analysisFailure(data, page, err, started)
	}
	checks := analyzer.CheckLinks(ctx, app.fetcher, result.Links.Destinations)
	data.Page = page
	data.Analysis = &result
	data.Checks = &checks
	return data, http.StatusOK
}

func (app *application) fetchFailure(data pageData, err error, started time.Time) (pageData, int) {
	var problem *fetch.Error
	if !errors.As(err, &problem) {
		kind := fetch.Network
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			kind = fetch.Timeout
		case errors.Is(err, context.Canceled):
			kind = fetch.Canceled
		}
		problem = &fetch.Error{Kind: kind, Cause: err}
	}
	data.Error = problem.Error()
	data.FetchFailed = true
	data.UpstreamStatus = problem.StatusCode
	data.UpstreamText = http.StatusText(problem.StatusCode)
	// Do not log raw outbound errors or submitted URLs.
	app.logger.Warn("page fetch failed",
		"kind", problem.Kind,
		"upstream_status", problem.StatusCode,
		"cause_type", problem.DiagnosticType(),
		"duration", time.Since(started),
	)
	return data, fetchErrorStatus(problem.Kind)
}

func fetchErrorStatus(kind fetch.Kind) int {
	switch kind {
	case fetch.InvalidURL:
		return http.StatusBadRequest
	case fetch.Blocked:
		return http.StatusForbidden
	case fetch.Timeout, fetch.Canceled:
		return http.StatusGatewayTimeout
	default:
		return http.StatusBadGateway
	}
}

func (app *application) analysisFailure(data pageData, page *fetch.Page, err error, started time.Time) (pageData, int) {
	data.Error = "Unable to parse the fetched HTML."
	data.AnalysisFailed = true
	data.UpstreamStatus = page.StatusCode
	data.UpstreamText = http.StatusText(page.StatusCode)
	status := http.StatusBadGateway
	if errors.Is(err, context.DeadlineExceeded) {
		data.Error = "The analysis timed out."
		status = http.StatusGatewayTimeout
	}
	app.logger.Warn("HTML analysis failed",
		"upstream_status", page.StatusCode,
		"duration", time.Since(started),
	)
	return data, status
}
