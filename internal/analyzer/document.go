package analyzer

import (
	"context"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

func (r Result) TitleDisplay() string {
	if r.Title == "" {
		return "No title found"
	}

	return r.Title
}

func inspectDocument(
	ctx context.Context,
	doc *html.Node,
	result *Result,
	pageURL *url.URL,
) error {
	titleFound := false

	links := linkCollector{
		pageURL: pageURL,
		baseURL: pageURL,
	}

	var visit func(*html.Node) error

	visit = func(node *html.Node) error {
		if err := ctx.Err(); err != nil {
			return err
		}

		links.collect(node)

		if !result.HasLoginForm && passwordInputInForm(node) {
			result.HasLoginForm = true
		}

		if node.Type == html.ElementNode &&
			node.Namespace == "" &&
			node.Data == "title" &&
			!titleFound {
			titleFound = true

			var text strings.Builder

			for child := node.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == html.TextNode {
					text.WriteString(child.Data)
				}
			}

			result.Title = strings.Join(
				strings.Fields(text.String()),
				" ",
			)
		}

		if node.Type == html.ElementNode &&
			node.Namespace == "" &&
			len(node.Data) == 2 &&
			node.Data[0] == 'h' &&
			node.Data[1] >= '1' &&
			node.Data[1] <= '6' {
			result.Headings[node.Data[1]-'1']++
		}

		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if err := visit(child); err != nil {
				return err
			}
		}

		return nil
	}

	if err := visit(doc); err != nil {
		return err
	}

	summary, err := links.summarize(ctx)
	if err != nil {
		return err
	}

	result.Links = summary

	return nil
}
