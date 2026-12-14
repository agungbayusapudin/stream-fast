# Stream Fast - System Architecture

## Overview

Real-time video streaming platform dengan progressive chunking. User upload video → langsung bisa putar chunk pertama tanpa tunggu seluruh video selesai diproses.

**Core Principle:** Stream while processing. No pre-chunking required.

---

## High-Level Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                           CLIENT LAYER                          │
├─────────────────────────────────────────────────────────────────┤
│  Browser                                                         │
│  ├─ Upload UI (drag-drop video)                                │
│  ├─ SSE Client (EventSource)                                   │
│  ├─ Video Player (TikTok-style vertical scroll)               │
│  └─ Chunk Manager (queue, autoplay)                           │
└─────────────────────────────────────────────────────────────────┘
                              ▲ │
                              │ │ HTTP/SSE
                              │ ▼
┌─────────────────────────────────────────────────────────────────┐
│                        API GATEWAY LAYER                        │
├─────────────────────────────────────────────────────────────────┤
│  HTTP Router (Go std mux / chi / gorilla)                      │
│  ├─ POST   /api/videos/upload                                 │
│  ├─ GET    /api/videos                                        │
│  ├─ GET    /api/videos/:id                                    │
│  ├─ GET    /videos/:id/chunks/:index                          │
│  ├─ GET    /events (SSE)                                      │
│  └─ Middleware: CORS, Auth, Rate Limit, Logging              │
└─────────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌─────────────────────────────────────────────────────────────────┐
│                         HANDLER LAYER                           │
├─────────────────────────────────────────────────────────────────┤
│  VideoHandler                                                   │
│  ├─ UploadVideo()      → trigger background processing         │
│  ├─ ListVideos()       → return video metadata                │
│  ├─ GetVideoInfo()     → return video details                 │
│  └─ GetChunk()         → serve chunk from cache or lazy-gen   │
│                                                                 │
│  StreamHandler                                                  │
│  ├─ ServeSSE()         → SSE connection lifecycle             │
│  └─ BroadcastEvent()   → push chunk_ready events              │
└─────────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌─────────────────────────────────────────────────────────────────┐
│                         SERVICE LAYER                           │
├─────────────────────────────────────────────────────────────────┤
│  VideoService                                                   │
│  ├─ UploadVideo()      → save original + spawn worker          │
│  ├─ ProcessVideo()     → background chunking pipeline          │
│  ├─ GetChunk()         → cache lookup or lazy generate         │
│  └─ GetVideoList()     → list with status (processing/ready)   │
│                                                                 │
│  StreamService                                                  │
│  ├─ PublishChunkReady() → SSE broadcast                       │
│  └─ ManageSubscribers() → client connection pool              │
│                                                                 │
│  ChunkWorker (Background)                                      │
│  ├─ FetchVideo()       → get original from storage            │
│  ├─ ChunkToPipe()      → ffmpeg in-memory chunking            │
│  ├─ CacheChunk()       → store in RAM/Redis                   │
│  └─ NotifyReady()      → trigger SSE publish                  │
└─────────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌─────────────────────────────────────────────────────────────────┐
│                       REPOSITORY LAYER                          │
├─────────────────────────────────────────────────────────────────┤
│  VideoRepository                                                │
│  ├─ SaveOriginal()     → store video file                     │
│  ├─ GetOriginal()      → retrieve video as io.Reader          │
│  ├─ SaveMetadata()     → persist video info to DB             │
│  ├─ GetMetadata()      → fetch video details                  │
│  └─ DeleteVideo()      → cleanup storage + DB                 │
│                                                                 │
│  ChunkRepository                                                │
│  ├─ ChunkVideoStream() → ffmpeg pipe to buffer               │
│  └─ ExtractFrame()     → thumbnail generation                 │
└─────────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌─────────────────────────────────────────────────────────────────┐
│                      INFRASTRUCTURE LAYER                       │
├─────────────────────────────────────────────────────────────────┤
│  Storage                                                        │
│  ├─ Local Disk (dev)                                          │
│  ├─ S3 / MinIO (prod)                                         │
│  └─ Path: /storage/videos/{videoID}.mp4                       │
│                                                                 │
│  Cache (In-Memory / Redis)                                     │
│  ├─ Key: video:{videoID}:chunk:{index}                        │
│  ├─ Value: []byte (MP4 chunk data)                            │
│  ├─ TTL: 1 hour (LRU eviction)                                │
│  └─ Fallback: regenerate on cache miss                        │
│                                                                 │
│  Database (PostgreSQL)                                         │
│  ├─ Table: videos                                             │
│  │   ├─ id (uuid, PK)                                         │
│  │   ├─ filename (string)                                     │
│  │   ├─ size (bigint)                                         │
│  │   ├─ duration (int, seconds)                               │
│  │   ├─ status (enum: uploading, processing, ready, failed)  │
│  │   ├─ chunk_count (int)                                     │
│  │   ├─ created_at, updated_at                                │
│  │   └─ metadata (jsonb: resolution, codec, bitrate)         │
│  └─ Indexes: status, created_at                               │
│                                                                 │
│  Queue (Optional: Redis / RabbitMQ)                            │
│  ├─ Job: ProcessVideo { videoID, priority }                   │
│  └─ Workers: pool of chunk processors                         │
└─────────────────────────────────────────────────────────────────┘
```

---

## Data Flow

### 1. Upload Flow

```
User Browser
    │
    │ POST /api/videos/upload
    │ Content-Type: multipart/form-data
    │
    ▼
