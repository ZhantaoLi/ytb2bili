package tikhub

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ZhantaoLi/ytb2bili/pkg/utils"
	"go.uber.org/zap"
)

const (
	directResolveTimeout = 30 * time.Second
	directDLChunkSize    = int64(5 * 1024 * 1024) // 5 MB
	directDLWorkers      = 8
	directDLMaxRetries   = 3
	directDLRetryDelay   = 2 * time.Second
	directDLTimeout      = 120 * time.Second
	directDouyinMobileUA = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) EdgiOS/121.0.2277.107 Version/17.0 Mobile/15E148 Safari/604.1"
)

var (
	directAwemeIDRe = regexp.MustCompile(`/video/(\d+)`)
	routerDataRe    = regexp.MustCompile(`window\._ROUTER_DATA\s*=\s*(.*?)</script>`)
)

// ─── DirectResolver ────────────────────────────────────────────────────────────

// DirectResolver resolves Douyin share URLs by scraping iesdouyin.com directly,
// without requiring a TikHub API key. The no-watermark video URL is obtained by
// replacing "playwm" with "play" in the page's play_addr.url_list.
type DirectResolver struct {
	http   *http.Client
	logger *zap.Logger
}

func NewDirectResolver(logger *zap.Logger) *DirectResolver {
	if logger == nil {
		logger = zap.NewNop()
	}
	return &DirectResolver{
		http:   &http.Client{Timeout: directResolveTimeout},
		logger: logger,
	}
}

// Resolve implements tikhub.Resolver.
func (r *DirectResolver) Resolve(ctx context.Context, input string) (*DouyinVideoInfo, error) {
	shareURL, err := parseDouyinShareURLInput(input)
	if err != nil {
		return nil, err
	}

	// Expand short URLs (v.douyin.com → real page URL)
	realURL := shareURL
	if parsedShare, parseErr := url.Parse(shareURL); parseErr == nil && utils.HostMatchesDomain(parsedShare.Hostname(), "v.douyin.com") {
		realURL, err = r.expandShortURL(ctx, shareURL)
		if err != nil {
			return nil, fmt.Errorf("expand short url: %w", err)
		}
		r.logger.Debug("expanded short url", zap.String("from", shareURL), zap.String("to", realURL))
	}

	awemeID := extractDirectAwemeID(realURL)
	if awemeID == "" {
		return nil, fmt.Errorf("cannot extract aweme id from url: %s", realURL)
	}

	info, err := r.scrapeIesDY(ctx, awemeID, shareURL)
	if err != nil {
		return nil, fmt.Errorf("scrape iesdouyin.com: %w", err)
	}
	r.logger.Info("Douyin video resolved (direct)",
		zap.String("aweme_id", info.Data.AwemeID),
		zap.String("title", info.Data.Desc),
	)
	return info, nil
}

func (r *DirectResolver) expandShortURL(ctx context.Context, shortURL string) (string, error) {
	parsedShort, err := utils.ValidatePublicHTTPURL(shortURL)
	if err != nil || !utils.HostMatchesDomain(parsedShort.Hostname(), "v.douyin.com") {
		return "", fmt.Errorf("invalid douyin short url")
	}
	client := &http.Client{
		Timeout: directResolveTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, shortURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", directDouyinMobileUA)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		if loc := resp.Header.Get("Location"); loc != "" {
			if _, locErr := utils.ValidatePublicHTTPURL(loc); locErr != nil {
				return "", fmt.Errorf("unsafe redirect location: %w", locErr)
			}
			return loc, nil
		}
	}
	return req.URL.String(), nil
}

func extractDirectAwemeID(rawURL string) string {
	if m := directAwemeIDRe.FindStringSubmatch(rawURL); len(m) > 1 {
		return m[1]
	}
	u, err := url.Parse(rawURL)
	if err == nil {
		if id := u.Query().Get("modal_id"); id != "" {
			return id
		}
	}
	return ""
}

