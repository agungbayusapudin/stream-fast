package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"stream-fast/internal/handler"
	"stream-fast/internal/platform"
	"stream-fast/internal/repository"
	"stream-fast/internal/router"
	"stream-fast/internal/service"
	"syscall"
	"time"

	"github.com/tmaxmax/go-sse"
)

func main() {
	logger := platform.NewFunc("stream-fast", slog.LevelInfo, false)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Create chunk directory if not exists
	chunkDir := "./chunks"
	if err := os.MkdirAll(chunkDir, 0o755); err != nil {
		log.Fatal("failed to create chunk dir:", err)
	}

	server := &sse.Server{}

	streamSvc := service.NewStreamService(logger, server)
	sseHandler := handler.NewSSEHandler(logger, server)

	videoRepo := repository.NewVideoRepository(logger)
	videoService := service.NewVideoService(logger, videoRepo)
	videoHandler := handler.NewVideoHandler(logger, videoService, chunkDir)

	// Start chunk publisher in background
	go func() {
		if err := streamSvc.PublishChunks(ctx, chunkDir, 2*time.Second); err != nil {
			logger.Error("chunk publisher stopped", slog.Any("error", err))
		}
	}()

	r := router.NewRouter(videoHandler, sseHandler)

	httpServer := &http.Server{
		Addr:    ":8080",
		Handler: corsMiddleware(r),
	}

	// Graceful shutdown
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	go func() {
		logger.Info("server starting", slog.String("addr", ":8080"))
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	<-stop
	logger.Info("shutting down server")

	cancel()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("server shutdown failed", slog.Any("error", err))
	}

	logger.Info("server stopped")
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}

		next.ServeHTTP(w, r)
	})
}
