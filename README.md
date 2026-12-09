# stream-fasgo

Service **video streaming** yang ditulis dengan **Go**, berbentuk **monolith** (satu binary, satu repository, satu deployment) dengan batas modul yang rapi di dalamnya.

> Detail arsitektur, keputusan desain, dan roadmap ada di [`docs/BLUEPRINT.md`](docs/BLUEPRINT.md).

---

## Daftar Isi

1. [Tujuan](#tujuan)
2. [Core Flow](#core-flow)
3. [Tech Stack](#tech-stack)
4. [Struktur Project](#struktur-project)
5. [Instalasi](#instalasi)
6. [Konfigurasi](#konfigurasi)
7. [Menjalankan](#menjalankan)
8. [API Ringkas](#api-ringkas)
9. [Testing](#testing)
10. [Prinsip Kode](#prinsip-kode)
11. [Roadmap](#roadmap)

---

## Tujuan

- Mengirim video ke client **tanpa memuat seluruh file ke memori**.
- Client bisa mulai memutar sebelum seluruh file selesai dikirim.
- Penggunaan memori **konstan** per koneksi, berapa pun ukuran video.
- Kode sederhana, mudah diuji, dan mudah dipecah menjadi service terpisah di masa depan (jika memang dibutuhkan).

---

## Core Flow

Alur inti dibuat sengaja sederhana, hanya 4 langkah:

```
┌──────────────┐   ┌──────────────┐   ┌──────────────┐   ┌──────────────────────┐
│ 1. OPEN      │──▶│ 2. GET       │──▶│ 3. CHUNK     │──▶│ 4. PARALLEL DELIVER  │
│ CONNECTION   │   │ VIDEO        │   │              │   │ chunk ke client      │
└──────────────┘   └──────────────┘   └──────────────┘   └──────────────────────┘
  HTTP / SSE        storage reader     potong per N KB     goroutine + channel
  validasi request  (file / S3 / dll)  buffer dipakai ulang flush ke ResponseWriter
```

| # | Langkah | Penjelasan | Paket |
|---|---------|------------|-------|
| 1 | **Open connection** | Terima request HTTP, validasi ID video, baca header `Range`, buka stream ke client. | `internal/transport/http` |
| 2 | **Get video** | Ambil `io.ReadSeeker` / `io.ReaderAt` dari storage. Tidak dibaca penuh. | `internal/storage` |
| 3 | **Chunk** | Baca potongan berukuran tetap (default 256 KB) memakai buffer dari `sync.Pool`. | `internal/stream` |
| 4 | **Parallel deliver** | Satu goroutine *producer* membaca chunk, satu goroutine *consumer* menulis ke client lewat channel ber-buffer. Membaca disk dan menulis jaringan berjalan **bersamaan**. | `internal/stream` |

Poin penting:

- **Backpressure** otomatis: channel ber-buffer penuh berarti producer menunggu client.
- **Cancel** otomatis: client putus berarti `context` batal dan semua goroutine berhenti.
- **Urutan chunk terjaga** karena satu producer dan satu consumer per koneksi.

---

## Tech Stack

| Kebutuhan | Pilihan |
|-----------|---------|
| Bahasa | Go 1.22+ |
| HTTP router | `net/http` (ServeMux Go 1.22) |
| Server-Sent Events | [`github.com/tmaxmax/go-sse`](https://github.com/tmaxmax/go-sse) |
| Logging | `log/slog` |
| Config | environment variable |
| Storage awal | Local filesystem (di balik interface, bisa diganti S3/MinIO) |

> **Catatan:** nama paket yang benar adalah `go-sse` (Server-Sent Events), bukan `go-sset`. Pastikan perintah install memakai nama yang benar.

---

## Struktur Project

Monolith dengan pemisahan modul di dalam `internal/` (mengikuti prinsip Clean Architecture: dependency mengarah ke dalam).

```
stream-fasgo/
├── cmd/
│   └── server/
│       └── main.go              # entrypoint, wiring dependency
├── internal/
│   ├── config/                  # baca & validasi konfigurasi
│   ├── domain/                  # tipe inti & interface (tanpa dependency luar)
│   │   ├── video.go
│   │   └── chunk.go
│   ├── storage/                 # adapter: local FS (nanti S3, dll)
│   ├── stream/                  # core pipeline: chunker + parallel delivery
│   ├── transport/
│   │   └── http/                # handler, middleware, routing, SSE
│   └── platform/                # logger, metrics, helper teknis
├── pkg/                         # (opsional) kode yang aman dipakai project lain
├── storage/videos/              # lokasi video lokal untuk development
├── docs/
│   └── BLUEPRINT.md
├── go.mod
├── Makefile
└── README.md
```

Aturan dependency:



```
transport  ──▶  stream  ──▶  domain  ◀──  storage
                                ▲
                              config
```

- `domain` tidak boleh import paket lain di project.
- `stream` hanya tahu interface `VideoSource`, bukan implementasi storage.
- `transport` hanya menerjemahkan HTTP ke pemanggilan `stream`.

---

## Instalasi

```bash
# 1. Inisialisasi module
go mod init github.com/<username>/stream-fasgo

# 2. Install dependency SSE
go get -u github.com/tmaxmax/go-sse

# 3. Rapikan dependency
go mod tidy
```

Prasyarat: Go 1.22 atau lebih baru.

---

## Konfigurasi

Semua lewat environment variable:

| Variable | Default | Keterangan |
|----------|---------|------------|
| `APP_ADDR` | `:8080` | Alamat listen server |
| `VIDEO_DIR` | `./storage/videos` | Folder sumber video |
| `CHUNK_SIZE_KB` | `256` | Ukuran satu chunk |
| `CHUNK_BUFFER` | `8` | Jumlah chunk dalam antrian per koneksi |
| `READ_HEADER_TIMEOUT` | `5s` | Batas membaca header request |
| `LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |

---

## Menjalankan

```bash
# development
go run ./cmd/server

# build
go build -o bin/stream-fasgo ./cmd/server
./bin/stream-fasgo
```

Letakkan file video (mis. `sample.mp4`) di `storage/videos/`, lalu buka:

```
http://localhost:8080/videos/sample/stream
```

---

## API Ringkas

| Method | Endpoint | Fungsi |
|--------|----------|--------|
| `GET` | `/healthz` | Health check |
| `GET` | `/videos/{id}/stream` | Stream video per chunk. Mendukung header `Range`. |
| `GET` | `/videos/{id}/events` | SSE: event progres dan status stream |

Contoh dengan `curl`:

```bash
# stream penuh
curl -v http://localhost:8080/videos/sample/stream -o /dev/null

# minta potongan tertentu (resume / seek)
curl -v -H "Range: bytes=0-1048575" http://localhost:8080/videos/sample/stream -o /dev/null

# dengarkan event
curl -N http://localhost:8080/videos/sample/events
```

Response untuk `Range` memakai `206 Partial Content` dengan header `Content-Range`.

---

## Testing

```bash
go test ./...                 # semua test
go test -race ./...           # wajib dijalankan: pipeline memakai goroutine
go test -bench=. ./internal/stream
```

Yang wajib teruji:

- Chunker menghasilkan ukuran dan urutan yang benar (termasuk chunk terakhir yang lebih kecil).
- Client putus di tengah stream tidak membocorkan goroutine.
- Range request valid, tidak valid, dan di luar batas.
- Tidak ada *data race* (`-race`).

---

## Prinsip Kode

- **Jaga fungsi kecil**, satu tanggung jawab, nama menjelaskan maksud.
- **Bungkus library eksternal** (SSE, storage) di adapter, bukan dipanggil langsung dari logika inti.
- **Pisahkan I/O dari logika murni** agar mudah diuji tanpa mock.
- **Tidak ada abstraksi spekulatif**: interface dibuat saat ada kebutuhan nyata (di sini: `VideoSource` memang punya lebih dari satu kandidat implementasi).
- Error selalu membawa konteks (`fmt.Errorf("open video %q: %w", id, err)`).
- Commit kecil dan atomik, pisahkan `refactor:` dari `feat:` dan `fix:`.

---

## Roadmap

- [ ] **v0.1**: core flow (open, get, chunk, parallel deliver) + Range support
- [ ] **v0.2**: SSE event progres + graceful shutdown
- [ ] **v0.3**: metrics (Prometheus), rate limit per client
- [ ] **v0.4**: storage S3/MinIO
- [ ] **v0.5**: HLS (`.m3u8` + segmen) untuk adaptive bitrate
- [ ] **v1.0**: auth (signed URL), cache, dokumentasi lengkap

---

## Lisensi

Tentukan lisensi project (mis. MIT) sebelum dipublikasikan.
