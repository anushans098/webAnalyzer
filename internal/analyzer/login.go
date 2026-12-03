package analyzer

import (
	"strings"

	"golang.org/x/net/html"
)

// This is a containment heuristic, not proof of authentication functionality.
func passwordInputInForm(node *html.Node) bool {
	if node.Type != html.ElementNode ||
		node.Namespace != "" ||
		node.Data != "input" {
		return false
	}

	inputType, ok := attribute(node, "type")
	if !ok || strings.ToLower(inputType) != "password" {
		return false
	}

	for parent := node.Parent; parent != nil; parent = parent.Parent {
		if parent.Type == html.ElementNode &&
			parent.Namespace == "" &&
			parent.Data == "form" {
			return true
		}
	}

	return false
}
