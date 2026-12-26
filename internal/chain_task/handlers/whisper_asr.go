package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
)

const whisperAPIMaxChunkBytes = 20 * 1024 * 1024

var srtTimestampLinePattern = regexp.MustCompile(`^(\d{2}):(\d{2}):(\d{2})[,.](\d{3})\s*-->\s*(\d{2}):(\d{2}):(\d{2})[,.](\d{3})(.*)$`)

func resolveWhisperAPIEndpoint(baseURL string) (string, error) {
	trimmed := strings.TrimSpace(baseURL)
	if trimmed == "" {
		return "", fmt.Errorf("未配置 Whisper API 地址 (api_base_url)")
	}
	trimmed = strings.TrimRight(trimmed, "/")
	if strings.HasSuffix(trimmed, "/audio/transcriptions") {
		return trimmed, nil
	}
	return trimmed + "/audio/transcriptions", nil
}

// transcribeWithWhisperAPI 使用 OpenAI 兼容的 /v1/audio/transcriptions 接口进行多语种语音识别（支持 OpenAI / Groq / SiliconFlow / 自托管 faster-whisper）。
func transcribeWithWhisperAPI(
	ctx context.Context,
	cfg types.WhisperConfig,
	proxyCfg types.ProxyConfig,
	audioPath string,
	language string,
) (string, error) {
	endpoint, err := resolveWhisperAPIEndpoint(cfg.APIBaseURL)
	if err != nil {
		return "", err
	}

	info, err := os.Stat(audioPath)
	if err != nil {
		return "", fmt.Errorf("音频文件不可读: %w", err)
	}

	// 大于 20MB 时自动分段切片，避免触发 OpenAI/Groq 25MB 单文件限制
	if info.Size() > whisperAPIMaxChunkBytes {
		segDir, segPaths, splitErr := splitAudioForWhisperAPI(audioPath, bcutSegmentSeconds)
		if splitErr != nil {
			return "", fmt.Errorf("音频超过 20MB 且切分失败，无法直接上传至 Whisper API: %w", splitErr)
		}
		defer os.RemoveAll(segDir)
		if len(segPaths) == 1 {
			return callWhisperAPISingle(ctx, endpoint, cfg, proxyCfg, segPaths[0], language)
		}
		var parts []string
		nextIndex := 1
		var offsetMs int64
		for i, seg := range segPaths {
			srtChunk, chunkErr := callWhisperAPISingle(ctx, endpoint, cfg, proxyCfg, seg, language)
			if chunkErr != nil {
				return "", fmt.Errorf("Whisper API 片段 %d/%d 转录失败: %w", i+1, len(segPaths), chunkErr)
			}
			shifted, count := shiftAndRenumberSRT(srtChunk, offsetMs, nextIndex)
			if strings.TrimSpace(shifted) != "" {
				parts = append(parts, shifted)
				nextIndex += count
			}
			segDurSec := probeAudioDuration(seg)
			if segDurSec > 0 {
				offsetMs += int64(math.Round(segDurSec * 1000))
			} else {
				offsetMs += int64(bcutSegmentSeconds) * 1000
			}
		}
		return strings.Join(parts, "\n\n") + "\n", nil
	}

	return callWhisperAPISingle(ctx, endpoint, cfg, proxyCfg, audioPath, language)
}

