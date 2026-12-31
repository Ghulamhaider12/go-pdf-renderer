package services

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"renderer-service/constants"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"golang.org/x/sync/semaphore"
)

// Renderer turns document HTML into a PDF using headless Chrome.
//
// Two properties matter more than throughput here, because the output becomes
// a sealed legal record.
//
// Reproducibility: the browser version is pinned by the container image, fonts
// are bundled rather than resolved from the host, and the page cannot load
// anything over the network. The same snapshot therefore renders to the same
// layout today and in seven years, which is what makes a signature over it
// mean anything.
//
// Isolation: the HTML is user-authored. Every render gets its own Chrome
// process, torn down afterwards, so a document that corrupts or wedges the
// browser cannot affect the next one. That costs a process launch per request
// and is worth it at signing volumes.
type Renderer struct {
	chromePath string
	slots      *semaphore.Weighted
}

func NewRenderer() *Renderer {
	limit := int64(constants.MaxConcurrentRenders)
	if raw := os.Getenv(constants.EnvMaxConcurrentRenders); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	return &Renderer{
		chromePath: os.Getenv(constants.EnvChromePath),
		slots:      semaphore.NewWeighted(limit),
	}
}

// ErrBusy is returned when every render slot is occupied. The caller should
// retry rather than treat the document as unrenderable.
var ErrBusy = fmt.Errorf("renderer is at capacity")

// Result carries the PDF and what had to be ignored to produce it.
type Result struct {
	PDF          []byte
	BlockedURLs  []string
	IgnoredPage  []string
	DurationMill int64
}

