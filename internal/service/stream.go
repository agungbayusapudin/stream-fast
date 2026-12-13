package service

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/tmaxmax/go-sse"
)

type StreamService struct {
	log    *slog.Logger
	server *sse.Server
}

func NewStreamService(baseLog *slog.Logger, server *sse.Server) *StreamService {
	return &StreamService{
		log:    baseLog.With(slog.String("component", "stream_service")),
		server: server,
	}
}

// PublishMessage publishes messages to SSE server on interval
func (s *StreamService) PublishMessage(ctx context.Context, interval time.Duration, data string) error {
	msg := &sse.Message{}
	msg.AppendData(data)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			s.log.InfoContext(ctx, "publish stopped", slog.Any("reason", ctx.Err()))
			return ctx.Err()
		case <-ticker.C:
			if err := s.server.Publish(msg); err != nil {
				s.log.ErrorContext(ctx, "publish failed", slog.Any("error", err))
				return fmt.Errorf("publish message failed: %w", err)
			}
			s.log.DebugContext(ctx, "message published", slog.String("data", data))
		}
	}
}

// PublishChunks scans chunk directory and publishes chunk URLs
func (s *StreamService) PublishChunks(ctx context.Context, chunkDir string, interval time.Duration) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	publishedChunks := make(map[string]bool)

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			chunks, err := s.scanChunks(chunkDir)
			if err != nil {
				s.log.ErrorContext(ctx, "scan chunks failed", slog.Any("error", err))
				continue
			}

			for _, chunk := range chunks {
				if publishedChunks[chunk] {
					continue
				}

				msg := &sse.Message{}
				msg.AppendData(chunk)

				if err := s.server.Publish(msg); err != nil {
					s.log.ErrorContext(ctx, "publish chunk failed", slog.String("chunk", chunk), slog.Any("error", err))
					continue
				}

				publishedChunks[chunk] = true
				s.log.InfoContext(ctx, "chunk published", slog.String("chunk", chunk))
			}
		}
	}
}

func (s *StreamService) scanChunks(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	chunks := []string{}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".mp4") {
			chunks = append(chunks, "/chunks/"+filepath.Base(entry.Name()))
		}
	}

	sort.Strings(chunks)
	return chunks, nil
}
