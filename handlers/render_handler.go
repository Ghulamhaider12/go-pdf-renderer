package handlers

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"renderer-service/constants"
	"renderer-service/services"
	"renderer-service/utils"

	"github.com/gin-gonic/gin"
)

type RenderHandler struct {
	renderer *services.Renderer
}

func NewRenderHandler(renderer *services.Renderer) *RenderHandler {
	return &RenderHandler{renderer: renderer}
}

// renderRequest is the public contract of POST /render. Callers depend on
// the field names, so they must not drift.
type renderRequest struct {
	Content      string         `json:"content"      binding:"required"`
	ContentType  string         `json:"content_type"`
	ContentHash  string         `json:"content_hash"`
	PageSettings map[string]any `json:"page_settings"`
}

// Render turns one frozen snapshot into a PDF.
func (h *RenderHandler) Render(c *gin.Context) {
	logger := utils.GetLogger()

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, constants.MaxRequestBodySize)

	var req renderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "invalid_request",
			"message": err.Error(),
		})
		return
	}

	if contentType := strings.TrimSpace(req.ContentType); contentType != "" &&
		!strings.HasPrefix(contentType, constants.ContentTypeHTML) {
		c.JSON(http.StatusUnsupportedMediaType, gin.H{
			"error":   "unsupported_content_type",
			"message": "this renderer only accepts " + constants.ContentTypeHTML,
		})
		return
	}

	// The caller sends the hash it recorded when the document was frozen.
	// Checking it here means content corrupted in transit is refused rather
	// than rendered, sealed, and signed over.
	if req.ContentHash != "" {
		sum := sha256.Sum256([]byte(req.Content))
		if !strings.EqualFold(hex.EncodeToString(sum[:]), req.ContentHash) {
			logger.Error().
				Str(constants.LogFieldContentHash, req.ContentHash).
				Msg("Content does not match its declared hash; refusing to render")
			c.JSON(http.StatusUnprocessableEntity, gin.H{
				"error":   "content_hash_mismatch",
				"message": "content does not match the declared content_hash",
			})
			return
		}
	}

	geometry, ignored := services.GeometryFrom(req.PageSettings)

	sanitized, err := services.Sanitize([]byte(req.Content))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "unparseable_document",
			"message": err.Error(),
		})
		return
	}

	result, err := h.renderer.Render(c.Request.Context(), sanitized, geometry)
	if err != nil {
		if errors.Is(err, services.ErrBusy) {
			// Retryable, and distinct from a document that cannot be rendered.
			c.Header("Retry-After", "5")
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"error":   "renderer_busy",
				"message": "all render slots are in use; retry shortly",
			})
			return
		}
		logger.Error().Err(err).
			Str(constants.LogFieldContentHash, req.ContentHash).
			Int(constants.LogFieldContentSize, len(req.Content)).
			Msg("Render failed")
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "render_failed",
			"message": err.Error(),
		})
		return
	}

	entry := logger.Info().
		Str(constants.LogFieldContentHash, req.ContentHash).
		Int(constants.LogFieldContentSize, len(req.Content)).
		Int(constants.LogFieldPDFSize, len(result.PDF)).
		Int64(constants.LogFieldDuration, result.DurationMill)

	// Both of these mean the output differs from a naive reading of the
	// source, so they are recorded rather than passed over in silence.
	if len(result.BlockedURLs) > 0 {
		entry = entry.Strs(constants.LogFieldBlockedURL, result.BlockedURLs)
	}
	if len(ignored) > 0 {
		entry = entry.Strs("ignored_page_settings", ignored)
	}
	entry.Msg("Rendered document")

	c.Data(http.StatusOK, "application/pdf", result.PDF)
}
