package web

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"html/template"
	"log/slog"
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

// PageFetcher permits controlled tests without weakening production network policy.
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
	ResponseStatus int
	ResponseText   string
	FetchFailed    bool
	AnalysisFailed bool
}

type application struct {
	logger  *slog.Logger
	fetcher PageFetcher
	timeout time.Duration
	active  chan struct{}
	page    *template.Template
	css     []byte
}

func NewHandler(logger *slog.Logger, fetcher PageFetcher) (http.Handler, error) {
	return NewHandlerWithTimeout(logger, fetcher, analysisTimeout)
}

// NewHandlerWithTimeout applies one deadline to fetching, parsing and link checks.
func NewHandlerWithTimeout(logger *slog.Logger, fetcher PageFetcher, timeout time.Duration) (http.Handler, error) {
	if timeout <= 0 {
		return nil, fmt.Errorf("analysis timeout must be greater than zero")
	}
	return newHandler(logger, fetcher, timeout)
}

func newHandler(logger *slog.Logger, fetcher PageFetcher, timeout time.Duration) (http.Handler, error) {
	page, err := template.ParseFS(assets, "templates/page.html")
	if err != nil {
		return nil, err
	}
	css, err := assets.ReadFile("static/style.css")
	if err != nil {
		return nil, err
	}
	app := &application{
		logger: logger, fetcher: fetcher, timeout: timeout,
		active: make(chan struct{}, maxActiveAnalyses), page: page, css: css,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", app.home)
	mux.HandleFunc("GET /static/style.css", app.stylesheet)
	mux.HandleFunc("POST /analyze", app.analyze)
	return mux, nil
}

func (app *application) home(w http.ResponseWriter, r *http.Request) {
	app.render(w, http.StatusOK, pageData{})
}

func (app *application) stylesheet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if _, err := w.Write(app.css); err != nil {
		app.logger.Debug("writing stylesheet failed", "error", err)
	}
}

func (app *application) render(w http.ResponseWriter, status int, data pageData) {
	data.ResponseStatus = status
	data.ResponseText = http.StatusText(status)
	var body bytes.Buffer
	if err := app.page.ExecuteTemplate(&body, "page.html", data); err != nil {
		app.logger.Error("rendering page failed", "error", err)
		http.Error(w, "500 Internal Server Error: Unable to display the page.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if _, err := body.WriteTo(w); err != nil {
		app.logger.Debug("writing response failed", "error", err)
	}
}
