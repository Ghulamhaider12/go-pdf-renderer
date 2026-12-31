package services

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func sanitizeString(t *testing.T, in string) string {
	t.Helper()
	out, err := Sanitize([]byte(in))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return string(out)
}

func TestSanitizeDropsExecutableElements(t *testing.T) {
	cases := map[string]string{
		"script":          `<p>keep</p><script>steal()</script>`,
		"iframe":          `<p>keep</p><iframe src="http://evil.test"></iframe>`,
		"object":          `<p>keep</p><object data="http://evil.test"></object>`,
		"embed":           `<p>keep</p><embed src="http://evil.test">`,
		"link stylesheet": `<link rel="stylesheet" href="http://evil.test/x.css"><p>keep</p>`,
		"base":            `<base href="http://evil.test/"><p>keep</p>`,
		"meta refresh":    `<meta http-equiv="refresh" content="0;url=http://evil.test"><p>keep</p>`,
	}
	for name, in := range cases {
		out := sanitizeString(t, in)
		if !strings.Contains(out, "keep") {
			t.Errorf("%s: visible content was lost: %s", name, out)
		}
		for _, banned := range []string{"steal()", "evil.test", "<iframe", "<script", "<object", "<embed", "<link", "<base", "<meta"} {
			if strings.Contains(out, banned) {
				t.Errorf("%s: %q survived sanitization: %s", name, banned, out)
			}
		}
	}
}

// The metadata server is the reason this matters: a document that could make
// the browser issue an arbitrary request is a credential-exfiltration path.
func TestSanitizeStripsRemoteResourceURLs(t *testing.T) {
	out := sanitizeString(t,
		`<img src="http://169.254.169.254/computeMetadata/v1/instance/service-accounts/default/token">`+
			`<img src="https://tracker.test/pixel.gif"><p>body</p>`)

	if strings.Contains(out, "169.254.169.254") || strings.Contains(out, "tracker.test") {
		t.Fatalf("a remote resource URL survived: %s", out)
	}
	if !strings.Contains(out, "body") {
		t.Fatalf("visible content was lost: %s", out)
	}
}

// An embedded image travelled inside the snapshot that was hashed, so it is
// part of the signed record and must survive.
func TestSanitizeKeepsDataURIImages(t *testing.T) {
	const dataURI = "data:image/png;base64,iVBORw0KGgo="
	out := sanitizeString(t, `<img src="`+dataURI+`">`)
	if !strings.Contains(out, dataURI) {
		t.Fatalf("an inline image was stripped: %s", out)
	}
}

func TestSanitizeStripsEventHandlers(t *testing.T) {
	out := sanitizeString(t, `<div onload="steal()" ONCLICK="steal()" onerror="x">text</div>`)
	for _, banned := range []string{"onload", "onclick", "ONCLICK", "onerror", "steal()"} {
		if strings.Contains(out, banned) {
			t.Fatalf("%q survived: %s", banned, out)
		}
	}
	if !strings.Contains(out, "text") {
		t.Fatalf("content lost: %s", out)
	}
}

func TestSanitizeStripsScriptSchemes(t *testing.T) {
	// Whitespace inside the scheme is accepted by browsers, so a plain prefix
	// check on the raw value is not enough.
	cases := []string{
		`<a href="javascript:steal()">x</a>`,
		`<a href="JaVaScRiPt:steal()">x</a>`,
		"<a href=\"java\nscript:steal()\">x</a>",
		`<a href="vbscript:steal()">x</a>`,
		`<a href="data:text/html,<script>steal()</script>">x</a>`,
	}
	for _, in := range cases {
		out := sanitizeString(t, in)
		if strings.Contains(strings.ToLower(out), "steal()") {
			t.Fatalf("script scheme survived in %q: %s", in, out)
		}
	}
}

// Ordinary links are resolved by whoever opens the PDF, not while printing,
// so they are not a render-time risk and should be preserved.
func TestSanitizeKeepsOrdinaryLinks(t *testing.T) {
	out := sanitizeString(t, `<a href="https://example.test/terms">Terms</a>`)
	if !strings.Contains(out, "https://example.test/terms") {
		t.Fatalf("a plain link was stripped: %s", out)
	}
}

// elementNames parses sanitized output and reports the tag names present.
//
// Asserting on the tree rather than on the output string is the whole point of
// parsing rather than pattern matching: "<scr<script>ipt>" contains the
// substring "<script" but parses to an unknown element that no browser
// executes, so a substring assertion reports a danger that is not there while
// still missing ones that are.
func elementNames(t *testing.T, document string) map[string]bool {
	t.Helper()
	root, err := html.Parse(strings.NewReader(document))
	if err != nil {
		t.Fatalf("could not re-parse sanitized output: %v", err)
	}
	found := map[string]bool{}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			found[strings.ToLower(n.Data)] = true
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return found
}

// Obfuscated markup must not survive as an executable element. It may well
// survive as inert text, which is fine and is what a browser does with it too.
func TestSanitizeHandlesNestedTagObfuscation(t *testing.T) {
	out := sanitizeString(t, `<scr<script>ipt>steal()</script><p>body</p>`)

	if elementNames(t, out)["script"] {
		t.Fatalf("a script element survived: %s", out)
	}
	if !strings.Contains(out, "body") {
		t.Fatalf("content lost: %s", out)
	}
}

// The same assertion, made structurally, for the elements that matter most.
func TestSanitizeLeavesNoExecutableElementsInTheTree(t *testing.T) {
	out := sanitizeString(t,
		`<script>a()</script><iframe src="x"></iframe><object></object>`+
			`<embed><link rel="stylesheet" href="x"><base href="x">`+
			`<form><input><button></button></form><p>body</p>`)

	present := elementNames(t, out)
	for _, banned := range []string{"script", "iframe", "object", "embed", "link", "base", "form", "input", "button"} {
		if present[banned] {
			t.Errorf("<%s> survived in the parsed tree: %s", banned, out)
		}
	}
	if !present["p"] {
		t.Errorf("document content was lost: %s", out)
	}
}

func TestAllowedResourceURL(t *testing.T) {
	allowed := []string{"data:image/png;base64,AAAA", "about:blank", "DATA:image/jpeg;base64,AAAA"}
	for _, url := range allowed {
		if !allowedResourceURL(url) {
			t.Errorf("%q should be allowed", url)
		}
	}
	blocked := []string{
		"http://169.254.169.254/computeMetadata/v1/",
		"https://example.test/font.woff2",
		"file:///etc/passwd",
		"ftp://example.test/x",
		"",
	}
	for _, url := range blocked {
		if allowedResourceURL(url) {
			t.Errorf("%q should be blocked", url)
		}
	}
}
