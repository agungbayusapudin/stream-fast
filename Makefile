.PHONY: help build run chunk clean dev

help:
	@echo "Available commands:"
	@echo "  make build  - Build server binary"
	@echo "  make run    - Run server"
	@echo "  make chunk  - Generate video chunks from ./video/video-1.mp4"
	@echo "  make dev    - Build and run server"
	@echo "  make clean  - Clean build artifacts and chunks"

build:
	@echo "Building server..."
	@go build -o bin/server ./cmd/main.go
	@echo "Built: bin/server"

run: build
	@echo "Starting server on :8080..."
	@./bin/server

chunk:
	@echo "Generating video chunks..."
	@./scripts/chunk-video.sh ./video/video-1.mp4 ./chunks 5

dev: chunk build
	@echo "Starting development server..."
	@./bin/server

clean:
	@rm -rf bin/ chunks/*.mp4 server.log
	@echo "Cleaned"

test:
	@go test -v ./...
