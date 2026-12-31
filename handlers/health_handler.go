package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// HealthCheck reports service health. There are no backing stores to probe:
// the only dependency is the bundled browser, and launching one per health
// check would cost more than it proves.
//
// `faithful` lets a caller tell this
// renderer apart from the text-only development stub, which answers the same
// /render contract but does not paginate like a browser. A page count or a
// seal taken from the stub is not the legal document; the flag is what stops
// it being treated as one.
func HealthCheck(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"service":  "renderer-service",
		"status":   "healthy",
		"engine":   "chrome",
		"faithful": true,
	})
}

func LivenessCheck(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"alive": true})
}

func ReadinessCheck(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"ready": true})
}
