package service


import (
	"bytes"
	"io"
	"log"
	"os"

	"github.com/disintegration/imaging"
	ffmpeg "github.com/u2takey/ffmpeg-go"
)

func ReadFrameAsJpeg(inFileName string, frameNum int) (io.Reader, error) {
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

func main() {
	reader, err := ReadFrameAsJpeg("../video/video-1.mp4", 5)
	if err != nil {
		log.Fatal(err)
	}

	img, err := imaging.Decode(reader)
	if err != nil {
		log.Fatal(err)
	}

	if err := os.MkdirAll("./sample_data", 0o755); err != nil {
		log.Fatal(err)
	}

	if err := imaging.Save(img, "./sample_data/out1.jpeg"); err != nil {
		log.Fatal(err)
	}

	log.Println("Saved ./sample_data/out1.jpeg")
}
