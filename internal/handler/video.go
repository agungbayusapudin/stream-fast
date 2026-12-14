package handler

import (
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"stream-fast/internal/service"
	"strings"
)

type VideoHandler struct {
	log      *slog.Logger
	videoSvc *service.VideoService
	chunkDir string
}

func NewVideoHandler(baseLog *slog.Logger, videoSvc *service.VideoService, chunkDir string) *VideoHandler {
	return &VideoHandler{
		log:      baseLog.With(slog.String("component", "video_handler")),
		videoSvc: videoSvc,
		chunkDir: chunkDir,
	}
}

// ServeChunk serves video chunk files
func (h *VideoHandler) ServeChunk(w http.ResponseWriter, r *http.Request) {
	// Extract chunk filename from URL path
	// Expected: /chunks/chunk_001.mp4
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 2 {
		http.Error(w, "invalid chunk path", http.StatusBadRequest)
		return
	}

	chunkName := parts[len(parts)-1]

	// Sanitize filename
	chunkName = filepath.Base(chunkName)
	if !strings.HasSuffix(chunkName, ".mp4") {
		http.Error(w, "invalid chunk format", http.StatusBadRequest)
		return
	}

	chunkPath := filepath.Join(h.chunkDir, chunkName)

	// Check if file exists
	if _, err := os.Stat(chunkPath); os.IsNotExist(err) {
		h.log.WarnContext(r.Context(), "chunk not found", slog.String("path", chunkPath))
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "public, max-age=3600")

	http.ServeFile(w, r, chunkPath)
	h.log.DebugContext(r.Context(), "chunk served", slog.String("chunk", chunkName))
}

// ListChunks returns available chunks as JSON
func (h *VideoHandler) ListChunks(w http.ResponseWriter, r *http.Request) {
	entries, err := os.ReadDir(h.chunkDir)
	if err != nil {
		h.log.ErrorContext(r.Context(), "failed to read chunk dir", slog.Any("error", err))
		http.Error(w, "failed to list chunks", http.StatusInternalServerError)
		return
	}

	chunks := []string{}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".mp4") {
			chunks = append(chunks, "/chunks/"+entry.Name())
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	// Simple JSON response
	w.Write([]byte(`{"chunks":[`))
	for i, chunk := range chunks {
		if i > 0 {
			w.Write([]byte(","))
		}
		w.Write([]byte(`"` + chunk + `"`))
	}
	w.Write([]byte(`]}`))
}