func (r *DirectResolver) scrapeIesDY(ctx context.Context, awemeID, originalShareURL string) (*DouyinVideoInfo, error) {
	scrapeURL := fmt.Sprintf("https://www.iesdouyin.com/share/video/%s", awemeID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, scrapeURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", directDouyinMobileUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")

	resp, err := r.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("iesdouyin returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, err
	}

	// Extract window._ROUTER_DATA = {...}</script>
	matches := routerDataRe.FindSubmatch(body)
	if len(matches) < 2 {
		return nil, fmt.Errorf("window._ROUTER_DATA not found in page")
	}

	var routerData struct {
		LoaderData map[string]json.RawMessage `json:"loaderData"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(matches[1]), &routerData); err != nil {
		return nil, fmt.Errorf("parse _ROUTER_DATA: %w", err)
	}

	var pageRaw json.RawMessage
	for _, key := range []string{"video_(id)/page", "note_(id)/page"} {
		if v, ok := routerData.LoaderData[key]; ok {
			pageRaw = v
			break
		}
	}
	if pageRaw == nil {
		return nil, fmt.Errorf("video page key not found in loaderData")
	}

	var page struct {
		VideoInfoRes struct {
			ItemList []struct {
				AwemeID string `json:"aweme_id"`
				Desc    string `json:"desc"`
				Author  struct {
					UID      string `json:"uid"`
					Nickname string `json:"nickname"`
					SecUID   string `json:"sec_uid"`
				} `json:"author"`
				Video struct {
					Cover struct {
						URLList []string `json:"url_list"`
					} `json:"cover"`
					PlayAddr struct {
						URLList []string `json:"url_list"`
					} `json:"play_addr"`
				} `json:"video"`
				CreateTime int64 `json:"create_time"`
			} `json:"item_list"`
		} `json:"videoInfoRes"`
	}
	if err := json.Unmarshal(pageRaw, &page); err != nil {
		return nil, fmt.Errorf("parse video page data: %w", err)
	}
	if len(page.VideoInfoRes.ItemList) == 0 {
		return nil, fmt.Errorf("item_list is empty in page data")
	}

	item := page.VideoInfoRes.ItemList[0]

	// No-watermark URL: replace playwm with play (validate public http/https URL)
	var videoURLList []string
	if rawVideoURL := firstNonEmptyURL(item.Video.PlayAddr.URLList); rawVideoURL != "" {
		candidate := strings.ReplaceAll(rawVideoURL, "playwm", "play")
		if _, urlErr := utils.ValidatePublicHTTPURL(candidate); urlErr == nil {
			videoURLList = []string{candidate}
		}
	}

	var coverURLList []string
	if rawCoverURL := firstNonEmptyURL(item.Video.Cover.URLList); rawCoverURL != "" {
		if _, urlErr := utils.ValidatePublicHTTPURL(rawCoverURL); urlErr == nil {
			coverURLList = []string{rawCoverURL}
		}
	}

	resolvedID := strings.TrimSpace(item.AwemeID)
	if resolvedID == "" {
		resolvedID = awemeID
	}

	return &DouyinVideoInfo{
		Code: 0,
		Data: DouyinAwemeDetail{
			AwemeID:    resolvedID,
			Desc:       strings.TrimSpace(item.Desc),
			ShareURL:   fmt.Sprintf("https://www.douyin.com/video/%s", resolvedID),
			CreateTime: item.CreateTime,
			Author: DouyinAuthorInfo{
				UID:      item.Author.UID,
				Nickname: item.Author.Nickname,
				SecUID:   item.Author.SecUID,
			},
			Video: DouyinVideoData{
				Cover: DouyinImage{URLList: coverURLList},
				PlayAddr: DouyinMediaURL{
					URLList: videoURLList,
				},
			},
		},
	}, nil
}

// ─── DirectDownloader ─────────────────────────────────────────────────────────

// DirectDownloader downloads Douyin videos using HTTP Range-based concurrent
// chunking with resume support, without requiring a TikHub API key.
// Pass any Resolver implementation to resolve share URLs.
type DirectDownloader struct {
	resolver Resolver
	logger   *zap.Logger
}

func NewDirectDownloader(resolver Resolver, logger *zap.Logger) *DirectDownloader {
	if logger == nil {
		logger = zap.NewNop()
	}
	var r Resolver
	if resolver != nil {
		r = resolver
	}
	return &DirectDownloader{resolver: r, logger: logger}
}

// Download implements tikhub.Downloader.
func (d *DirectDownloader) Download(ctx context.Context, req DownloadRequest) (*DownloadResult, error) {
	info, err := d.resolveVideoInfo(ctx, req)
	if err != nil {
		return nil, err
	}

	videoURL, err := selectBestDouyinVideoURL(info)
	if err != nil {
		return nil, err
	}

	videoID := resolveDouyinDownloadID(req.ShareURL, info.Data.ShareURL, info.Data.AwemeID, videoURL)
	outputDir := strings.TrimSpace(req.OutputDir)
	if outputDir == "" {
		return nil, fmt.Errorf("output_dir is required")
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return nil, fmt.Errorf("create output dir: %w", err)
	}

	fileName := normalizeDouyinFileName(req.FileName, videoID)
	filePath := filepath.Join(outputDir, fileName)
	if !filepath.IsAbs(filePath) {
		if absPath, absErr := filepath.Abs(filePath); absErr == nil {
			filePath = absPath
		}
	}

	dl := &directChunkDL{
		url:             videoURL,
		outputFile:      filePath,
		stateFile:       filePath + ".dl.json",
		numWorkers:      directDLWorkers,
		chunkSize:       directDLChunkSize,
		completedChunks: make(map[int]bool),
		logger:          d.logger,
	}
	if err := dl.run(ctx); err != nil {
		return nil, fmt.Errorf("download douyin video: %w", err)
	}

	stat, err := os.Stat(filePath)
	if err != nil {
		return nil, fmt.Errorf("stat downloaded file: %w", err)
	}

	result := &DownloadResult{
		VideoID:          videoID,
		Title:            strings.TrimSpace(info.Data.Desc),
		FilePath:         filePath,
		FileName:         filepath.Base(filePath),
		FileSize:         stat.Size(),
		URL:              videoURL,
		ResolvedShareURL: strings.TrimSpace(info.Data.ShareURL),
	}
	d.logger.Info("Douyin video downloaded (direct)",
		zap.String("video_id", result.VideoID),
		zap.String("path", result.FilePath),
		zap.Int64("size", result.FileSize),
	)
	return result, nil
}

func (d *DirectDownloader) resolveVideoInfo(ctx context.Context, req DownloadRequest) (*DouyinVideoInfo, error) {
	if req.VideoInfo != nil {
		return req.VideoInfo, nil
	}
	if strings.TrimSpace(req.VideoInfoRaw) != "" {
		return parseDouyinVideoInfoRaw(req.VideoInfoRaw)
	}
	if strings.TrimSpace(req.ShareURL) == "" {
		return nil, fmt.Errorf("share_url or video_info is required")
	}
	if d.resolver == nil {
		return nil, fmt.Errorf("share_url download requires a resolver")
	}
	return d.resolver.Resolve(ctx, req.ShareURL)
}

// ─── directChunkDL ────────────────────────────────────────────────────────────

type directChunkState struct {
	OutputFile      string       `json:"output_file"`
	TotalSize       int64        `json:"total_size"`
	ChunkSize       int64        `json:"chunk_size"`
	CompletedChunks map[int]bool `json:"completed_chunks"`
}

type directChunkDL struct {
	url             string
	outputFile      string
	stateFile       string
	numWorkers      int
	chunkSize       int64
	totalSize       int64
	downloaded      int64
	completedChunks map[int]bool
	mu              sync.Mutex
	logger          *zap.Logger
}

func (d *directChunkDL) run(ctx context.Context) error {
	_ = d.loadState()

	if d.totalSize == 0 {
		if err := d.fetchContentLength(ctx); err != nil {
			// Server doesn't support Range — fall back to single-thread stream
			d.logger.Debug("server doesn't support Range, using stream download")
			return d.streamDownload(ctx)
		}
	}

	chunks := d.calcChunks()
	var pending []int
	for _, idx := range chunks {
		if !d.completedChunks[idx] {
			pending = append(pending, idx)
		}
	}

	if len(pending) == 0 {
		if err := d.mergeChunks(len(chunks)); err != nil {
			return fmt.Errorf("merge chunks: %w", err)
		}
		d.removeState()
		return nil
	}

	d.logger.Info("starting chunked download",
		zap.Float64("size_mb", float64(d.totalSize)/1024/1024),
		zap.Int("chunks", len(chunks)),
		zap.Int("workers", d.numWorkers),
		zap.Int("pending", len(pending)),
	)

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	chunkCh := make(chan int, len(pending))
	errCh := make(chan error, len(pending))
	var wg sync.WaitGroup

	for i := 0; i < d.numWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range chunkCh {
				if runCtx.Err() != nil {
					return
				}
				if err := d.downloadChunk(runCtx, idx); err != nil {
					errCh <- fmt.Errorf("chunk %d: %w", idx, err)
					cancel()
					return
				}
			}
		}()
	}

	for _, idx := range pending {
		chunkCh <- idx
	}
	close(chunkCh)
	wg.Wait()
	close(errCh)

	for err := range errCh {
		for _, idx := range chunks {
			_ = os.Remove(fmt.Sprintf("%s.part%d", d.outputFile, idx))
		}
		return err
	}

	if err := d.mergeChunks(len(chunks)); err != nil {
		return fmt.Errorf("merge chunks: %w", err)
	}
	d.removeState()
	return nil
}

func (d *directChunkDL) fetchContentLength(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, d.url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", directDouyinMobileUA)
	req.Header.Set("Referer", "https://www.douyin.com/")

	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HEAD returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength <= 0 {
		return fmt.Errorf("invalid Content-Length: %d", resp.ContentLength)
	}
	if !strings.Contains(strings.ToLower(resp.Header.Get("Accept-Ranges")), "bytes") {
		return fmt.Errorf("server does not advertise Accept-Ranges: bytes")
	}
	d.totalSize = resp.ContentLength
	return nil
}

func (d *directChunkDL) calcChunks() []int {
	if d.chunkSize <= 0 {
		d.chunkSize = directDLChunkSize
	}
	n := int(d.totalSize / d.chunkSize)
	if d.totalSize%d.chunkSize != 0 {
		n++
	}
	chunks := make([]int, n)
	for i := range chunks {
		chunks[i] = i
	}
	return chunks
}

func (d *directChunkDL) downloadChunk(ctx context.Context, idx int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	start := int64(idx) * d.chunkSize
	end := start + d.chunkSize - 1
	if end >= d.totalSize {
		end = d.totalSize - 1
	}
	tmpFile := fmt.Sprintf("%s.part%d", d.outputFile, idx)

	// Already complete?
	if fi, err := os.Stat(tmpFile); err == nil && fi.Size() == end-start+1 {
		d.markDone(idx, fi.Size())
		return nil
	}

	var lastErr error
	for retry := 0; retry <= directDLMaxRetries; retry++ {
		if retry > 0 {
			timer := time.NewTimer(directDLRetryDelay * time.Duration(retry))
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		if err := d.downloadChunkOnce(ctx, idx, start, end, tmpFile); err == nil {
			return nil
		} else {
			lastErr = err
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
	}
	return fmt.Errorf("failed after %d retries: %w", directDLMaxRetries, lastErr)
}

func (d *directChunkDL) downloadChunkOnce(ctx context.Context, idx int, start, end int64, tmpFile string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	req.Header.Set("User-Agent", directDouyinMobileUA)
	req.Header.Set("Referer", "https://www.douyin.com/")

	resp, err := (&http.Client{Timeout: directDLTimeout}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	fullSingleChunk := start == 0 && end == d.totalSize-1
	if resp.StatusCode != http.StatusPartialContent && !(resp.StatusCode == http.StatusOK && fullSingleChunk) {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	f, err := os.Create(tmpFile)
	if err != nil {
		return err
	}

	written, copyErr := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmpFile)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpFile)
		return closeErr
	}

	expect := end - start + 1
	if written != expect {
		_ = os.Remove(tmpFile)
		return fmt.Errorf("size mismatch: expected %d got %d", expect, written)
	}
	d.markDone(idx, written)
	return nil
}

func (d *directChunkDL) markDone(idx int, size int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.completedChunks == nil {
		d.completedChunks = make(map[int]bool)
	}
	if !d.completedChunks[idx] {
		d.completedChunks[idx] = true
		atomic.AddInt64(&d.downloaded, size)
		_ = d.saveState()
	}
}

func (d *directChunkDL) mergeChunks(n int) error {
	tmpOut := d.outputFile + ".tmp"
	out, err := os.Create(tmpOut)
	if err != nil {
		return err
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpOut)
		}
	}()

	for i := 0; i < n; i++ {
		part := fmt.Sprintf("%s.part%d", d.outputFile, i)
		f, err := os.Open(part)
		if err != nil {
			_ = out.Close()
			return fmt.Errorf("open part%d: %w", i, err)
		}
		_, copyErr := io.Copy(out, f)
		_ = f.Close()
		if copyErr != nil {
			_ = out.Close()
			return fmt.Errorf("write part%d: %w", i, copyErr)
		}
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpOut, d.outputFile); err != nil {
		return err
	}
	cleanupTmp = false

	for i := 0; i < n; i++ {
		_ = os.Remove(fmt.Sprintf("%s.part%d", d.outputFile, i))
	}
	return nil
}

func (d *directChunkDL) streamDownload(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", directDouyinMobileUA)
	req.Header.Set("Referer", "https://www.douyin.com/")

	resp, err := (&http.Client{Timeout: directDLTimeout}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	out, err := os.Create(d.outputFile)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, resp.Body)
	return err
}

func (d *directChunkDL) saveState() error {
	state := directChunkState{
		OutputFile:      d.outputFile,
		TotalSize:       d.totalSize,
		ChunkSize:       d.chunkSize,
		CompletedChunks: d.completedChunks,
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	tmpPath := d.stateFile + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpPath, d.stateFile)
}

func (d *directChunkDL) loadState() error {
	data, err := os.ReadFile(d.stateFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var state directChunkState
	if err := json.Unmarshal(data, &state); err != nil {
		return err
	}
	if state.OutputFile != d.outputFile || state.TotalSize <= 0 || state.ChunkSize <= 0 {
		return nil // stale or corrupt state
	}
	d.totalSize = state.TotalSize
	d.chunkSize = state.ChunkSize
	if state.CompletedChunks == nil {
		d.completedChunks = make(map[int]bool)
	} else {
		d.completedChunks = state.CompletedChunks
	}

	// Verify completed part files still exist with expected size, and rebuild downloaded byte count
	for idx := range d.completedChunks {
		start := int64(idx) * d.chunkSize
		if idx < 0 || start >= d.totalSize {
			delete(d.completedChunks, idx)
			continue
		}
		end := start + d.chunkSize - 1
		if end >= d.totalSize {
			end = d.totalSize - 1
		}
		expect := end - start + 1
		partPath := fmt.Sprintf("%s.part%d", d.outputFile, idx)
		if fi, statErr := os.Stat(partPath); statErr != nil || fi.Size() != expect {
			delete(d.completedChunks, idx)
			continue
		}
		d.downloaded += expect
	}
	d.logger.Debug("resume download", zap.Int("completed_chunks", len(d.completedChunks)))
	return nil
}

func (d *directChunkDL) removeState() {
	os.Remove(d.stateFile)
}
