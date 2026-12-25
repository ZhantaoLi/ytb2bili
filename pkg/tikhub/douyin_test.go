package tikhub

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.uber.org/zap"
)

func TestDouyinURLHelpers(t *testing.T) {
	share, err := parseDouyinShareURLInput("7.12 复制打开抖音 https://v.douyin.com/iRNBho6u/ 看看这个视频")
	if err != nil {
		t.Fatalf("parseDouyinShareURLInput failed: %v", err)
	}
	if share != "https://v.douyin.com/iRNBho6u/" {
		t.Fatalf("got %q", share)
	}

	if id := extractDirectAwemeID("https://www.douyin.com/video/7400123456789012345?from=web"); id != "7400123456789012345" {
		t.Fatalf("extractDirectAwemeID = %q", id)
	}
	if id := extractDirectAwemeID("https://www.iesdouyin.com/share/video/7400123456789012345/"); id != "7400123456789012345" {
		t.Fatalf("extractDirectAwemeID iesdouyin = %q", id)
	}
	if id := extractDirectAwemeID("https://www.douyin.com/discover?modal_id=7400999888777666555"); id != "7400999888777666555" {
		t.Fatalf("extractDirectAwemeID modal_id = %q", id)
	}

	if got := normalizeDouyinFileName("", "12345"); got != "12345.mp4" {
		t.Fatalf("normalizeDouyinFileName = %q, want 12345.mp4", got)
	}
	if got := normalizeDouyinFileName("../../evil", "12345"); got != "evil.mp4" {
		t.Fatalf("normalizeDouyinFileName traversal = %q, want evil.mp4", got)
	}

	info := &DouyinVideoInfo{
		Data: DouyinAwemeDetail{
			Video: DouyinVideoData{
				BitRate: []DouyinBitRateInfo{
					{BitRate: 500, PlayAddr: DouyinMediaURL{URLList: []string{"https://cdn.example/low.mp4"}}},
					{BitRate: 1500, PlayAddr: DouyinMediaURL{URLList: []string{"https://cdn.example/high.mp4"}}},
				},
			},
		},
	}
	best, err := selectBestDouyinVideoURL(info)
	if err != nil || best != "https://cdn.example/high.mp4" {
		t.Fatalf("selectBestDouyinVideoURL = %q, err=%v", best, err)
	}

	emptyInfo := &DouyinVideoInfo{
		Data: DouyinAwemeDetail{
			Video: DouyinVideoData{
				PlayAddr: DouyinMediaURL{URLList: []string{"", "   "}},
			},
		},
	}
	if got, err := selectBestDouyinVideoURL(emptyInfo); err == nil {
		t.Fatalf("expected error for empty URLList entries, got %q", got)
	}
}

func TestDirectDownloader_ChunkedDownload(t *testing.T) {
	payload := []byte(strings.Repeat("0123456789abcdef", 64))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			return
		}
		rng := r.Header.Get("Range")
		if strings.HasPrefix(rng, "bytes=") {
			parts := strings.Split(strings.TrimPrefix(rng, "bytes="), "-")
			start, _ := strconv.Atoi(parts[0])
			end, _ := strconv.Atoi(parts[1])
			if end >= len(payload) {
				end = len(payload) - 1
			}
			w.Header().Set("Content-Length", strconv.Itoa(end-start+1))
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(payload[start : end+1])
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	outDir := t.TempDir()
	downloader := NewDirectDownloader(nil, nil)
	res, err := downloader.Download(context.Background(), DownloadRequest{
		OutputDir: outDir,
		FileName:  "test_video",
		VideoInfo: &DouyinVideoInfo{
			Data: DouyinAwemeDetail{
				AwemeID:  "998877",
				Desc:     "测试抖音视频",
				ShareURL: "https://www.douyin.com/video/998877",
				Video: DouyinVideoData{
					PlayAddr: DouyinMediaURL{URLList: []string{srv.URL + "/video.mp4"}},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("Download failed: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(outDir, "test_video.mp4"))
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("downloaded content mismatch: got %d bytes, want %d", len(got), len(payload))
	}
	if res.FileSize != int64(len(payload)) || res.Title != "测试抖音视频" {
		t.Fatalf("unexpected DownloadResult: %+v", res)
	}
}

func TestDirectChunkDL_MultiChunkAndCorruptStateRecovery(t *testing.T) {
	payload := []byte(strings.Repeat("abcdefghij", 10)) // 100 bytes
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			return
		}
		rng := r.Header.Get("Range")
		parts := strings.Split(strings.TrimPrefix(rng, "bytes="), "-")
		start, _ := strconv.Atoi(parts[0])
		end, _ := strconv.Atoi(parts[1])
		if end >= len(payload) {
			end = len(payload) - 1
		}
		w.Header().Set("Content-Length", strconv.Itoa(end-start+1))
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[start : end+1])
	}))
	defer srv.Close()

	outFile := filepath.Join(t.TempDir(), "multi.mp4")
	stateFile := outFile + ".dl.json"
	// Write corrupt state with chunk_size=0 and completed_chunks=null to verify no panic
	corruptJSON := fmt.Sprintf(`{"output_file":%q,"total_size":100,"chunk_size":0,"completed_chunks":null}`, outFile)
	if err := os.WriteFile(stateFile, []byte(corruptJSON), 0o644); err != nil {
		t.Fatalf("write corrupt state: %v", err)
	}

	dl := &directChunkDL{
		url:             srv.URL + "/video.mp4",
		outputFile:      outFile,
		stateFile:       stateFile,
		numWorkers:      3,
		chunkSize:       30,
		completedChunks: make(map[int]bool),
		logger:          zap.NewNop(),
	}
	if err := dl.run(context.Background()); err != nil {
		t.Fatalf("multi-chunk download failed: %v", err)
	}
	got, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("content mismatch: got %d bytes, want %d", len(got), len(payload))
	}
	if _, err := os.Stat(stateFile); !os.IsNotExist(err) {
		t.Fatalf("expected state file to be removed, stat err=%v", err)
	}
}

func TestDirectChunkDL_NoRangeFallsBackToStream(t *testing.T) {
	payload := []byte("stream-only-video-payload")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	outDir := t.TempDir()
	downloader := NewDirectDownloader(nil, nil)
	res, err := downloader.Download(context.Background(), DownloadRequest{
		OutputDir: outDir,
		FileName:  "stream_only",
		VideoInfo: &DouyinVideoInfo{
			Data: DouyinAwemeDetail{
				AwemeID: "123",
				Video:   DouyinVideoData{PlayAddr: DouyinMediaURL{URLList: []string{srv.URL + "/v.mp4"}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("stream fallback failed: %v", err)
	}
	if res.FileSize != int64(len(payload)) {
		t.Fatalf("FileSize = %d, want %d", res.FileSize, len(payload))
	}
}
