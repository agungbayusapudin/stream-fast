# Blueprint: Video Streaming Service (Go Monolith)

| Item | Isi |
|------|-----|
| Project | stream-fasgo |
| Status | Draft v0.1 |
| Arsitektur | Monolith, modular (`internal/*`) |
| Bahasa | Go 1.22+ |
| Dokumen terkait | [`../README.md`](../README.md) |

---

## 1. Ringkasan

Service ini mengirim video ke client secara **bertahap (chunk demi chunk)** sehingga:

- memori per koneksi konstan,
- pemutaran bisa dimulai sebelum file selesai dikirim,
- seek dan resume didukung lewat HTTP `Range`.

Core flow:

1. Open connection
2. Get video
3. Chunk
4. Parallel: kirim chunk ke client

---

## 2. Tujuan dan Non-Tujuan

### Tujuan

- Streaming video dari storage ke client dengan overhead rendah.
- Mendukung banyak koneksi bersamaan (ribuan goroutine itu murah di Go).
- Mudah diuji dan mudah dipelajari.
- Batas modul jelas agar bisa dipecah menjadi service lain nanti.

### Non-tujuan (untuk tahap awal)

- Transcoding video (FFmpeg pipeline).
- Adaptive bitrate / multi-resolusi (masuk roadmap HLS).
- DRM.
- Upload video dan manajemen user.

---

## 3. Keputusan Penting: Bagaimana Video Dikirim?

Ini keputusan desain yang paling berpengaruh, jadi dicatat eksplisit.

| Opsi | Cocok untuk | Catatan |
|------|-------------|---------|
| **A. HTTP streaming + `Range` (206)** | Video byte langsung ke `<video>` / player | Native browser, seek berfungsi, **rekomendasi untuk core flow** |
| **B. Chunked Transfer Encoding** | Aliran tanpa `Content-Length` | Otomatis dipakai Go saat `Flush()` tanpa length |
| **C. SSE (`go-sse`)** | Event teks: progres, status, notifikasi | **Format teks**, tidak cocok untuk byte video mentah |
| **D. HLS** | Adaptive bitrate, skala besar | Tahap lanjut |
| **E. WebSocket** | Dua arah, interaktif | Tidak dibutuhkan untuk streaming satu arah |

**Keputusan:**

- **Byte video** dikirim lewat **A (HTTP + Range)**, dikirim per chunk dengan `Flush()`.
- **SSE (`go-sse`)** dipakai untuk **kanal event** terpisah: progres, status buffer, error, atau notifikasi.

Alasan: SSE adalah protokol teks (`data: ...\n\n`). Mengirim video lewat SSE berarti harus meng-encode ke base64 (ukuran naik sekitar 33%), kehilangan dukungan seek native, dan tidak bisa diputar langsung oleh `<video>`. Jika Anda tetap ingin video lewat SSE untuk eksperimen, itu bisa dilakukan, tetapi sebaiknya sebagai mode terpisah (lihat bagian 12).

> Catatan: nama paketnya `github.com/tmaxmax/go-sse`. Verifikasi API terbaru di dokumentasi paket sebelum implementasi, karena signature bisa berubah antar versi.

---

## 4. Arsitektur Tingkat Tinggi

```
                        ┌───────────────────────────────────────────┐
                        │                 MONOLITH                  │
                        │                                           │
 Client ──HTTP/SSE────▶ │  transport/http                           │
 (browser, player)      │      │  parse request, Range, middleware  │
                        │      ▼                                    │
                        │  stream (core)                            │
                        │      │  Chunker ──chan──▶ Deliverer       │
                        │      ▼                                    │
                        │  domain  (VideoSource, Chunk, Video)      │
                        │      ▲                                    │
                        │      │ implements                         │
                        │  storage (local FS │ S3 │ ...)           │
                        └───────────────────────────────────────────┘
```

Prinsip:

- **Dependency mengarah ke dalam.** `domain` adalah pusat dan tidak import apa pun dari project.
- **Library eksternal dibungkus adapter** (SSE, storage), bukan dipanggil langsung dari `stream`.
- **I/O dipisah dari logika murni** (perhitungan range, ukuran chunk) agar bisa diuji tanpa mock.

---

## 5. Struktur Direktori dan Tanggung Jawab

```
cmd/server/main.go           Wiring: config → storage → stream → http server
internal/config              Load & validasi env
internal/domain              Video, Chunk, VideoSource, error domain
internal/storage             LocalSource (implementasi VideoSource)
internal/stream              Chunker, Deliverer, Pipeline, Range parser
internal/transport/http      Router, handler, middleware, SSE broker
internal/platform            Logger, metrics, buffer pool
```