VideoHandler.UploadVideo()
    │
    │ 1. Validate file (size, type, duration)
    │ 2. Generate videoID (UUID)
    │
    ▼
VideoService.UploadVideo()
    │
    ├──► VideoRepository.SaveOriginal()
    │        └─ Write to /storage/videos/{videoID}.mp4
    │
    ├──► VideoRepository.SaveMetadata()
    │        └─ INSERT INTO videos (id, status=uploading, ...)
    │
    └──► Spawn ChunkWorker(videoID)
             └─ Background goroutine
    
Return Response: { videoID, status: "processing" }
    │
    ▼
User Browser
    │
    │ Store videoID
    │ Listen to SSE /events
```

---

### 2. Background Chunking Flow

```
ChunkWorker(videoID)
    │
    │ 1. Update status: processing
    │
    ▼
VideoRepository.GetOriginal(videoID)
    │ return io.Reader
    ▼
ChunkRepository.ChunkVideoStream(reader, segmentTime=5s)
    │
    │ ffmpeg -i pipe:0 \
    │   -c copy \
    │   -f segment \
    │   -segment_time 5 \
    │   -segment_format mp4 \
    │   pipe:1
    │
    │ Parse output stream, detect segment boundaries
    │
    ▼
For each chunk (index 0, 1, 2, ...):
    │
    ├──► Cache.Set(video:{videoID}:chunk:{index}, chunkData)
    │        └─ Store in Redis or in-memory map
    │
    ├──► StreamService.PublishChunkReady({
    │        videoID: videoID,
    │        chunkIndex: index,
    │        url: /videos/{videoID}/chunks/{index}
    │    })
    │        └─ SSE broadcast to all connected clients
    │
    └──► VideoRepository.IncrementChunkCount(videoID)
             └─ UPDATE videos SET chunk_count = chunk_count + 1

After all chunks processed:
    │
    ├──► VideoRepository.UpdateStatus(videoID, "ready")
    └──► StreamService.PublishVideoReady(videoID)
```

---

### 3. SSE Stream Flow

```
User Browser
    │
    │ new EventSource("/events")
    │
    ▼
StreamHandler.ServeSSE()
    │
    │ 1. Accept SSE connection
    │ 2. Add client to subscriber pool
    │ 3. Set headers:
    │      Content-Type: text/event-stream
    │      Cache-Control: no-cache
    │      Connection: keep-alive
    │
    ▼
Keep connection open
    │
    │ Wait for events...
    │
    ▼
ChunkWorker publishes event
    │
    ▼
StreamService.PublishChunkReady()
    │
    │ Broadcast to all subscribers:
    │
    ▼
SSE Message:
    event: chunk_ready
    data: {
      "videoID": "abc-123",
      "chunkIndex": 0,
      "url": "/videos/abc-123/chunks/0",
      "totalChunks": 13
    }
    │
    ▼
User Browser receives event
    │
    │ 1. Parse JSON
    │ 2. Create video section in UI
    │ 3. Set video.src = url
    │ 4. Autoplay if first chunk
```

---

### 4. Chunk Retrieval Flow

```
User Browser
    │
    │ GET /videos/{videoID}/chunks/{index}
    │
    ▼
VideoHandler.GetChunk(videoID, index)
    │
    ▼
VideoService.GetChunk(videoID, index)
    │
    │ 1. Try cache first
    │
    ▼
Cache.Get(video:{videoID}:chunk:{index})
    │
    ├─ Cache HIT
    │   └─ Return cached []byte
    │
    └─ Cache MISS
        │
        ▼
    ChunkRepository.ChunkVideoStream()
        │
        │ Lazy generate chunk on-demand:
        │ ffmpeg -ss {index*5}s -i video.mp4 -t 5s -c copy pipe:1
        │
        └─ Return generated chunk
            │
            └─ Cache.Set() for next request
    
Return Response:
    Content-Type: video/mp4
    Content-Length: {size}
    Cache-Control: public, max-age=3600
    Body: chunk binary data
```

---

## Component Details

### Client Layer

#### Upload UI
```javascript
// Drag-drop or file input
const input = document.createElement('input');
input.type = 'file';
input.accept = 'video/*';

input.onchange = async (e) => {
  const file = e.target.files[0];
  const formData = new FormData();
  formData.append('video', file);
  
  const res = await fetch('/api/videos/upload', {
    method: 'POST',
    body: formData
  });
  
  const { videoID } = await res.json();
  
  // Start listening for chunks
  listenForChunks(videoID);
};
```

#### SSE Client
```javascript
const evtSource = new EventSource('/events');

evtSource.addEventListener('chunk_ready', (e) => {
  const { videoID, chunkIndex, url } = JSON.parse(e.data);
  
  // Add chunk to player queue
  addChunkToPlayer(videoID, chunkIndex, url);
});

evtSource.addEventListener('video_ready', (e) => {
  const { videoID, totalChunks } = JSON.parse(e.data);
  
  // Mark video as fully processed
  markVideoReady(videoID, totalChunks);
});
```

#### Video Player
```javascript
function addChunkToPlayer(videoID, chunkIndex, url) {
  // Create video section (TikTok style)
  const section = createVideoSection(videoID, chunkIndex, url);
  container.appendChild(section);
  
  // Autoplay first chunk
  if (chunkIndex === 0) {
    section.scrollIntoView();
    section.querySelector('video').play();
  }
}
```

---

### Handler Layer

#### VideoHandler
```go
type VideoHandler struct {
    videoSvc *service.VideoService
    log      *slog.Logger
}

