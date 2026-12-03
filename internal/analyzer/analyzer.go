package analyzer

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/url"

	"golang.org/x/net/html"
)

type DoctypeStatus string

const (
	Recognized   DoctypeStatus = "recognized"
	Missing      DoctypeStatus = "missing"
	Unrecognized DoctypeStatus = "unrecognized"
)

type DoctypeFinding struct {
	Status   DoctypeStatus
	Version  string
	Name     string
	PublicID string
	SystemID string
}

func (f DoctypeFinding) Display() string {
	switch f.Status {
	case Recognized:
		return f.Version
	case Missing:
		return "Unknown / no doctype"
	default:
		return "Unrecognized doctype"
	}
}

//type Result struct {
//	HTMLVersion DoctypeFinding
//}

type Result struct {
	HTMLVersion  DoctypeFinding
	Title        string
	Headings     [6]int
	Links        LinkSummary
	HasLoginForm bool
}

var legacyVersions = map[string]string{
	"-//W3C//DTD HTML 4.01//EN":              "HTML 4.01 Strict",
	"-//W3C//DTD HTML 4.01 Transitional//EN": "HTML 4.01 Transitional",
	"-//W3C//DTD HTML 4.01 Frameset//EN":     "HTML 4.01 Frameset",
	"-//W3C//DTD XHTML 1.0 Strict//EN":       "XHTML 1.0 Strict",
	"-//W3C//DTD XHTML 1.0 Transitional//EN": "XHTML 1.0 Transitional",
	"-//W3C//DTD XHTML 1.0 Frameset//EN":     "XHTML 1.0 Frameset",
	"-//W3C//DTD XHTML 1.1//EN":              "XHTML 1.1",
}

func Analyze(
	ctx context.Context,
	body []byte,
	finalURL string,
) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	pageURL, err := url.Parse(finalURL)
	if err != nil ||
		!validHTTPURL(pageURL) ||
		pageURL.User != nil {
		return Result{}, fmt.Errorf(
			"analysis requires an absolute HTTP(S) page URL without credentials",
		)
	}

	reader := contextReader{
		ctx:    ctx,
		reader: bytes.NewReader(body),
	}

	doc, err := html.Parse(reader)
	if err != nil {
		return Result{}, fmt.Errorf("parse HTML: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	result := Result{
		HTMLVersion: inspectDoctype(doc),
	}

	if err := inspectDocument(
		ctx,
		doc,
		&result,
		pageURL,
	); err != nil {
		return Result{}, err
	}

	return result, nil
}

func inspectDoctype(doc *html.Node) DoctypeFinding {
	for node := doc.FirstChild; node != nil; node = node.NextSibling {
		if node.Type != html.DoctypeNode {
			continue
		}

		finding := DoctypeFinding{
			Status: Unrecognized,
			Name:   node.Data,
		}

		for _, attr := range node.Attr {
			switch attr.Key {
			case "public":
				finding.PublicID = attr.Val
			case "system":
				finding.SystemID = attr.Val
			}
		}

		if node.Data != "html" {
			return finding
		}

		plainHTML5 := len(node.Attr) == 0

		legacyCompatibleHTML5 := len(node.Attr) == 1 &&
			node.Attr[0].Key == "system" &&
			finding.SystemID == "about:legacy-compat"

		if plainHTML5 || legacyCompatibleHTML5 {
			finding.Status = Recognized
			finding.Version = "HTML5"
			return finding
		}

		if version, ok := legacyVersions[finding.PublicID]; ok {
			finding.Status = Recognized
			finding.Version = version
		}

		return finding
	}

	return DoctypeFinding{
		Status: Missing,
	}
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}

	return r.reader.Read(p)
}
