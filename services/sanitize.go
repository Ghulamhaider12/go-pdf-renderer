package services

import (
	"bytes"
	"strings"

	"renderer-service/constants"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Sanitize rewrites document HTML into something safe to open in a browser.
//
// This is defence in depth, not the primary control. The renderer already
// disables script execution and blocks every network request the page makes,
// so a surviving <script> could not run and a surviving remote <img> could not
// load. Stripping them here as well means a mistake in either of those layers
// is not immediately a way to run code, or to turn this service into a request
// proxy for whatever it can reach inside the network.
//
// The document is parsed rather than pattern-matched. Regex over HTML loses to
// the parser the browser actually uses — "<scr<script>ipt>" and friends — and
// what matters is what Chrome ends up with, not what the source string looks
// like.
func Sanitize(document []byte) ([]byte, error) {
	root, err := html.Parse(bytes.NewReader(document))
	if err != nil {
		return nil, err
	}

	sanitizeNode(root)

	var out bytes.Buffer
	if err := html.Render(&out, root); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// droppedElements are removed with their entire subtree.
//
// Script and its relatives execute. Iframe, frame, object, embed and applet
// load and render something this service never inspected. Link and base
// redirect resource resolution. Meta is dropped for http-equiv="refresh",
// which navigates; keeping charset would be harmless but is not worth the
// special case, since the parser has already decoded the document by now.
var droppedElements = map[atom.Atom]bool{
	atom.Script:   true,
	atom.Iframe:   true,
	atom.Frame:    true,
	atom.Frameset: true,
	atom.Object:   true,
	atom.Embed:    true,
	atom.Applet:   true,
	atom.Link:     true,
	atom.Base:     true,
	atom.Meta:     true,
	atom.Form:     true,
	atom.Input:    true,
	atom.Button:   true,
	atom.Textarea: true,
	atom.Select:   true,
}

// urlAttributes name attributes whose value causes a fetch.
var urlAttributes = map[string]bool{
	"src":         true,
	"srcset":      true,
	"poster":      true,
	"data":        true,
	"background":  true,
	"formaction":  true,
	"xlink:href":  true,
	"action":      true,
	"cite":        true,
	"longdesc":    true,
	"profile":     true,
	"usemap":      true,
	"codebase":    true,
	"archive":     true,
	"manifest":    true,
	"ping":        true,
	"imagesrcset": true,
}

func sanitizeNode(node *html.Node) {
	var next *html.Node
	for child := node.FirstChild; child != nil; child = next {
		next = child.NextSibling

		if child.Type == html.ElementNode && droppedElements[child.DataAtom] {
			node.RemoveChild(child)
			continue
		}
		// Elements the parser did not recognise carry no DataAtom, so match
		// the tag name too — "SCRIPT" and namespaced variants land here.
		if child.Type == html.ElementNode && child.DataAtom == 0 {
			if name := strings.ToLower(strings.TrimPrefix(child.Data, "svg:")); droppedByName(name) {
				node.RemoveChild(child)
				continue
			}
		}

		if child.Type == html.ElementNode {
			child.Attr = sanitizeAttributes(child.Attr)
		}
		sanitizeNode(child)
	}
}

func droppedByName(name string) bool {
	switch name {
	case "script", "iframe", "frame", "frameset", "object", "embed", "applet",
		"link", "base", "meta", "form", "input", "button", "textarea", "select":
		return true
	}
	return false
}

func sanitizeAttributes(attrs []html.Attribute) []html.Attribute {
	kept := attrs[:0]
	for _, attr := range attrs {
		key := strings.ToLower(attr.Key)

		// Event handlers. With script execution disabled these are inert, but
		// they are also never legitimate in a frozen document.
		if strings.HasPrefix(key, "on") {
			continue
		}
		// srcdoc renders an entire nested document that never passed through
		// this function.
		if key == "srcdoc" {
			continue
		}

		if urlAttributes[key] || key == "href" {
			value, ok := sanitizeURL(key, attr.Val)
			if !ok {
				continue
			}
			attr.Val = value
		}

		kept = append(kept, attr)
	}
	return kept
}

// sanitizeURL decides what a URL-bearing attribute may keep.
//
// Anything that loads during rendering is restricted to data: URIs, so every
// byte that reaches the page came from the snapshot that was hashed. An href
// is different: a link is resolved by whoever opens the PDF, not while
// printing, so ordinary web links survive and only script-bearing schemes go.
func sanitizeURL(key, value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	lower := strings.ToLower(trimmed)

	// Strip whitespace and control characters before matching a scheme:
	// "java\nscript:" is a scheme the browser accepts and a naive prefix test
	// does not.
	compact := strings.Map(func(r rune) rune {
		if r <= ' ' {
			return -1
		}
		return r
	}, lower)

	for _, scheme := range []string{"javascript:", "vbscript:", "data:text/html", "data:application"} {
		if strings.HasPrefix(compact, scheme) {
			return "", false
		}
	}

	if key == "href" {
		return trimmed, true
	}
	if strings.HasPrefix(compact, constants.DataURIScheme) {
		return trimmed, true
	}
	// A remote resource cannot load anyway. Dropping the attribute makes the
	// result deterministic — a missing image every time, rather than one that
	// depends on whether a block rule fired first.
	return "", false
}
