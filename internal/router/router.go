package router


import (
	"net/http"
	"stream-fast/internal/handler"
)

func NewRouter(videoHandler *handler.VideoHandler, sseHandler *handler.SSEHandler) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/chunks/", videoHandler.ServeChunk)
	mux.HandleFunc("/list_chunks", videoHandler.ListChunks)

	mux.HandleFunc("/sse", sseHandler.ServeHTTP)

	return mux
}