func (h *VideoHandler) UploadVideo(w http.ResponseWriter, r *http.Request) {
    // Parse multipart form (max 500MB)
    r.ParseMultipartForm(500 << 20)
    
    file, header, err := r.FormFile("video")
    if err != nil {
        http.Error(w, "invalid file", http.StatusBadRequest)
        return
    }
    defer file.Close()
    
    // Validate
    if !isValidVideo(header) {
        http.Error(w, "invalid video format", http.StatusBadRequest)
        return
    }
    
    // Process
    videoID, err := h.videoSvc.UploadVideo(r.Context(), file, header)
    if err != nil {
        http.Error(w, err.Error(), http.StatusInternalServerError)
        return
    }
    
    // Response
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(map[string]string{
        "videoID": videoID,
        "status":  "processing",
    })
}

func (h *VideoHandler) GetChunk(w http.ResponseWriter, r *http.Request) {
    videoID := chi.URLParam(r, "videoID")
    chunkIndex, _ := strconv.Atoi(chi.URLParam(r, "index"))
    
    chunk, err := h.videoSvc.GetChunk(r.Context(), videoID, chunkIndex)
    if err != nil {
        http.NotFound(w, r)
        return
    }
    
    w.Header().Set("Content-Type", "video/mp4")
    w.Header().Set("Cache-Control", "public, max-age=3600")
    w.Header().Set("Access-Control-Allow-Origin", "*")
    
    io.Copy(w, bytes.NewReader(chunk))
}
```

#### StreamHandler
```go
type StreamHandler struct {
    server *sse.Server
    log    *slog.Logger
}

func (h *StreamHandler) ServeSSE(w http.ResponseWriter, r *http.Request) {
    h.server.ServeHTTP(w, r)
}

func (h *StreamHandler) PublishChunkReady(videoID string, chunkIndex int, url string) error {
    msg := &sse.Message{}
    msg.Type = "chunk_ready"
    msg.AppendData(map[string]interface{}{
        "videoID":     videoID,
        "chunkIndex":  chunkIndex,
        "url":         url,
    })
    
    return h.server.Publish(msg)
}
```

---

### Service Layer

#### VideoService
```go
type VideoService struct {
    repo      repository.VideoRepository
    chunkRepo repository.ChunkRepository
    cache     Cache
    stream    *StreamService
    log       *slog.Logger
}

func (s *VideoService) UploadVideo(ctx context.Context, file io.Reader, header *multipart.FileHeader) (string, error) {
    videoID := uuid.New().String()
    
    // Save original
    if err := s.repo.SaveOriginal(ctx, videoID, file); err != nil {
        return "", err
    }
    
    // Save metadata
    metadata := &domain.Video{
        ID:       videoID,
        Filename: header.Filename,
        Size:     header.Size,
        Status:   domain.StatusProcessing,
    }
    if err := s.repo.SaveMetadata(ctx, metadata); err != nil {
        return "", err
    }
    
    // Spawn background worker
    go s.ProcessVideo(context.Background(), videoID)
    
    return videoID, nil
}

func (s *VideoService) ProcessVideo(ctx context.Context, videoID string) {
    s.log.Info("start processing", slog.String("videoID", videoID))
    
    // Get original video
    video, err := s.repo.GetOriginal(ctx, videoID)
    if err != nil {
        s.log.Error("failed to get original", slog.Any("error", err))
        s.repo.UpdateStatus(ctx, videoID, domain.StatusFailed)
        return
    }
    
    // Chunk to stream
    chunkChan := s.chunkRepo.ChunkVideoStream(ctx, video, 5*time.Second)
    
    chunkIndex := 0
    for chunk := range chunkChan {
        // Cache chunk
        cacheKey := fmt.Sprintf("video:%s:chunk:%d", videoID, chunkIndex)
        s.cache.Set(cacheKey, chunk.Data, 1*time.Hour)
        
        // Publish SSE
        url := fmt.Sprintf("/videos/%s/chunks/%d", videoID, chunkIndex)
        s.stream.PublishChunkReady(videoID, chunkIndex, url)
        
        s.log.Info("chunk ready", 
            slog.String("videoID", videoID),
            slog.Int("index", chunkIndex))
        
        chunkIndex++
    }
    
    // Mark as ready
    s.repo.UpdateStatus(ctx, videoID, domain.StatusReady)
    s.repo.UpdateChunkCount(ctx, videoID, chunkIndex)
    
    s.stream.PublishVideoReady(videoID, chunkIndex)
    
    s.log.Info("processing complete", 
        slog.String("videoID", videoID),
        slog.Int("chunks", chunkIndex))
}

func (s *VideoService) GetChunk(ctx context.Context, videoID string, chunkIndex int) ([]byte, error) {
    // Try cache
    cacheKey := fmt.Sprintf("video:%s:chunk:%d", videoID, chunkIndex)
    if data, ok := s.cache.Get(cacheKey); ok {
        return data.([]byte), nil
    }
    
    // Cache miss: lazy generate
    s.log.Warn("cache miss, generating chunk",
        slog.String("videoID", videoID),
        slog.Int("index", chunkIndex))
    
    video, err := s.repo.GetOriginal(ctx, videoID)
    if err != nil {
        return nil, err
    }
    
    chunk, err := s.chunkRepo.ExtractChunk(ctx, video, chunkIndex, 5*time.Second)
    if err != nil {
        return nil, err
    }
    
    // Cache for next time
    s.cache.Set(cacheKey, chunk, 1*time.Hour)
    
    return chunk, nil
}
```

#### StreamService
```go
type StreamService struct {
    server *sse.Server
    log    *slog.Logger
}