// Render prints sanitized HTML to PDF at the given geometry.
func (r *Renderer) Render(ctx context.Context, document []byte, geometry PageGeometry) (*Result, error) {
	if !r.slots.TryAcquire(1) {
		return nil, ErrBusy
	}
	defer r.slots.Release(1)

	started := time.Now()

	allocatorCtx, cancelAllocator := chromedp.NewExecAllocator(ctx, r.allocatorOptions()...)
	defer cancelAllocator()

	browserCtx, cancelBrowser := chromedp.NewContext(allocatorCtx)
	defer cancelBrowser()

	timedCtx, cancelTimeout := context.WithTimeout(browserCtx, constants.RenderTimeout)
	defer cancelTimeout()

	// Start the browser before attaching the listener: the target does not
	// exist until now, and the executor the handler needs comes from it.
	startCtx, cancelStart := context.WithTimeout(timedCtx, constants.BrowserStartTimeout)
	defer cancelStart()
	if err := chromedp.Run(startCtx); err != nil {
		return nil, fmt.Errorf("start browser: %w", err)
	}

	blocked := &blockedURLs{}
	attachRequestBlocker(timedCtx, blocked)

	var pdf []byte
	err := chromedp.Run(timedCtx,
		// Fetch interception is what actually enforces "no network". Every
		// request the page makes is paused and refused unless it is a data:
		// URI, so a document cannot reach the metadata server, an internal
		// service, or anything else this container can route to.
		fetch.Enable(),

		// The snapshot is a static document; script can only do harm here.
		// Disabling execution also means the page cannot vary between renders
		// based on timing, randomness, or anything it could read.
		emulation.SetScriptExecutionDisabled(true),

		chromedp.Navigate("about:blank"),

		// The document is installed directly rather than navigated to, so no
		// URL is ever resolved and no origin is ever assumed.
		chromedp.ActionFunc(func(ctx context.Context) error {
			tree, err := page.GetFrameTree().Do(ctx)
			if err != nil {
				return fmt.Errorf("frame tree: %w", err)
			}
			return page.SetDocumentContent(tree.Frame.ID, string(document)).Do(ctx)
		}),

		chromedp.Sleep(constants.RenderSettleDelay),

		chromedp.ActionFunc(func(ctx context.Context) error {
			data, _, err := page.PrintToPDF().
				WithPrintBackground(true).
				WithPaperWidth(geometry.WidthInches).
				WithPaperHeight(geometry.HeightInches).
				WithMarginTop(geometry.MarginTop).
				WithMarginRight(geometry.MarginRight).
				WithMarginBottom(geometry.MarginBottom).
				WithMarginLeft(geometry.MarginLeft).
				WithScale(1.0).
				// The requested geometry wins over any @page rule in the
				// document: the caller froze those settings alongside the
				// content, and the document must not be able to override them.
				WithPreferCSSPageSize(false).
				WithDisplayHeaderFooter(false).
				Do(ctx)
			if err != nil {
				return err
			}
			pdf = data
			return nil
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("render: %w", err)
	}

	if len(pdf) == 0 {
		return nil, fmt.Errorf("chrome produced an empty document")
	}
	if len(pdf) > constants.MaxPDFBytes {
		return nil, fmt.Errorf("rendered document is %d bytes, over the %d byte limit",
			len(pdf), constants.MaxPDFBytes)
	}
	if !strings.HasPrefix(string(pdf[:minInt(4, len(pdf))]), "%PDF") {
		return nil, fmt.Errorf("chrome produced something that is not a PDF")
	}

	return &Result{
		PDF:          pdf,
		BlockedURLs:  blocked.list(),
		DurationMill: time.Since(started).Milliseconds(),
	}, nil
}

// allocatorOptions pins everything that could otherwise vary between renders.
func (r *Renderer) allocatorOptions() []chromedp.ExecAllocatorOption {
	options := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)

	if r.chromePath != "" {
		options = append(options, chromedp.ExecPath(r.chromePath))
	}

	options = append(options,
		// Chrome's own sandbox cannot nest inside the container runtime's.
		// The container boundary is the isolation that matters here, and
		// the page has neither script nor network in any case.
		chromedp.NoSandbox,
		chromedp.DisableGPU,
		chromedp.Flag("hide-scrollbars", true),
		chromedp.Flag("mute-audio", true),
		// /dev/shm is small in containers; without this Chrome crashes on
		// larger documents.
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.Flag("disable-extensions", true),
		chromedp.Flag("disable-background-networking", true),
		chromedp.Flag("disable-sync", true),
		chromedp.Flag("disable-default-apps", true),
		chromedp.Flag("no-first-run", true),
		chromedp.Flag("no-default-browser-check", true),

		// Determinism. Colour management, glyph hinting and subpixel
		// antialiasing all vary with the host otherwise, which would mean the
		// same document hashing differently on different machines.
		chromedp.Flag("force-color-profile", "srgb"),
		chromedp.Flag("font-render-hinting", "none"),
		chromedp.Flag("disable-lcd-text", true),
		chromedp.Flag("disable-remote-fonts", true),
		chromedp.Flag("run-all-compositor-stages-before-draw", true),
		chromedp.Flag("disable-partial-raster", true),
	)
	return options
}

// attachRequestBlocker refuses every request the page attempts.
func attachRequestBlocker(ctx context.Context, blocked *blockedURLs) {
	executor := chromedp.FromContext(ctx)

	chromedp.ListenTarget(ctx, func(event interface{}) {
		paused, ok := event.(*fetch.EventRequestPaused)
		if !ok {
			return
		}
		// Handled off the event loop: replying to an interception is itself a
		// CDP call, and blocking here would deadlock the listener.
		go func() {
			callCtx := cdp.WithExecutor(ctx, executor.Target)

			if allowedResourceURL(paused.Request.URL) {
				_ = fetch.ContinueRequest(paused.RequestID).Do(callCtx)
				return
			}
			blocked.add(paused.Request.URL)
			_ = fetch.FailRequest(paused.RequestID, network.ErrorReasonBlockedByClient).Do(callCtx)
		}()
	})
}

// allowedResourceURL permits only what travelled inside the snapshot.
func allowedResourceURL(url string) bool {
	lower := strings.ToLower(url)
	return strings.HasPrefix(lower, constants.DataURIScheme) || lower == "about:blank"
}

// blockedURLs records what a document tried to reach, for the render log.
// Bounded, because a hostile document could reference a great many of them.
type blockedURLs struct {
	mu   sync.Mutex
	urls []string
}

const maxRecordedBlocks = 20

func (b *blockedURLs) add(url string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.urls) >= maxRecordedBlocks {
		return
	}
	if len(url) > 200 {
		url = url[:200] + "…"
	}
	b.urls = append(b.urls, url)
}

func (b *blockedURLs) list() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.urls...)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
