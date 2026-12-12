package repository

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"

	ffmpeg "github.com/u2takey/ffmpeg-go"
)

type VideoRepository struct {
	log *slog.Logger
}

func NewVideoRepository(baseLog *slog.Logger) *VideoRepository {
	return &VideoRepository{
		log: baseLog.With(slog.String("component", "video_repository")),
	}
}

// ChunkVideo splits video into chunks
func (r *VideoRepository) ChunkVideo(ctx context.Context, pathLoc string, segmentTime int) (io.Reader, error) {
	buf := bytes.NewBuffer(nil)
	
	err := ffmpeg.Input(pathLoc).
		Output("chunk_%03d.mp4", ffmpeg.KwArgs{
			"c":                "copy",
			"map":              "0",
			"f":                "segment",
			"segment_time":     segmentTime,
			"reset_timestamps": 1,
		}).
		WithOutput(buf).
		Run()
	
	if err != nil {
		r.log.ErrorContext(ctx, "failed to chunk video", 
			slog.String("path", pathLoc),
			slog.Any("error", err))
		return nil, fmt.Errorf("chunk video failed: %w", err)
	}

	r.log.InfoContext(ctx, "video chunked successfully", slog.String("path", pathLoc))
	return buf, nil
}
