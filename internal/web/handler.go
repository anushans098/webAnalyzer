package web

import (
	"bytes"
	"embed"
	"errors"
	"html/template"
	"log/slog"
	"mime"
	"net/http"
)

//go:embed templates/page.html static/style.css
var assets embed.FS

const maxFormBytes int64 = 8 * 1024

type pageData struct {
	URL      string
	Error    string
	Accepted bool
}

func NewHandler(logger *slog.Logger) (http.Handler, error) {

	page, err := template.ParseFS(assets, "templates/page.html")
	if err != nil {
		return nil, err
	}

	css, err := assets.ReadFile("static/style.css")
	if err != nil {
		return nil, err
	}

	render := func(w http.ResponseWriter, status int, data pageData) {
		// Render before writing headers so template failure can return HTTP 500.
		var body bytes.Buffer

		if err := page.ExecuteTemplate(&body, "page.html", data); err != nil {
			logger.Error("rendering page failed", "error", err)
			http.Error(w, "Unable to display the page.", http.StatusInternalServerError)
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

	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		render(w, http.StatusOK, pageData{})
	})

	mux.HandleFunc("GET /static/style.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")

		if _, err := w.Write(css); err != nil {
			logger.Debug("writing stylesheet failed", "error", err)
		}
	})

	mux.HandleFunc("POST /analyze", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)

		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/x-www-form-urlencoded" {
			render(w, http.StatusUnsupportedMediaType, pageData{
				Error: "Submit the URL using the page form.",
			})
			return
		}

		if err := r.ParseForm(); err != nil {
			var sizeError *http.MaxBytesError

			if errors.As(err, &sizeError) {
				render(w, http.StatusRequestEntityTooLarge, pageData{
					Error: "The submitted form is too large.",
				})
				return
			}

			render(w, http.StatusBadRequest, pageData{
				Error: "Unable to read the submitted form.",
			})
			return
		}

		// PostForm reads body fields only; query parameters are not form input.
		values := r.PostForm["url"]

		data := pageData{}
		if len(values) > 0 {
			data.URL = values[0]
		}

		if len(values) != 1 {
			data.Error = "Submit exactly one URL."
			render(w, http.StatusBadRequest, data)
			return
		}

		if _, err := validateURL(data.URL); err != nil {
			data.Error = err.Error()
			render(w, http.StatusBadRequest, data)
			return
		}

		data.Accepted = true
		render(w, http.StatusOK, data)
	})

	return mux, nil
}