| Paket | Tanggung jawab (satu alasan berubah) | Tidak boleh |
|-------|--------------------------------------|-------------|
| `domain` | Mendefinisikan tipe dan kontrak | Import paket lain |
| `storage` | Membuka video dari sumber | Tahu soal HTTP |
| `stream` | Memotong dan mengirim chunk | Tahu soal `net/http` router atau path |
| `transport/http` | Menerjemahkan HTTP ke pemanggilan `stream` | Berisi logika chunking |
| `config` | Membaca konfigurasi | Dipanggil dari `domain` |

---

## 6. Core Flow Detail

### 6.1 Open Connection

1. Server menerima `GET /videos/{id}/stream`.
2. Middleware: request ID, logging, recover panic, timeout header.
3. Validasi `id` (hanya karakter aman, cegah path traversal seperti `../`).
4. Parse header `Range` (jika ada).
5. Pastikan `http.ResponseWriter` mendukung `http.Flusher`. Jika tidak, kembalikan 500.

### 6.2 Get Video

```go
// internal/domain/video.go
type VideoSource interface {
    // Open mengembalikan akses acak ke isi video. Pemanggil wajib Close().
    Open(ctx context.Context, id string) (VideoFile, error)
}

type VideoFile interface {
    io.ReaderAt
    io.Closer
    Size() int64
    ContentType() string
}
```

- `io.ReaderAt` dipilih agar bisa membaca dari offset mana pun (dukung Range dan seek) dan aman dibaca beberapa goroutine.
- Error `ErrVideoNotFound` dipetakan ke HTTP 404 di layer transport.

### 6.3 Chunk

```go
// internal/domain/chunk.go
type Chunk struct {
    Seq    int     // urutan, mulai dari 0
    Offset int64   // posisi byte awal di file
    Data   []byte  // isi; dipinjam dari pool, JANGAN disimpan setelah dikirim
    Last   bool
}
```

Aturan chunker:

- Ukuran default **256 KB** (bisa diatur lewat konfigurasi).
- Chunk terakhir boleh lebih kecil.
- Buffer diambil dari `sync.Pool` dan dikembalikan oleh consumer setelah ditulis. Ini menghindari alokasi per chunk.
- Membaca hanya rentang `[start, end]` hasil parse Range.

### 6.4 Parallel Deliver

Pola **producer / consumer** dengan channel ber-buffer:

```
  ┌────────────┐    chan Chunk (buffer N)    ┌────────────┐
  │ Producer   │ ──────────────────────────▶ │ Consumer   │
  │ baca disk  │                             │ tulis ke   │
  │ per chunk  │ ◀── backpressure ─────────  │ client+Flush│
  └────────────┘                             └────────────┘
        └────────── errgroup + context ──────────┘
```

Kerangka implementasi:

```go
// internal/stream/pipeline.go
func (p *Pipeline) Run(ctx context.Context, f domain.VideoFile, r ByteRange, w io.Writer, flush func()) error {
    g, ctx := errgroup.WithContext(ctx)
    chunks := make(chan domain.Chunk, p.bufferSize)

    g.Go(func() error {
        defer close(chunks)
        return p.chunker.Produce(ctx, f, r, chunks)
    })

    g.Go(func() error {
        return p.deliverer.Consume(ctx, chunks, w, flush)
    })

    return g.Wait()
}
```

Perilaku yang dijamin:

| Situasi | Perilaku |
|---------|----------|
| Client lambat | Channel penuh, producer berhenti membaca (backpressure) |
| Client putus | `ctx` batal, producer dan consumer berhenti, file ditutup |
| Error baca disk | Producer return error, channel ditutup, consumer berhenti |
| Error tulis jaringan | Consumer return error, `ctx` batal, producer berhenti |
| Selesai | Producer menutup channel, consumer selesai, `Wait()` return nil |

Catatan: `golang.org/x/sync/errgroup` adalah dependency tambahan. Jika ingin hanya standar library, ganti dengan `sync.WaitGroup` + `context.WithCancel` + channel error.

---

## 7. Desain HTTP

### 7.1 Endpoint

| Method | Path | Deskripsi | Status |
|--------|------|-----------|--------|
| GET | `/healthz` | Liveness | 200 |
| GET | `/videos/{id}/stream` | Stream video | 200, 206, 404, 416 |
| GET | `/videos/{id}/events` | SSE progres | 200, 404 |

### 7.2 Header Response `/stream`

| Header | Nilai |
|--------|-------|
| `Content-Type` | Sesuai file, mis. `video/mp4` |
| `Accept-Ranges` | `bytes` |
| `Content-Length` | Panjang rentang yang dikirim |
| `Content-Range` | `bytes start-end/total` (hanya untuk 206) |
| `Cache-Control` | `public, max-age=...` (atau `no-store` jika privat) |