func (s *StreamService) PublishChunkReady(videoID string, chunkIndex int, url string) error {
    msg := &sse.Message{}
    msg.SetType("chunk_ready")
    
    data := map[string]interface{}{
        "videoID":    videoID,
        "chunkIndex": chunkIndex,
        "url":        url,
        "timestamp":  time.Now().Unix(),
    }
    
    jsonData, _ := json.Marshal(data)
    msg.AppendData(string(jsonData))
    
    return s.server.Publish(msg)
}

func (s *StreamService) PublishVideoReady(videoID string, totalChunks int) error {
    msg := &sse.Message{}
    msg.SetType("video_ready")
    
    data := map[string]interface{}{
        "videoID":     videoID,
        "totalChunks": totalChunks,
        "timestamp":   time.Now().Unix(),
    }
    
    jsonData, _ := json.Marshal(data)
    msg.AppendData(string(jsonData))
    
    return s.server.Publish(msg)
}
```

---

### Repository Layer

#### VideoRepository
```go
type VideoRepository struct {
    db      *pgxpool.Pool
    storage Storage // S3 or local disk
    log     *slog.Logger
}

func (r *VideoRepository) SaveOriginal(ctx context.Context, videoID string, file io.Reader) error {
    path := fmt.Sprintf("videos/%s.mp4", videoID)
    return r.storage.Put(ctx, path, file)
}

func (r *VideoRepository) GetOriginal(ctx context.Context, videoID string) (io.Reader, error) {
    path := fmt.Sprintf("videos/%s.mp4", videoID)
    return r.storage.Get(ctx, path)
}

func (r *VideoRepository) SaveMetadata(ctx context.Context, video *domain.Video) error {
    query := `
        INSERT INTO videos (id, filename, size, status, created_at)
        VALUES ($1, $2, $3, $4, NOW())
    `
    _, err := r.db.Exec(ctx, query, video.ID, video.Filename, video.Size, video.Status)
    return err
}

func (r *VideoRepository) UpdateStatus(ctx context.Context, videoID string, status domain.VideoStatus) error {
    query := `UPDATE videos SET status = $1, updated_at = NOW() WHERE id = $2`
    _, err := r.db.Exec(ctx, query, status, videoID)
    return err
}

func (r *VideoRepository) UpdateChunkCount(ctx context.Context, videoID string, count int) error {
    query := `UPDATE videos SET chunk_count = $1 WHERE id = $2`
    _, err := r.db.Exec(ctx, query, count, videoID)
    return err
}
```

#### ChunkRepository
```go
type ChunkRepository struct {
    log *slog.Logger
}

type Chunk struct {
    Index    int
    Data     []byte
    Duration time.Duration
}

func (r *ChunkRepository) ChunkVideoStream(ctx context.Context, video io.Reader, segmentTime time.Duration) <-chan Chunk {
    ch := make(chan Chunk, 3) // buffer 3 chunks ahead
    
    go func() {
        defer close(ch)
        
        // Create ffmpeg command
        cmd := exec.CommandContext(ctx, "ffmpeg",
            "-i", "pipe:0",           // input from stdin
            "-c", "copy",             // no re-encode
            "-f", "segment",          // segment muxer
            "-segment_time", fmt.Sprintf("%.0f", segmentTime.Seconds()),
            "-segment_format", "mp4",
            "-reset_timestamps", "1",
            "-map", "0",
            "pipe:1",                 // output to stdout
        )
        
        // Connect pipes
        stdin, _ := cmd.StdinPipe()
        stdout, _ := cmd.StdoutPipe()
        
        // Start ffmpeg
        if err := cmd.Start(); err != nil {
            r.log.Error("ffmpeg start failed", slog.Any("error", err))
            return
        }
        
        // Write video to stdin
        go func() {
            io.Copy(stdin, video)
            stdin.Close()
        }()
        
        // Read chunks from stdout
        chunkIndex := 0
        buf := make([]byte, 10*1024*1024) // 10MB buffer
        
        for {
            n, err := stdout.Read(buf)
            if err == io.EOF {
                break
            }
            if err != nil {
                r.log.Error("read chunk failed", slog.Any("error", err))
                break
            }
            
            // Detect segment boundary (MP4 ftyp box)
            // Simple: assume each read is one segment (ffmpeg buffers segments)
            chunkData := make([]byte, n)
            copy(chunkData, buf[:n])
            
            ch <- Chunk{
                Index: chunkIndex,
                Data:  chunkData,
            }
            
            chunkIndex++
        }
        
        cmd.Wait()
    }()
    
    return ch
}

