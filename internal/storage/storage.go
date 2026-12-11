package storage

import (
	"bytes"
	"context"
	"io"
	"log/slog"

	"os"

	"github.com/disintegration/imaging"
	ffmpeg "github.com/u2takey/ffmpeg-go"
)


type InternalVideoStorage struct {
	log *slog.Logger
}


func NewInternalVideoStorage(baseLog *slog.Logger) *InternalVideoStorage {
	return &InternalVideoStorage{
		log: baseLog.With(slog.String("component", "internal_video_storage")),
	}
}

func readFrameAsJpeg(inFileName string, frameNum int) (io.Reader, error) {
	buf := bytes.NewBuffer(nil)
	err := ffmpeg.Input(inFileName).
		Output("chunk_%03d.mp4", ffmpeg.KwArgs{
						"c":                "copy",
						"map":              "0",
						"f":                "segment",
						"segment_time":     10,
						"reset_timestamps": 1,
		}).
		WithOutput(buf).
		Run()
	if err != nil {
		return nil, err
	}
	return buf, nil
}

// load video from internal storage
 	// reader, err := ReadFrameAsJpeg("../video/video-1.mp4", 5)
// NOTE: this case is in use local stroage, change to use storage bucket
func (stor *InternalVideoStorage) LoadVideo(ctx context.Context, pathLoc string) (io.Reader, error) {
	
	buf := bytes.NewBuffer(nil)
	err := ffmpeg.Input(pathLoc).
		Output("chunk_%03d.mp4", ffmpeg.KwArgs{
						"c":                "copy",
						"map":              "0",
						"f":                "segment",
						"segment_time":     10,
						"reset_timestamps": 1,
		}).
		WithOutput(buf).
		Run()
	if err != nil {
		return nil, err
	}
	
	reader := buf
	if err != nil {
		stor.log.Info("Load Video", slog.String("error", pathLoc))
	}

	img, err := imaging.Decode(reader)
	if err != nil {
		stor.log.Info("Load Video", slog.String("error", pathLoc))
	}

	if err := os.MkdirAll("./sample_data", 0o755); err != nil {
		stor.log.Info("Load Video", slog.String("error", pathLoc))
	}

	if err := imaging.Save(img, "./sample_data/out1.jpeg"); err != nil {
		stor.log.Info("Load Video", slog.String("error", pathLoc))
	}

	stor.log.Info("Load Video", slog.String("error", pathLoc))
	return buf, nil
}