### 7.3 Aturan Range

| Kasus | Respon |
|-------|--------|
| Tanpa `Range` | 200, kirim seluruh file |
| `bytes=0-999` | 206, kirim 1000 byte |
| `bytes=1000-` | 206, dari byte 1000 sampai akhir |
| `bytes=-500` | 206, 500 byte terakhir |
| Di luar ukuran file | 416 Range Not Satisfiable |
| Multi-range | Tidak didukung awal, kirim 200 penuh atau 416 |

Parsing range dibuat sebagai **fungsi murni** (`ParseRange(header string, size int64) (ByteRange, error)`) sehingga mudah diuji tabel.

### 7.4 SSE Events

Event yang dipublikasikan (nama dan payload JSON):

| Event | Payload | Kapan |
|-------|---------|-------|
| `stream.started` | `{video_id, total_bytes}` | Koneksi dibuka |
| `stream.progress` | `{sent_bytes, percent}` | Periodik (mis. tiap 1 detik) |
| `stream.completed` | `{sent_bytes, duration_ms}` | Selesai |
| `stream.error` | `{message}` | Gagal |

SSE dibungkus di `internal/transport/http/sse.go` agar `stream` tidak bergantung pada `go-sse`. `stream` hanya memanggil interface kecil:

```go
type ProgressReporter interface {
    Report(ctx context.Context, e ProgressEvent)
}
```

---

## 8. Konkurensi

- **Satu koneksi = satu pasang goroutine** (producer + consumer). Go menangani ribuan goroutine dengan murah.
- Tidak ada state global yang dimutasi. Tiap `Pipeline.Run` memiliki channel sendiri.
- Buffer `sync.Pool` dibagi antar koneksi (aman untuk dipakai bersama).
- Semua goroutine **wajib** berhenti saat `ctx` batal. Ini diuji dengan test kebocoran goroutine.
- Jalankan seluruh test dengan `-race`.

**Batas sumber daya** (cegah server kehabisan resource):

| Batas | Cara |
|-------|------|
| Maks koneksi simultan | Semaphore / middleware limiter |
| Memori per koneksi | `chunkSize * bufferSize` (default 256 KB × 8 = 2 MB) |
| Timeout menulis ke client lambat | `http.ResponseController.SetWriteDeadline` per chunk |
| Timeout header | `ReadHeaderTimeout` di `http.Server` |

Perkiraan memori: 1000 koneksi × 2 MB = sekitar 2 GB. Sesuaikan `CHUNK_SIZE_KB` dan `CHUNK_BUFFER` dengan kapasitas mesin.

---

## 9. Penanganan Error

| Error domain | HTTP |
|--------------|------|
| `ErrVideoNotFound` | 404 |
| `ErrInvalidVideoID` | 400 |
| `ErrRangeNotSatisfiable` | 416 |
| Context canceled (client putus) | Tidak dibalas, hanya log level debug |
| Error internal | 500 (pesan generik ke client, detail ke log) |

Aturan:

- Error dibungkus dengan konteks: `fmt.Errorf("open video %q: %w", id, err)`.
- Gunakan `errors.Is` / `errors.As`, jangan bandingkan string.
- Setelah header terkirim, status tidak bisa diubah. Error di tengah stream hanya bisa memutus koneksi dan mencatat log.

---

## 10. Keamanan

- Validasi `id` video: whitelist karakter (`[a-zA-Z0-9_-]`), tolak `..` dan `/`.
- Jangan pernah menyusun path dari input user tanpa `filepath.Clean` dan pengecekan prefix folder.
- Batasi ukuran header dan jumlah koneksi.
- Roadmap: **signed URL** (HMAC + expiry) untuk akses video privat.
- CORS hanya untuk origin yang diizinkan.
- Jangan log token atau signed URL penuh.

---

## 11. Observability

| Aspek | Alat |
|-------|------|
| Log terstruktur | `log/slog` (field: `request_id`, `video_id`, `bytes`, `duration_ms`) |
| Metrics | Prometheus: `active_streams`, `bytes_sent_total`, `stream_duration_seconds`, `stream_errors_total` |
| Profiling | `net/http/pprof` di port internal terpisah |
| Health | `/healthz` (liveness), `/readyz` (cek storage) |

---

## 12. Mode Eksperimen: Video Lewat SSE

Jika Anda ingin mencoba video benar-benar dikirim lewat SSE (misalnya untuk belajar):

