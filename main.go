package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"renderer-service/constants"
	"renderer-service/handlers"
	"renderer-service/services"
	"renderer-service/utils"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
)

func main() {
	utils.InitLogger()
	logger := utils.GetLogger()

	if err := godotenv.Load(); err != nil {
		logger.Warn().Msg(".env file not found, using system environment variables")
	}

	renderer := services.NewRenderer()

	// Prove the browser launches before accepting traffic. A missing or
	// unusable Chrome is a deployment error, and finding out at the first
	// render means finding out during somebody's signing ceremony.
	probeCtx, cancelProbe := context.WithTimeout(context.Background(), constants.BrowserStartTimeout)
	defer cancelProbe()
	if _, err := renderer.Render(probeCtx,
		[]byte("<!doctype html><title>probe</title><p>probe</p>"),
		services.DefaultGeometry(),
	); err != nil {
		logger.Fatal().Err(err).Msg("Startup render probe failed; refusing to start")
	}
	logger.Info().Msg("Startup render probe succeeded")

	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(securityHeaders())

	router.GET("/health", handlers.HealthCheck)
	router.GET("/health/live", handlers.LivenessCheck)
	router.GET("/health/ready", handlers.ReadinessCheck)

	// No CORS and no auth middleware. This service is not reachable from a
	// browser: it must be deployed on a private network, with the
	// platform rejecting unauthenticated callers before a request arrives here.
	renderHandler := handlers.NewRenderHandler(renderer)
	router.POST("/render", renderHandler.Render)

	port := os.Getenv(constants.EnvPort)
	if port == "" {
		port = os.Getenv(constants.EnvServerPort)
	}
	if port == "" {
		port = constants.DefaultServerPort
	}

	host := "0.0.0.0"
	if localHost := os.Getenv(constants.EnvServerHost); localHost != "" && localHost != "localhost" {
		host = localHost
	}
	address := host + ":" + port

	srv := &http.Server{
		Addr:           address,
		Handler:        router,
		ReadTimeout:    constants.ServerReadTimeout,
		WriteTimeout:   constants.ServerWriteTimeout,
		IdleTimeout:    constants.ServerIdleTimeout,
		MaxHeaderBytes: constants.MaxHeaderBytes,
	}

	logger.Info().Str("address", address).Msg("Starting renderer service")

	serverErrors := make(chan error, 1)
	go func() { serverErrors <- srv.ListenAndServe() }()

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM, syscall.SIGINT)

	select {
	case err := <-serverErrors:
		if err != nil && err != http.ErrServerClosed {
			logger.Fatal().Err(err).Msg("Server error")
		}

	case sig := <-shutdown:
		logger.Info().Str("signal", sig.String()).Msg("Received shutdown signal - starting graceful shutdown")

		shutdownCtx, cancel := context.WithTimeout(context.Background(), constants.ServerShutdownTimeout)
		defer cancel()

		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error().Err(err).Msg("Error during shutdown")
			if closeErr := srv.Close(); closeErr != nil {
				logger.Error().Err(closeErr).Msg("Error forcing server close")
			}
		}
		logger.Info().Msg("Server stopped gracefully")
	}
}

// securityHeaders is minimal by design: this service returns only PDF bytes
// and JSON errors to another service, never HTML to a browser.
func securityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Referrer-Policy", "no-referrer")
		c.Next()
	}
}