func (r *ChunkRepository) ExtractChunk(ctx context.Context, video io.Reader, chunkIndex int, segmentTime time.Duration) ([]byte, error) {
    // Seek to chunk position
    startTime := time.Duration(chunkIndex) * segmentTime
    
    cmd := exec.CommandContext(ctx, "ffmpeg",
        "-ss", fmt.Sprintf("%.0f", startTime.Seconds()),
        "-i", "pipe:0",
        "-t", fmt.Sprintf("%.0f", segmentTime.Seconds()),
        "-c", "copy",
        "-f", "mp4",
        "pipe:1",
    )
    
    stdin, _ := cmd.StdinPipe()
    stdout, _ := cmd.StdoutPipe()
    
    if err := cmd.Start(); err != nil {
        return nil, err
    }
    
    go func() {
        io.Copy(stdin, video)
        stdin.Close()
    }()
    
    chunkData, err := io.ReadAll(stdout)
    if err != nil {
        return nil, err
    }
    
    cmd.Wait()
    
    return chunkData, nil
}
```

---

### Infrastructure Layer

#### Cache Interface
```go
type Cache interface {
    Get(key string) (interface{}, bool)
    Set(key string, value interface{}, ttl time.Duration) error
    Delete(key string) error
}

// In-memory implementation
type MemoryCache struct {
    data sync.Map
    ttl  map[string]time.Time
    mu   sync.RWMutex
}

func (c *MemoryCache) Get(key string) (interface{}, bool) {
    c.mu.RLock()
    defer c.mu.RUnlock()
    
    if exp, ok := c.ttl[key]; ok && time.Now().After(exp) {
        delete(c.ttl, key)
        c.data.Delete(key)
        return nil, false
    }
    
    return c.data.Load(key)
}

func (c *MemoryCache) Set(key string, value interface{}, ttl time.Duration) error {
    c.data.Store(key, value)
    
    c.mu.Lock()
    c.ttl[key] = time.Now().Add(ttl)
    c.mu.Unlock()
    
    return nil
}

// Redis implementation
type RedisCache struct {
    client *redis.Client
}

func (c *RedisCache) Get(key string) (interface{}, bool) {
    val, err := c.client.Get(context.Background(), key).Bytes()
    if err == redis.Nil {
        return nil, false
    }
    if err != nil {
        return nil, false
    }
    return val, true
}

func (c *RedisCache) Set(key string, value interface{}, ttl time.Duration) error {
    return c.client.Set(context.Background(), key, value, ttl).Err()
}
```

#### Storage Interface
```go
type Storage interface {
    Put(ctx context.Context, path string, reader io.Reader) error
    Get(ctx context.Context, path string) (io.Reader, error)
    Delete(ctx context.Context, path string) error
}

// Local disk implementation
type LocalStorage struct {
    basePath string
}

func (s *LocalStorage) Put(ctx context.Context, path string, reader io.Reader) error {
    fullPath := filepath.Join(s.basePath, path)
    
    if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
        return err
    }
    
    file, err := os.Create(fullPath)
    if err != nil {
        return err
    }
    defer file.Close()
    
    _, err = io.Copy(file, reader)
    return err
}

func (s *LocalStorage) Get(ctx context.Context, path string) (io.Reader, error) {
    fullPath := filepath.Join(s.basePath, path)
    return os.Open(fullPath)
}

// S3 implementation
type S3Storage struct {
    client *s3.Client
    bucket string
}

func (s *S3Storage) Put(ctx context.Context, path string, reader io.Reader) error {
    _, err := s.client.PutObject(ctx, &s3.PutObjectInput{
        Bucket: aws.String(s.bucket),
        Key:    aws.String(path),
        Body:   reader,
    })
    return err
}

