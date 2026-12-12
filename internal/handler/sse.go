package handler

import (
	"log/slog"
	"net/http"

	"github.com/tmaxmax/go-sse"
)

type SSEHandler struct {
	log    *slog.Logger
	server *sse.Server
}

func NewSSEHandler(baseLog *slog.Logger, server *sse.Server) *SSEHandler {
	return &SSEHandler{
		log:    baseLog.With(slog.String("component", "sse_handler")),
		server: server,
	}
}

func (h *SSEHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.server.ServeHTTP(w, r)
}
