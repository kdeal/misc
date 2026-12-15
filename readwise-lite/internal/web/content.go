package web

import (
	"html/template"
	"strings"

	"golang.org/x/net/html"
)

// Rebuild a text-only reading view from a small vocabulary. Never copy Reader
// markup, attributes, URLs, or raw text into the trusted template fragment.
func readingView(source string) (template.HTML, error) {
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return "", err
	}
	var out strings.Builder
	hasText := false
	var render func(*html.Node)
	render = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			hasText = hasText || strings.TrimSpace(n.Data) != ""
			out.WriteString(html.EscapeString(n.Data))
			return
		case html.ElementNode:
			if n.Namespace != "" {
				return
			}
			switch n.Data {
			case "head", "script", "style", "noscript", "template", "iframe", "object", "form", "button", "textarea", "select":
				return
			case "br", "hr":
				out.WriteString("<" + n.Data + ">")
				return
			case "p", "div", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote",
				"ul", "ol", "li", "dl", "dt", "dd", "pre", "code", "b", "strong",
				"i", "em", "sub", "sup", "s", "figcaption", "section", "tr", "td", "th", "table":
				out.WriteString("<" + n.Data + ">")
				defer out.WriteString("</" + n.Data + ">")
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			render(child)
		}
	}
	render(doc)
	if !hasText {
		return "", nil
	}
	return template.HTML(out.String()), nil
}