- Setiap chunk di-encode **base64** dan dikirim sebagai satu event `chunk` dengan field `id` = nomor urut.
- Client JavaScript menerima event, men-decode, lalu mengisi `MediaSource` / `SourceBuffer`.
- Kekurangan: overhead sekitar 33%, perlu logika MSE di client, seek manual, dan kompatibilitas codec harus diatur (fragmented MP4).
- Fitur reconnect dan `Last-Event-ID` milik SSE bisa dipakai untuk melanjutkan dari chunk terakhir.

Mode ini sebaiknya diberi endpoint terpisah (`/videos/{id}/sse-stream`) dan flag konfigurasi, bukan menggantikan jalur utama.

---

## 13. Strategi Testing

| Level | Yang diuji | Catatan |
|-------|-----------|---------|
| Unit | `ParseRange`, ukuran chunk, validasi ID | Table-driven, tanpa I/O |
| Unit | Chunker dengan `bytes.Reader` / fake `VideoFile` | Tanpa disk |
| Concurrency | Client putus, tidak ada goroutine bocor | `-race`, cek jumlah goroutine |
| Integration | Handler lengkap dengan `httptest.Server` | Cek 200, 206, 404, 416, header |
| Benchmark | Throughput pipeline | `go test -bench` |
| Load | Banyak klien bersamaan | `k6` atau `vegeta` |

Target awal: logika murni (range, chunk) mencakup seluruh cabang; pipeline punya test untuk tiap baris pada tabel perilaku di bagian 6.4.

---

## 14. Rencana Implementasi Bertahap

**Fase 1: Fondasi**
- [ ] `go mod init`, struktur folder, Makefile
- [ ] `config` + `main.go` + `/healthz`
- [ ] `domain` (interface dan tipe)

**Fase 2: Core flow**
- [ ] `storage.LocalSource`
- [ ] `stream.ParseRange` + test tabel
- [ ] `stream.Chunker` + buffer pool
- [ ] `stream.Pipeline` (producer/consumer)
- [ ] Handler `/videos/{id}/stream` dengan 200/206/404/416

**Fase 3: Ketahanan**
- [ ] Cancel saat client putus + test kebocoran goroutine
- [ ] Write deadline per chunk
- [ ] Graceful shutdown (`signal.NotifyContext`)
- [ ] Limiter koneksi

**Fase 4: SSE dan observability**
- [ ] Adapter `go-sse` + endpoint `/events`
- [ ] Metrics Prometheus, log terstruktur

**Fase 5: Lanjutan**
- [ ] Storage S3/MinIO
- [ ] HLS (segmentasi lewat FFmpeg, serve `.m3u8` dan `.ts`/`.m4s`)
- [ ] Signed URL
- [ ] Cache layer / CDN

---

## 15. Jalur Evolusi dari Monolith

Monolith ini sengaja dibuat modular agar bila perlu bisa dipecah:

| Modul | Bisa jadi service terpisah ketika... |
|-------|--------------------------------------|
| `storage` | Butuh layer media/storage khusus |
| `stream` | Beban streaming perlu di-scale terpisah dari API lain |
| Transcoding (baru) | Proses berat CPU perlu worker sendiri |
| Auth (baru) | Dipakai banyak aplikasi |

Syarat: batas antar paket tetap dijaga lewat interface di `domain`. Jangan memecah sebelum ada bukti kebutuhan (beban nyata, tim terpisah, atau siklus rilis berbeda).

---

## 16. Catatan Keputusan (ADR Singkat)

| # | Keputusan | Alasan | Konsekuensi |
|---|-----------|--------|-------------|
| 1 | Monolith modular | Sederhana, satu deploy, mudah debug | Skala vertikal dulu |
| 2 | Video via HTTP Range, bukan SSE | Native player, seek, tanpa overhead base64 | SSE hanya untuk event |
| 3 | `io.ReaderAt` sebagai kontrak storage | Akses acak, aman konkuren | Storage jarak jauh perlu adapter dengan range read |
| 4 | Producer/consumer + channel ber-buffer | Baca dan tulis tumpang tindih, ada backpressure | Memori per koneksi terbatas dan terhitung |
| 5 | `sync.Pool` untuk buffer | Kurangi tekanan GC | Buffer wajib dikembalikan, tidak boleh dipegang |
| 6 | Library eksternal di balik adapter | Mudah diganti dan diuji | Sedikit kode tambahan |

---

## 17. Referensi

- RFC 9110 (HTTP Semantics), bagian Range Requests
- Go `net/http`, `http.ResponseController`, `io.ReaderAt`
- `github.com/tmaxmax/go-sse`
- Go Blog: *Go Concurrency Patterns: Pipelines and cancellation*
- Robert C. Martin: *Clean Architecture*
