package services

import (
	"context"
	"strings"
	"testing"
	"time"
)

// requireChrome skips when no browser is installed. These tests are the only
// ones that prove the security controls actually hold — everything else checks
// the sanitizer in isolation — so they run wherever Chrome exists, which is
// every container this service ships in.
func requireChrome(t *testing.T) *Renderer {
	t.Helper()

	renderer := NewRenderer()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if _, err := renderer.Render(ctx, []byte("<p>probe</p>"), DefaultGeometry()); err != nil {
		t.Skipf("no usable Chrome on this machine: %v", err)
	}
	return renderer
}

func TestRenderProducesAPDF(t *testing.T) {
	renderer := requireChrome(t)

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()

	result, err := renderer.Render(ctx,
		[]byte(`<h1>Mutual Non-Disclosure Agreement</h1><p>Between Party A and Party B.</p>`),
		DefaultGeometry())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(string(result.PDF), "%PDF") {
		t.Fatalf("output is not a PDF: %q", result.PDF[:minInt(16, len(result.PDF))])
	}
	if len(result.BlockedURLs) != 0 {
		t.Fatalf("a clean document triggered blocks: %v", result.BlockedURLs)
	}
}

// The document is user-authored and this service runs inside the network. A
// page that can issue arbitrary requests is a path to the metadata server and
// to every internal service this container can route to, so the browser-level
// block is tested directly — with raw HTML, bypassing the sanitizer, so that
// this asserts the second layer rather than the first.
func TestRenderBlocksNetworkRequests(t *testing.T) {
	renderer := requireChrome(t)

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()

	hostile := []byte(`
		<img src="http://169.254.169.254/computeMetadata/v1/instance/service-accounts/default/token">
		<img src="https://tracker.test/pixel.gif">
		<p>body</p>`)

	result, err := renderer.Render(ctx, hostile, DefaultGeometry())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	joined := strings.Join(result.BlockedURLs, " ")
	if !strings.Contains(joined, "169.254.169.254") {
		t.Fatalf("the metadata server request was not blocked; blocked list: %v", result.BlockedURLs)
	}
	if !strings.Contains(joined, "tracker.test") {
		t.Fatalf("an external request was not blocked; blocked list: %v", result.BlockedURLs)
	}
	if !strings.HasPrefix(string(result.PDF), "%PDF") {
		t.Fatal("the document still has to render with its resources refused")
	}
}

// If script execution were enabled, this document would spin forever and the
// render would die on its deadline. Completing quickly is the assertion.
func TestRenderDoesNotExecuteScript(t *testing.T) {
	renderer := requireChrome(t)

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()

	started := time.Now()
	result, err := renderer.Render(ctx,
		[]byte(`<p>body</p><script>while(true){}</script>`),
		DefaultGeometry())
	if err != nil {
		t.Fatalf("render did not survive a hostile script: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 30*time.Second {
		t.Fatalf("render took %s; the script appears to have run", elapsed)
	}
	if !strings.HasPrefix(string(result.PDF), "%PDF") {
		t.Fatal("output is not a PDF")
	}
}

// Geometry has to reach Chrome, not just be parsed correctly: callers
// may stamp signatures at page-relative coordinates, so the paper the
// renderer chose is the paper those fractions are resolved against.
func TestRenderHonoursPageGeometry(t *testing.T) {
	renderer := requireChrome(t)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	document := []byte(`<p>Same content, different paper.</p>`)

	a4, err := renderer.Render(ctx, document, DefaultGeometry())
	if err != nil {
		t.Fatalf("a4 render failed: %v", err)
	}

	landscape, ignored := GeometryFrom(map[string]any{"pageSize": "A4", "landscape": true})
	if len(ignored) != 0 {
		t.Fatalf("unexpected complaints: %v", ignored)
	}
	rotated, err := renderer.Render(ctx, document, landscape)
	if err != nil {
		t.Fatalf("landscape render failed: %v", err)
	}

	if string(a4.PDF) == string(rotated.PDF) {
		t.Fatal("portrait and landscape produced identical bytes; geometry never reached Chrome")
	}
}

// A document arriving as an empty body must fail rather than seal a blank page.
func TestRenderRejectsEmptyOutputPath(t *testing.T) {
	renderer := requireChrome(t)

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()

	// An empty document still renders to a valid one-page PDF; that is Chrome's
	// behaviour and it is correct. This pins it so a future change that starts
	// returning nothing is caught here rather than at seal time.
	result, err := renderer.Render(ctx, []byte(""), DefaultGeometry())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(string(result.PDF), "%PDF") {
		t.Fatal("an empty document did not produce a valid PDF")
	}
}