func (s *S3Storage) Get(ctx context.Context, path string) (io.Reader, error) {
    result, err := s.client.GetObject(ctx, &s3.GetObjectInput{
        Bucket: aws.String(s.bucket),
        Key:    aws.String(path),
    })
    if err != nil {
        return nil, err
    }
    return result.Body, nil
}
```

#### Database Schema
```sql
CREATE TABLE videos (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    filename      VARCHAR(255) NOT NULL,
    size          BIGINT NOT NULL,
    duration      INTEGER,  -- seconds
    status        VARCHAR(20) NOT NULL DEFAULT 'uploading',
                  -- uploading, processing, ready, failed
    chunk_count   INTEGER DEFAULT 0,
    metadata      JSONB,  -- resolution, codec, bitrate, etc.
    created_at    TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_videos_status ON videos(status);
CREATE INDEX idx_videos_created_at ON videos(created_at DESC);

-- Example metadata JSONB structure:
-- {
--   "resolution": "720x1280",
--   "codec": "h264",
--   "bitrate": 1519,
--   "fps": 30,
--   "audio_codec": "aac"
-- }
```

---

## Sequence Diagrams

### Upload & Process Sequence

```
User          Browser       API           Service         Worker          Cache         SSE
 |               |            |              |               |              |             |
 |--Select video-|            |              |               |              |             |
 |               |            |              |               |              |             |
 |               |--POST /api/videos/upload->|              |              |             |
 |               |            |              |               |              |             |
 |               |            |--UploadVideo->              |              |             |
 |               |            |              |--SaveOriginal->             |             |
 |               |            |              |--SaveMetadata->             |             |
 |               |            |              |--Spawn Worker->             |             |
 |               |            |              |               |              |             |
 |               |<--{ videoID, status }-----|              |              |             |
 |               |            |              |               |              |             |
 |               |--new EventSource("/events")-------------->|              |             |
 |               |            |              |               |              |             |
 |               |            |              |          ProcessVideo()      |             |
 |               |            |              |               |--GetOriginal->            |
 |               |            |              |               |--ChunkVideoStream()       |
 |               |            |              |               |              |             |
 |               |            |              |          [Chunk 0 ready]     |             |
 |               |            |              |               |--Cache.Set()->            |
 |               |            |              |               |--PublishChunkReady()----->|
 |               |            |              |               |              |             |
 |               |<-----------event: chunk_ready { chunk 0 }---------------|             |
 |               |            |              |               |              |             |
 |--Play chunk 0-|            |              |               |              |             |
 |               |--GET /videos/:id/chunks/0->              |              |             |
 |               |            |              |--GetChunk()-->              |             |
 |               |            |              |               |--Cache.Get()->            |
 |               |<-----------chunk binary data-------------|              |             |
 |               |            |              |               |              |             |
 |               |            |              |          [Chunk 1 ready]     |             |
 |               |            |              |               |--Cache.Set()->            |
 |               |            |              |               |--PublishChunkReady()----->|
 |               |<-----------event: chunk_ready { chunk 1 }---------------|             |
 |               |            |              |               |              |             |
 |               |            |              |          [...more chunks...] |             |
 |               |            |              |               |              |             |
 |               |            |              |          [All chunks done]   |             |
 |               |            |              |               |--UpdateStatus->           |
 |               |            |              |               |--PublishVideoReady()----->|
 |               |<-----------event: video_ready { total: 13 }-------------|             |
 |               |            |              |               |              |             |
```

### Chunk Retrieval (Cache Hit)

```
Browser       Handler       Service         Cache
   |             |              |              |
   |--GET /videos/:id/chunks/5->|             |
   |             |              |              |
   |             |--GetChunk()-->              |
   |             |              |--Cache.Get()->
   |             |              |<--chunk data-|
   |             |<--chunk data-|              |
   |<--chunk data-|              |             |
   |             |              |              |
```

### Chunk Retrieval (Cache Miss - Lazy Generate)

```
Browser       Handler       Service         Repository      Cache
   |             |              |                |             |
   |--GET /videos/:id/chunks/5->|                |             |
   |             |              |                |             |
   |             |--GetChunk()-->                |             |
   |             |              |--Cache.Get()-->|             |
   |             |              |<--nil, false---|             |
   |             |              |                |             |
   |             |              |--GetOriginal()->             |
   |             |              |<--video reader-|             |
   |             |              |--ExtractChunk()->            |
   |             |              |<--chunk data---|             |
   |             |              |--Cache.Set()-->|             |
   |             |<--chunk data-|                |             |
   |<--chunk data-|              |                |             |
   |             |              |                |             |
```

---

## Performance Considerations

### Latency Breakdown

**Upload to First Chunk Playable:**
```
1. Upload 70s video (500MB @ 100Mbps)   = 40s
2. Save to storage                       = 2s
3. FFmpeg chunk first 5s segment         = 1s
4. Cache chunk 0                         = 0.1s
5. SSE publish                           = 0.1s
6. Client receive + render               = 0.2s
----------------------------------------
Total: ~43s

BUT: User can start playing chunk 0 at 43s
     while chunks 1-12 still processing (parallel)
```

**Chunk Retrieval (Cache Hit):**
```
1. Redis GET                             = 1-5ms
2. Network transfer (1MB @ 100Mbps)      = 80ms
3. Browser decode + play                 = 50ms
----------------------------------------
Total: ~135ms (perceived instant)
```

**Chunk Retrieval (Cache Miss):**
```
1. Load original from S3                 = 100ms
2. FFmpeg extract chunk                  = 500ms
3. Cache.Set                             = 5ms
4. Network transfer                      = 80ms
----------------------------------------
Total: ~685ms (acceptable, one-time)
```

### Optimization Strategies

#### 1. Chunk-Ahead Buffering
```go
// In ProcessVideo(), cache next 3 chunks ahead
for chunk := range chunkChan {
    // Current chunk
    cacheAndPublish(chunk)
    
    // Prefetch next 2 chunks
    go prefetchChunks(videoID, chunk.Index+1, 2)
}
```

#### 2. Adaptive Segment Time
```
- Short videos (<30s): 3s segments
- Medium videos (30s-5min): 5s segments
- Long videos (>5min): 10s segments

Fewer chunks = less overhead, faster initial load
```

#### 3. CDN Integration
```
Cache → CDN Edge → User

- First request: Origin → CDN cache
- Subsequent: CDN edge (5-20ms latency)
- TTL: 24h for chunks (immutable after creation)
```

#### 4. Database Query Optimization
```sql
-- Composite index for pagination
CREATE INDEX idx_videos_status_created ON videos(status, created_at DESC);

-- Partial index for active videos
CREATE INDEX idx_videos_active ON videos(created_at) 
    WHERE status IN ('processing', 'ready');
```

#### 5. Worker Pool
```go
// Limit concurrent chunking jobs
workerPool := make(chan struct{}, 5) // max 5 concurrent

func (s *VideoService) ProcessVideo(videoID string) {
    workerPool <- struct{}{} // acquire
    defer func() { <-workerPool }() // release
    
    // ... chunking logic ...
}
```

---

## Scalability

### Horizontal Scaling

```
┌─────────────┐
│   Browser   │
└──────┬──────┘
       │
       ▼
┌─────────────┐
│ Load Balancer│ (nginx/HAProxy)
└──────┬──────┘
       │
       ├──────────┬──────────┬──────────┐
       ▼          ▼          ▼          ▼
   ┌───────┐  ┌───────┐  ┌───────┐  ┌───────┐
   │ API 1 │  │ API 2 │  │ API 3 │  │ API N │
   └───┬───┘  └───┬───┘  └───┬───┘  └───┬───┘
       │          │          │          │
       └──────────┴──────────┴──────────┘
                  │
       ┌──────────┼──────────┬──────────┐
       ▼          ▼          ▼          ▼
   ┌───────┐  ┌───────┐  ┌───────┐  ┌───────┐
   │Worker1│  │Worker2│  │Worker3│  │WorkerN│
   └───────┘  └───────┘  └───────┘  └───────┘
       │          │          │          │
       └──────────┴──────────┴──────────┘
                  │
       ┌──────────┼──────────┐
       ▼          ▼          ▼
   ┌───────┐  ┌───────┐  ┌───────┐
   │Redis  │  │  S3   │  │Postgres│
   │Cluster│  │       │  │        │
   └───────┘  └───────┘  └───────┘
```

**Stateless API Servers:**
- No local state (all in Redis/DB)
- Any server can handle any request
- Scale up/down based on load

**Dedicated Worker Pool:**
- Separate from API servers
- Heavy CPU/memory for ffmpeg
- Scale independently based on queue depth

**Shared Cache (Redis Cluster):**
- All servers read/write same cache
- Consistent chunk availability
- Failover support

**Shared Storage (S3/MinIO):**
- Centralized video storage
- Multi-region replication
- CDN integration

---

## Monitoring & Observability

### Metrics to Track

```go
// Prometheus metrics
var (
    videoUploadsTotal = prometheus.NewCounter(
        prometheus.CounterOpts{
            Name: "video_uploads_total",
            Help: "Total number of video uploads",
        },
    )
    
    videoProcessingDuration = prometheus.NewHistogram(
        prometheus.HistogramOpts{
            Name:    "video_processing_duration_seconds",
            Help:    "Time taken to process video",
            Buckets: []float64{10, 30, 60, 120, 300, 600},
        },
    )
    
    chunkCacheHitRate = prometheus.NewGauge(
        prometheus.GaugeOpts{
            Name: "chunk_cache_hit_rate",
            Help: "Cache hit rate for chunk requests",
        },
    )
    
    activeSSEConnections = prometheus.NewGauge(
        prometheus.GaugeOpts{
            Name: "active_sse_connections",
            Help: "Number of active SSE connections",
        },
    )
)
```

### Logging Structure

```json
{
  "time": "2026-12-12T19:00:00Z",
  "level": "INFO",
  "msg": "video uploaded",
  "service": "stream-fast",
  "component": "video_service",
  "videoID": "abc-123",
  "filename": "sample.mp4",
  "size": 524288000,
  "duration": 70,
  "user_id": "user-456"
}

{
  "time": "2026-12-12T19:00:43Z",
  "level": "INFO",
  "msg": "chunk ready",
  "service": "stream-fast",
  "component": "chunk_worker",
  "videoID": "abc-123",
  "chunkIndex": 0,
  "chunkSize": 1379857,
  "processingTime": 1.2
}
```

### Health Checks

```go
func (h *HealthHandler) Check(w http.ResponseWriter, r *http.Request) {
    health := map[string]string{
        "status":   "ok",
        "version":  "1.0.0",
        "uptime":   time.Since(startTime).String(),
    }
    
    // Check DB
    if err := h.db.Ping(r.Context()); err != nil {
        health["database"] = "down"
        health["status"] = "degraded"
    } else {
        health["database"] = "up"
    }
    
    // Check Redis
    if _, err := h.cache.Get("health"); err != nil {
        health["cache"] = "down"
        health["status"] = "degraded"
    } else {
        health["cache"] = "up"
    }
    
    // Check storage
    if _, err := h.storage.Get(r.Context(), "health.txt"); err != nil {
        health["storage"] = "down"
        health["status"] = "degraded"
    } else {
        health["storage"] = "up"
    }
    
    statusCode := http.StatusOK
    if health["status"] != "ok" {
        statusCode = http.StatusServiceUnavailable
    }
    
    w.WriteHeader(statusCode)
    json.NewEncoder(w).Encode(health)
}
```

---

## Security Considerations

### 1. Input Validation
```go
func validateVideoUpload(header *multipart.FileHeader) error {
    // Max size: 500MB
    if header.Size > 500*1024*1024 {
        return errors.New("file too large")
    }
    
    // Allowed MIME types
    contentType := header.Header.Get("Content-Type")
    allowed := []string{"video/mp4", "video/quicktime", "video/webm"}
    if !contains(allowed, contentType) {
        return errors.New("invalid file type")
    }
    
    // Check file extension
    ext := filepath.Ext(header.Filename)
    if ext != ".mp4" && ext != ".mov" && ext != ".webm" {
        return errors.New("invalid file extension")
    }
    
    return nil
}

func validateVideoContent(file io.Reader) error {
    // Read first 512 bytes for magic number check
    buf := make([]byte, 512)
    n, _ := file.Read(buf)
    
    // MP4: starts with ftyp
    if !bytes.Contains(buf[:n], []byte("ftyp")) {
        return errors.New("not a valid MP4 file")
    }
    
    return nil
}
```

### 2. Rate Limiting
```go
// Per-IP upload rate limit
var uploadLimiter = rate.NewLimiter(rate.Every(1*time.Minute), 5) // 5 uploads/min

func rateLimitMiddleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        ip := getClientIP(r)
        
        if !uploadLimiter.Allow() {
            http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
            return
        }
        
        next.ServeHTTP(w, r)
    })
}
```

### 3. Authentication
```go
func authMiddleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        token := r.Header.Get("Authorization")
        
        if token == "" {
            http.Error(w, "unauthorized", http.StatusUnauthorized)
            return
        }
        
        // Verify JWT
        claims, err := verifyJWT(token)
        if err != nil {
            http.Error(w, "invalid token", http.StatusUnauthorized)
            return
        }
        
        // Inject user context
        ctx := context.WithValue(r.Context(), "userID", claims.UserID)
        next.ServeHTTP(w, r.WithContext(ctx))
    })
}
```

### 4. Secure Storage
```go
// Encrypt videos at rest
func (s *S3Storage) Put(ctx context.Context, path string, reader io.Reader) error {
    _, err := s.client.PutObject(ctx, &s3.PutObjectInput{
        Bucket:               aws.String(s.bucket),
        Key:                  aws.String(path),
        Body:                 reader,
        ServerSideEncryption: types.ServerSideEncryptionAes256,
    })
    return err
}
```

### 5. CORS Configuration
```go
func corsMiddleware(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        // Production: whitelist specific origins
        origin := r.Header.Get("Origin")
        allowedOrigins := []string{
            "https://stream-fast.com",
            "https://app.stream-fast.com",
        }
        
        if contains(allowedOrigins, origin) {
            w.Header().Set("Access-Control-Allow-Origin", origin)
            w.Header().Set("Access-Control-Allow-Credentials", "true")
        }
        
        w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
        w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
        
        if r.Method == "OPTIONS" {
            w.WriteHeader(http.StatusOK)
            return
        }
        
        next.ServeHTTP(w, r)
    })
}
```

---

## Deployment

### Docker Compose (Development)

```yaml
version: '3.8'

