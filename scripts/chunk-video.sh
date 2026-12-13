#!/bin/bash

set -e

INPUT_VIDEO="${1:-./video/video-1.mp4}"
OUTPUT_DIR="${2:-./chunks}"
SEGMENT_TIME="${3:-10}"

if [ ! -f "$INPUT_VIDEO" ]; then
  echo "Error: Video file not found: $INPUT_VIDEO"
  exit 1
fi

mkdir -p "$OUTPUT_DIR"

echo "Chunking video: $INPUT_VIDEO"
echo "Output dir: $OUTPUT_DIR"
echo "Segment time: ${SEGMENT_TIME}s"

ffmpeg -i "$INPUT_VIDEO" \
  -c copy \
  -map 0 \
  -f segment \
  -segment_time "$SEGMENT_TIME" \
  -reset_timestamps 1 \
  "$OUTPUT_DIR/chunk_%03d.mp4"

echo "Done! Chunks created in $OUTPUT_DIR"
ls -lh "$OUTPUT_DIR"
