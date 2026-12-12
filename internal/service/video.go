package service

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"io"
	"log/slog"
	"os"

	"github.com/disintegration/imaging"
)

type VideoRepository interface {
	ChunkVideo(ctx context.Context, pathLoc string, segmentTime int) (io.Reader, error)
}

type VideoService struct {
	log  *slog.Logger
	repo VideoRepository
}

func NewVideoService(baseLog *slog.Logger, repo VideoRepository) *VideoService {
	return &VideoService{
		log:  baseLog.With(slog.String("component", "video_service")),
		repo: repo,
	}
}

// ProcessVideoFrame extracts frame and saves as JPEG
func (s *VideoService) ProcessVideoFrame(ctx context.Context, videoPath string, outputPath string) error {
	reader, err := s.repo.ChunkVideo(ctx, videoPath, 10)
	if err != nil {
		return fmt.Errorf("chunk video: %w", err)
	}

	img, err := decodeImage(reader)
	if err != nil {
		s.log.ErrorContext(ctx, "decode image failed", slog.Any("error", err))
		return fmt.Errorf("decode image: %w", err)
	}

	if err := ensureDir(outputPath); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}

	if err := imaging.Save(img, outputPath); err != nil {
		s.log.ErrorContext(ctx, "save image failed", slog.String("path", outputPath), slog.Any("error", err))
		return fmt.Errorf("save image: %w", err)
	}

	s.log.InfoContext(ctx, "frame saved", slog.String("output", outputPath))
	return nil
}

func decodeImage(r io.Reader) (image.Image, error) {
	buf := new(bytes.Buffer)
	if _, err := buf.ReadFrom(r); err != nil {
		return nil, err
	}
	return imaging.Decode(buf)
}

func ensureDir(filePath string) error {
	dir := "./sample_data"
	return os.MkdirAll(dir, 0o755)
}