services:
  api:
    build: .
    ports:
      - "8080:8080"
    environment:
      - DB_HOST=postgres
      - REDIS_HOST=redis
      - STORAGE_TYPE=local
      - STORAGE_PATH=/storage
    volumes:
      - ./storage:/storage
    depends_on:
      - postgres
      - redis

  worker:
    build: .
    command: ["./bin/worker"]
    environment:
      - DB_HOST=postgres
      - REDIS_HOST=redis
      - STORAGE_TYPE=local
      - STORAGE_PATH=/storage
    volumes:
      - ./storage:/storage
    depends_on:
      - postgres
      - redis

  postgres:
    image: postgres:16
    environment:
      POSTGRES_DB: streamfast
      POSTGRES_USER: user
      POSTGRES_PASSWORD: pass
    volumes:
      - postgres_data:/var/lib/postgresql/data

  redis:
    image: redis:7-alpine
    volumes:
      - redis_data:/data

volumes:
  postgres_data:
  redis_data:
```

### Kubernetes (Production)

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: stream-fast-api
spec:
  replicas: 3
  selector:
    matchLabels:
      app: stream-fast-api
  template:
    metadata:
      labels:
        app: stream-fast-api
    spec:
      containers:
      - name: api
        image: stream-fast:latest
        ports:
        - containerPort: 8080
        env:
        - name: DB_HOST
          value: postgres-service
        - name: REDIS_HOST
          value: redis-service
        - name: STORAGE_TYPE
          value: s3
        - name: S3_BUCKET
          value: stream-fast-videos
        resources:
          requests:
            memory: "256Mi"
            cpu: "250m"
          limits:
            memory: "512Mi"
            cpu: "500m"
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: stream-fast-worker
spec:
  replicas: 5
  selector:
    matchLabels:
      app: stream-fast-worker
  template:
    metadata:
      labels:
        app: stream-fast-worker
    spec:
      containers:
      - name: worker
        image: stream-fast:latest
        command: ["./bin/worker"]
        env:
        - name: DB_HOST
          value: postgres-service
        - name: REDIS_HOST
          value: redis-service
        - name: STORAGE_TYPE
          value: s3
        resources:
          requests:
            memory: "1Gi"
            cpu: "1000m"
          limits:
            memory: "2Gi"
            cpu: "2000m"
```

