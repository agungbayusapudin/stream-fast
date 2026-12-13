# Stream Fast - TikTok-style Video Streaming

Video streaming server with TikTok-style vertical scroll UI.

## Features

- **TikTok-style UI**: Vertical scroll, fullscreen video, snap scrolling
- **SSE Streaming**: Real-time chunk discovery via Server-Sent Events
- **Auto-play**: Videos play automatically on scroll
- **Monolith Architecture**: Clean separation (repository, service, handler)

## Project Structure

```
internal/
├── domain/        # Domain models
├── handler/       # HTTP handlers (SSE, video)
├── platform/      # Infrastructure (logger)
├── repository/    # Data access (video, postgres)
└── service/       # Business logic (stream, video)

stream-ui/         # Frontend (vanilla HTML/CSS/JS)
chunks/            # Video chunks (generated)
cmd/main.go        # Server entry point
```

## Quick Start

### 1. Generate Video Chunks

```bash
./scripts/chunk-video.sh ./video/video-1.mp4 ./chunks 5
```

Splits video into 5-second chunks.

### 2. Run Server

```bash
go run cmd/main.go
```

Server starts on `http://localhost:8080`

### 3. Open UI

Visit `http://localhost:8080` in browser.

## API Endpoints

- `GET /` - UI (index.html)
- `GET /events` - SSE stream (chunk URLs)
- `GET /chunks/:file` - Serve video chunks
- `GET /api/chunks` - List all chunks (JSON)

## Usage

### UI Controls

- **Scroll**: Navigate between videos (swipe on mobile)
- **Tap Video**: Play/Pause
- **Action Buttons**: Play/pause, mute/unmute
- **Arrow Keys**: Up/Down navigation (desktop)
- **Space**: Play/pause current video

### Adding Videos

1. Place video in `./video/`
2. Run chunk script: `./scripts/chunk-video.sh ./video/your-video.mp4`
3. Server auto-detects new chunks (2s interval)
4. UI updates automatically via SSE

## Architecture

### Backend

- **Handler**: HTTP layer, CORS, routing
- **Service**: Business logic, SSE publishing, chunk scanning
- **Repository**: Data access, video processing, postgres pool

### Frontend

- **Vanilla JS**: Zero dependencies
- **SSE Client**: Auto-reconnect chunk discovery
- **Intersection Observer**: Autoplay on scroll
- **Snap Scroll**: Native CSS scroll-snap

## Development

### Build

```bash
go build -o bin/server ./cmd/main.go
```

### Run

```bash
./bin/server
```

### Dependencies

- Go 1.21+
- FFmpeg (for chunking)
- Modern browser (ES6+)

## Production Notes

- Set proper `CORS` origins (remove `*`)
- Use CDN for chunk serving
- Add rate limiting on SSE endpoint
- Configure proper logging level
- Use reverse proxy (nginx/caddy)
- Enable gzip compression

## License

MIT