func splitAudioForWhisperAPI(audioPath string, segmentSeconds int) (string, []string, error) {
	segmentsRoot := filepath.Join(filepath.Dir(audioPath), "bcut_segments")
	if err := os.MkdirAll(segmentsRoot, 0755); err != nil {
		return "", nil, err
	}
	segDir, err := os.MkdirTemp(segmentsRoot, "whisper-*")
	if err != nil {
		return "", nil, err
	}
	outputPattern := filepath.Join(segDir, "segment_%04d.mp3")
	command := []string{
		"ffmpeg", "-y", "-i", audioPath, "-vn", "-ac", "1", "-ar", "16000", "-b:a", "64k",
		"-f", "segment", "-segment_time", strconv.Itoa(segmentSeconds), "-reset_timestamps", "1", outputPattern,
	}
	if out, err := runASRCommandWithTimeout(command, defaultASRSplitCommandTimeout, nil); err != nil {
		_ = os.RemoveAll(segDir)
		return "", nil, fmt.Errorf("ffmpeg 切分音频失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	segments, err := filepath.Glob(filepath.Join(segDir, "segment_*.mp3"))
	if err != nil || len(segments) == 0 {
		_ = os.RemoveAll(segDir)
		return "", nil, fmt.Errorf("ffmpeg 未生成音频片段")
	}
	sort.Strings(segments)
	return segDir, segments, nil
}

func callWhisperAPISingle(
	ctx context.Context,
	endpoint string,
	cfg types.WhisperConfig,
	proxyCfg types.ProxyConfig,
	audioPath string,
	language string,
) (string, error) {
	f, err := os.Open(audioPath)
	if err != nil {
		return "", fmt.Errorf("打开音频文件失败: %w", err)
	}
	defer f.Close()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	part, err := writer.CreateFormFile("file", filepath.Base(audioPath))
	if err != nil {
		return "", fmt.Errorf("构建上传表单失败: %w", err)
	}
	if _, err := io.Copy(part, f); err != nil {
		return "", fmt.Errorf("读取音频内容失败: %w", err)
	}

	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = "whisper-1"
	}
	_ = writer.WriteField("model", model)
	_ = writer.WriteField("response_format", "srt")

	baseLang := normalizeSubtitleLangBase(language)
	if baseLang != "" && baseLang != "auto" {
		_ = writer.WriteField("language", baseLang)
	}

	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("关闭表单失败: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return "", fmt.Errorf("创建 Whisper API 请求失败: %w", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if key := strings.TrimSpace(cfg.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}

	client := newProxyAwareHTTPClient(proxyCfg, endpoint, 10*time.Minute)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("请求 Whisper API 失败: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	if err != nil {
		return "", fmt.Errorf("读取 Whisper API 响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(respBytes))
		if len(snippet) > 300 {
			snippet = snippet[:300]
		}
		return "", fmt.Errorf("Whisper API 返回 HTTP %d: %s", resp.StatusCode, snippet)
	}

	rawText := strings.TrimSpace(string(respBytes))
	if rawText == "" {
		return "", fmt.Errorf("Whisper API 返回空字幕")
	}

	// 部分兼容端点即使请求 srt 仍返回 JSON（{"text":"...", "segments":[...]}），自动转为 SRT；解析失败则报错而非把 JSON 写进 .srt
	if strings.HasPrefix(rawText, "{") {
		srt, convErr := convertWhisperJSONToSRT(respBytes)
		if convErr != nil || strings.TrimSpace(srt) == "" {
			return "", fmt.Errorf("Whisper API 返回了无法转换为 SRT 的 JSON 响应: %v", convErr)
		}
		return srt, nil
	}

	return rawText + "\n", nil
}

func convertWhisperJSONToSRT(raw []byte) (string, error) {
	var parsed struct {
		Text     string `json:"text"`
		Segments []struct {
			Start float64 `json:"start"`
			End   float64 `json:"end"`
			Text  string  `json:"text"`
		} `json:"segments"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", err
	}

	var buf strings.Builder
	if len(parsed.Segments) > 0 {
		idx := 1
		for _, seg := range parsed.Segments {
			text := strings.TrimSpace(seg.Text)
			if text == "" {
				continue
			}
			startMs := int64(math.Round(seg.Start * 1000))
			endMs := int64(math.Round(seg.End * 1000))
			if endMs <= startMs {
				endMs = startMs + 2000
			}
			buf.WriteString(fmt.Sprintf("%d\n%s --> %s\n%s\n\n", idx, formatSRTMilliseconds(startMs), formatSRTMilliseconds(endMs), text))
			idx++
		}
		return buf.String(), nil
	}

	text := strings.TrimSpace(parsed.Text)
	if text == "" {
		return "", fmt.Errorf("empty transcript")
	}
	return fmt.Sprintf("1\n00:00:00,000 --> 00:00:10,000\n%s\n", text), nil
}

func formatSRTMilliseconds(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	hours := ms / 3600000
	ms %= 3600000
	minutes := ms / 60000
	ms %= 60000
	seconds := ms / 1000
	millis := ms % 1000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", hours, minutes, seconds, millis)
}

func shiftAndRenumberSRT(srt string, offsetMs int64, startIndex int) (string, int) {
	lines := strings.Split(strings.ReplaceAll(srt, "\r\n", "\n"), "\n")
	var out []string
	curIndex := startIndex
	count := 0

	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if m := srtTimestampLinePattern.FindStringSubmatch(line); m != nil {
			startMs := parseSRTTimeParts(m[1], m[2], m[3], m[4]) + offsetMs
			endMs := parseSRTTimeParts(m[5], m[6], m[7], m[8]) + offsetMs
			if len(out) > 0 && isNumber(strings.TrimSpace(out[len(out)-1])) {
				out[len(out)-1] = strconv.Itoa(curIndex)
			} else {
				out = append(out, strconv.Itoa(curIndex))
			}
			curIndex++
			count++
			out = append(out, fmt.Sprintf("%s --> %s%s", formatSRTMilliseconds(startMs), formatSRTMilliseconds(endMs), m[9]))
			continue
		}
		out = append(out, lines[i])
	}
	return strings.TrimSpace(strings.Join(out, "\n")), count
}

func parseSRTTimeParts(h, m, s, ms string) int64 {
	hh, _ := strconv.ParseInt(h, 10, 64)
	mm, _ := strconv.ParseInt(m, 10, 64)
	ss, _ := strconv.ParseInt(s, 10, 64)
	milli, _ := strconv.ParseInt(ms, 10, 64)
	return hh*3600000 + mm*60000 + ss*1000 + milli
}

// transcribeWithWhisperCLI 调用本地 whisper.cpp / whisper-cli 生成多语种 SRT 字幕。
func transcribeWithWhisperCLI(
	ctx context.Context,
	cfg types.WhisperConfig,
	audioPath string,
	language string,
	outputDir string,
) (string, error) {
	binary := strings.TrimSpace(cfg.BinaryPath)
	if binary == "" {
		for _, candidate := range []string{"whisper-cli", "whisper-cpp", "whisper"} {
			if p, err := exec.LookPath(candidate); err == nil && p != "" {
				binary = p
				break
			}
		}
	}
	if binary == "" {
		return "", fmt.Errorf("未找到本地 whisper-cli 可执行文件，请在设置中填写 binary_path 或将其加入 PATH")
	}

	modelPath := strings.TrimSpace(cfg.ModelPath)
	if modelPath == "" {
		return "", fmt.Errorf("未配置本地 Whisper 模型路径 (model_path)")
	}
	if _, err := os.Stat(modelPath); err != nil {
		return "", fmt.Errorf("本地 Whisper 模型文件不存在: %s", modelPath)
	}

	workDir, err := os.MkdirTemp(outputDir, "whisper-cli-*")
	if err != nil {
		return "", fmt.Errorf("创建 whisper-cli 临时目录失败: %w", err)
	}
	defer os.RemoveAll(workDir)

	inputAudio := audioPath
	if strings.ToLower(filepath.Ext(audioPath)) != ".wav" {
		tempWav := filepath.Join(workDir, "whisper_input_16k.wav")
		convCmd := exec.CommandContext(ctx, "ffmpeg", "-y", "-i", audioPath, "-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", tempWav)
		if out, err := convCmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("转换 16kHz WAV 失败: %w: %s", err, strings.TrimSpace(string(out)))
		}
		inputAudio = tempWav
	}

	outBase := filepath.Join(workDir, "whisper_cli_out")
	args := []string{"-m", modelPath, "-f", inputAudio, "-osrt", "-of", outBase}
	if baseLang := normalizeSubtitleLangBase(language); baseLang != "" && baseLang != "auto" {
		args = append(args, "-l", baseLang)
	} else {
		args = append(args, "-l", "auto")
	}
	if cfg.Threads > 0 {
		args = append(args, "-t", strconv.Itoa(cfg.Threads))
	}

	cmd := exec.CommandContext(ctx, binary, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("whisper-cli 执行失败: %w: %s", err, strings.TrimSpace(string(out)))
	}

	srtPath := outBase + ".srt"
	defer os.Remove(srtPath)
	data, err := os.ReadFile(srtPath)
	if err != nil {
		return "", fmt.Errorf("读取 whisper-cli 输出字幕失败: %w", err)
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return "", fmt.Errorf("whisper-cli 生成了空字幕文件")
	}
	return text + "\n", nil
}
