// Transcoding worker: перекодирует исходник (FLAC/WAV/MP3) в AAC 96/160/320 кбит/с
// и режет на HLS-сегменты; готовые файлы кладёт в S3 (этап 4.1).
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/twmb/franz-go/pkg/kgo"

	"lyra/pkg/bus"
	"lyra/pkg/cfg"
	"lyra/pkg/events"
	"lyra/pkg/s3"
)

// Качества из документа: смесь 96, 160 и 320 кбит/с.
var qualities = []int{96, 160, 320}

// Бесплатный тариф получает манифест без 320 кбит/с.
var freeQualities = []int{96, 160}

type worker struct {
	s3   *minio.Client
	prod *bus.Producer
}

func main() {
	c := cfg.Load()
	ctx := context.Background()
	wk := &worker{
		s3:   s3.New(cfg.Str("S3_ENDPOINT", "minio:9000"), cfg.Str("S3_ACCESS_KEY", ""), cfg.Str("S3_SECRET_KEY", "")),
		prod: bus.NewProducer(c.Brokers),
	}
	// Несколько консьюмеров одной группы делят партиции upload.received между собой:
	// это и есть горизонтальное масштабирование воркеров (этап 7.2).
	n := cfg.Int("WORKERS", 2)
	for i := 0; i < n; i++ {
		go bus.Consume(ctx, c.Brokers, "transcoder", []string{bus.TopicUploadReceived}, wk.handle)
	}
	http.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	slog.Info("transcoder started", "workers", n)
	if err := http.ListenAndServe(c.Addr, nil); err != nil {
		panic(err)
	}
}

func (wk *worker) handle(ctx context.Context, rec *kgo.Record) error {
	var e events.UploadReceived
	if err := bus.Unmarshal(rec, &e); err != nil {
		return nil
	}
	start := time.Now()
	res := events.TranscodeCompleted{ReleaseID: e.ReleaseID, TrackID: e.TrackID}
	dur, err := wk.transcode(ctx, e)
	if err != nil {
		slog.Error("transcode failed", "track", e.TrackID, "err", err)
		res.Error = err.Error()
		if len(res.Error) > 500 {
			res.Error = res.Error[len(res.Error)-500:]
		}
	} else {
		res.OK = true
		res.DurationMS = dur
		res.HLSPrefix = "hls/" + e.TrackID
		res.Qualities = qualities
		slog.Info("transcoded", "track", e.TrackID, "duration_ms", dur, "took", time.Since(start).String())
	}
	return wk.prod.Publish(ctx, bus.TopicTranscodeDone, e.TrackID, res)
}

func (wk *worker) transcode(ctx context.Context, e events.UploadReceived) (int64, error) {
	dir, err := os.MkdirTemp("", "tr-"+e.TrackID)
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)

	src := filepath.Join(dir, "source"+filepath.Ext(e.Key))
	if err := wk.s3.FGetObject(ctx, e.Bucket, e.Key, src, minio.GetObjectOptions{}); err != nil {
		return 0, fmt.Errorf("download: %w", err)
	}
	dur, err := probeDuration(ctx, src)
	if err != nil {
		return 0, fmt.Errorf("файл не распознан как аудио: %w", err)
	}

	out := filepath.Join(dir, "out")
	for _, q := range qualities {
		qdir := filepath.Join(out, strconv.Itoa(q))
		if err := os.MkdirAll(qdir, 0o755); err != nil {
			return 0, err
		}
		// AAC-LC стерео 44.1 кГц, сегменты по 6 секунд (HLS VOD).
		args := []string{"-hide_banner", "-loglevel", "error", "-y", "-i", src, "-vn", "-map", "0:a:0",
			"-c:a", "aac", "-b:a", fmt.Sprintf("%dk", q), "-ac", "2", "-ar", "44100",
			"-f", "hls", "-hls_time", "6", "-hls_playlist_type", "vod",
			"-hls_segment_filename", filepath.Join(qdir, "seg_%03d.ts"), filepath.Join(qdir, "index.m3u8")}
		if o, err := exec.CommandContext(ctx, "ffmpeg", args...).CombinedOutput(); err != nil {
			return 0, fmt.Errorf("ffmpeg %dk: %v: %s", q, err, o)
		}
	}
	// Файл для офлайна (С4): один AAC 160 кбит/с, на клиенте шифруется ключом DRM.
	if o, err := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-i", src, "-vn", "-map", "0:a:0",
		"-c:a", "aac", "-b:a", "160k", "-ac", "2", "-ar", "44100", "-movflags", "+faststart",
		filepath.Join(out, "offline_160.m4a")).CombinedOutput(); err != nil {
		return 0, fmt.Errorf("ffmpeg offline: %v: %s", err, o)
	}
	if err := os.WriteFile(filepath.Join(out, "master.m3u8"), []byte(master(qualities)), 0o644); err != nil {
		return 0, err
	}
	if err := os.WriteFile(filepath.Join(out, "master_free.m3u8"), []byte(master(freeQualities)), 0o644); err != nil {
		return 0, err
	}

	// Выгрузка в S3: hls/{track_id}/...
	err = filepath.Walk(out, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(out, p)
		key := e.TrackID + "/" + filepath.ToSlash(rel)
		_, err = wk.s3.FPutObject(ctx, "hls", key, p, minio.PutObjectOptions{ContentType: contentType(p)})
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("upload: %w", err)
	}
	return dur, nil
}

// master — мастер-плейлист: плеер выбирает качество под скорость сети (адаптивный битрейт).
func master(qs []int) string {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n")
	for _, q := range qs {
		fmt.Fprintf(&b, "#EXT-X-STREAM-INF:BANDWIDTH=%d,AVERAGE-BANDWIDTH=%d,CODECS=\"mp4a.40.2\"\n%d/index.m3u8\n", q*1100, q*1000, q)
	}
	return b.String()
}

func probeDuration(ctx context.Context, file string) (int64, error) {
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1", file).Output()
	if err != nil {
		return 0, err
	}
	sec, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || sec <= 0 {
		return 0, fmt.Errorf("нет длительности")
	}
	return int64(sec * 1000), nil
}

func contentType(p string) string {
	switch filepath.Ext(p) {
	case ".m3u8":
		return "application/vnd.apple.mpegurl"
	case ".ts":
		return "video/mp2t"
	case ".m4a":
		return "audio/mp4"
	}
	return "application/octet-stream"
}