---

## Summary

### Key Design Principles

1. **Stream-first:** Process and serve video chunks in parallel, no waiting
2. **Cache-heavy:** In-memory/Redis cache for instant chunk serving
3. **Event-driven:** SSE for real-time chunk availability notifications
4. **Stateless API:** Horizontal scaling without coordination
5. **Lazy generation:** Regenerate chunks on cache miss (acceptable one-time cost)
6. **Background processing:** Non-blocking upload → immediate response → async chunking

### Trade-offs

| Aspect | Decision | Trade-off |
|--------|----------|-----------|
| **Storage** | Cache chunks in RAM/Redis | Memory cost vs disk I/O speed |
| **Chunking** | Background async | Slight delay vs non-blocking upload |
| **Cache miss** | Lazy regenerate | One-time 500ms vs 100% cache |
| **Segment time** | 5s default | Balance chunk count vs seek granularity |
| **SSE** | Unidirectional | Simple vs WebSocket bidirectional |

### Performance Targets

- **Upload to first chunk:** <5s (for 70s video)
- **Chunk retrieval (cache hit):** <150ms
- **Chunk retrieval (cache miss):** <700ms
- **SSE latency:** <100ms
- **API response time (p99):** <500ms
- **Concurrent users:** 10,000+ (with horizontal scaling)

---

**End of Architecture Document**
