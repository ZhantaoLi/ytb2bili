package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/base"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/pkg/cos"
	"github.com/ZhantaoLi/ytb2bili/pkg/utils"
	"gorm.io/gorm"
)

type TranslateSubtitle struct {
	base.BaseTask
	App        *core.AppServer
	DB         *gorm.DB
	APIKey     string
	GroupSize  int
	MaxWorkers int // 最大并发数
}

func NewTranslateSubtitle(name string, app *core.AppServer, stateManager *manager.StateManager, client *cos.CosClient, db *gorm.DB, apiKey string) *TranslateSubtitle {
	return &TranslateSubtitle{
		BaseTask: base.BaseTask{
			Name:         name,
			StateManager: stateManager,
			Client:       client,
		},
		App:        app,
		DB:         db,
		APIKey:     "", // 不再固化API Key，运行时动态获取
		GroupSize:  25, // 每组25句，减少API调用次数
		MaxWorkers: 3,  // 最多3个并发，避免API限制
	}
}

// getCurrentAPIKey 获取当前的DeepSeek API Key（实时从配置快照中读取）
func (t *TranslateSubtitle) getCurrentAPIKey() (string, error) {
	cfg := t.App.Config.GetDeepSeekConfig()
	if !cfg.Enabled {
		return "", fmt.Errorf("DeepSeek 翻译服务未启用")
	}

	if strings.TrimSpace(cfg.ApiKey) == "" {
		return "", fmt.Errorf("DeepSeek API Key 未配置")
	}

	return cfg.ApiKey, nil
}

func (t *TranslateSubtitle) getTranslationProviders() []string {
	var providers []string
	if cfg := t.App.Config.GetDeepLXConfig(); cfg.Enabled && strings.TrimSpace(cfg.Endpoint) != "" {
		providers = append(providers, "deeplx")
	}
	if cfg := t.App.Config.GetOpenAICompatibleConfig(); cfg.Enabled && strings.TrimSpace(cfg.BaseURL) != "" && strings.TrimSpace(cfg.Model) != "" {
		providers = append(providers, "openai_compatible")
	}
	if _, err := t.getCurrentAPIKey(); err == nil {
		providers = append(providers, "deepseek")
	}
	providers = append(providers, "free")
	return providers
}

func (t *TranslateSubtitle) getTranslationProvider() string {
	providers := t.getTranslationProviders()
	return providers[0]
}

// SRTEntry SRT字幕条目
type SRTEntry struct {
	Index    int
	TimeCode string
	Text     string
}

func (t *TranslateSubtitle) Execute(context map[string]interface{}) bool {
	t.App.Logger.Info("========================================")
	t.App.Logger.Infof("开始翻译字幕: VideoID=%s", t.StateManager.VideoID)
	t.App.Logger.Info("========================================")

	// 0. 若单视频显式跳过字幕，或上游字幕步骤已跳过，则翻译步骤自动跳过（不阻断任务链）
	if t.shouldSkipBecauseNoSubtitle(context) {
		reason := "上游字幕步骤已跳过或未生成源字幕，跳过字幕翻译"
		t.App.Logger.Infof("⏭️  %s (VideoID=%s)", reason, t.StateManager.VideoID)
		context["step_skipped"] = true
		context["skip_reason"] = reason
		return true
	}

	// 1. 检查英文字幕文件是否存在（由 GenerateSubtitles/Bcut 任务生成）
	enSRTPath, err := t.findSourceSRTPath()
	if err != nil {
		t.App.Logger.Warn("⚠️  英文字幕文件不存在，跳过翻译")
		context["error"] = "字幕源文件不存在，请先完成生成字幕步骤"
		return false
	}

	// 2. 读取并解析英文字幕文件
	srtContent, err := os.ReadFile(enSRTPath)
	if err != nil {
		t.App.Logger.Errorf("❌ 读取英文字幕文件失败: %v", err)
		context["error"] = "字幕文件读取失败，请确认字幕生成步骤已完成"
		return false
	}

	srtEntries, err := t.parseSRTContent(string(srtContent))
	if err != nil {
		t.App.Logger.Errorf("❌ 解析SRT文件失败: %v", err)
		context["error"] = "字幕文件格式错误，无法解析SRT内容"
		return false
	}

	if len(srtEntries) == 0 {
		t.App.Logger.Warn("⚠️  字幕内容为空，跳过翻译")
		return true
	}

	t.App.Logger.Infof("📝 找到 %d 条字幕", len(srtEntries))

	// 优先使用已配置的外部翻译提供方，未配置时回退免费翻译服务。
	provider := t.getTranslationProvider()
	t.App.Logger.Infof("🔑 使用字幕翻译提供方: %s", provider)

	// 3. 提取文本进行翻译
	var texts []string
	for _, entry := range srtEntries {
		texts = append(texts, entry.Text)
	}

	// 若源字幕本身已是中文（例如拉取到 YouTube 人工中文字幕），直接复用生成 zh.srt，避免重复翻译
	if isPredominantlyChinese(texts) {
		zhSRTPath := filepath.Join(t.StateManager.CurrentDir, "zh.srt")
		if err := os.WriteFile(zhSRTPath, srtContent, 0644); err != nil {
			t.App.Logger.Errorf("❌ 保存中文字幕失败: %v", err)
			context["error"] = "保存中文字幕文件失败，请检查磁盘空间和文件权限"
			return false
		}
		t.removeTranslationCheckpoint()
		context["en_srt_path"] = enSRTPath
		context["zh_srt_path"] = zhSRTPath
		context["translated_count"] = len(texts)
		t.App.Logger.Infof("✅ 检测到源字幕已是中文，直接保存为 %s（跳过翻译）", zhSRTPath)
		return true
	}

	// 4. 执行并发翻译
	totalGroups := (len(texts) + t.GroupSize - 1) / t.GroupSize
	t.App.Logger.Infof("开始并发翻译，每组 %d 句，共 %d 组，并发数: %d", t.GroupSize, totalGroups, t.MaxWorkers)

	translatedTexts, err := t.translateTextsInGroupsWithCheckpoint(enSRTPath, texts)
	if err != nil {
		t.App.Logger.Errorf("❌ 翻译失败（已完成分段已写入断点文件，重试可续翻）: %v", err)
		context["error"] = t.getTranslationError(err)
		return false
	}

	// 5. 生成中文字幕SRT
	translatedSRT := t.generateTranslatedSRTContent(srtEntries, translatedTexts)

	// 6. 保存中文字幕文件
	zhSRTPath := filepath.Join(t.StateManager.CurrentDir, "zh.srt")
	if err := os.WriteFile(zhSRTPath, []byte(translatedSRT), 0644); err != nil {
		t.App.Logger.Errorf("❌ 保存中文字幕失败: %v", err)
		context["error"] = "保存翻译字幕文件失败，请检查磁盘空间和文件权限"
		return false
	}
	t.removeTranslationCheckpoint()

	// 7. 字幕质量校验和优化
	optimizedPath, validationResult, err := t.validateAndOptimizeSubtitles(enSRTPath, zhSRTPath)
	if err != nil {
		t.App.Logger.Warnf("⚠️  字幕校验失败，使用原始翻译: %v", err)
	} else {
		if validationResult.MissingEntries > 0 {
			t.App.Logger.Infof("🔧 检测到 %d 个问题条目，已尝试修复 %d 个",
				validationResult.MissingEntries, len(validationResult.FixedEntries))

			if optimizedPath != "" {
				// 使用优化后的文件替换原文件
				if err := os.Rename(optimizedPath, zhSRTPath); err == nil {
					t.App.Logger.Info("✨ 已应用字幕优化结果")
				}
			}
		} else if optimizedPath != "" && optimizedPath != zhSRTPath {
			// 未应用优化时清理多余的 zh_optimized.srt，防止重复上传两份中文字幕
			_ = os.Remove(optimizedPath)
		}
	}

	// 8. 保存文件路径到 context
	context["en_srt_path"] = enSRTPath
	context["zh_srt_path"] = zhSRTPath
	context["translated_count"] = len(translatedTexts)

	// 添加校验结果信息
	if validationResult != nil {
		context["validation_result"] = map[string]interface{}{
			"total_entries":   validationResult.TotalEntries,
			"valid_entries":   validationResult.ValidEntries,
			"missing_entries": validationResult.MissingEntries,
			"fixed_entries":   len(validationResult.FixedEntries),
		}
	}

	t.App.Logger.Infof("✓ 中文字幕已保存: %s", zhSRTPath)
	t.App.Logger.Infof("✓ 翻译完成: %d/%d 条字幕", len(translatedTexts), len(texts))
	t.App.Logger.Info("========================================")

	return true
}

func (t *TranslateSubtitle) shouldSkipBecauseNoSubtitle(taskCtx map[string]interface{}) bool {
	if t == nil || t.StateManager == nil {
		return false
	}
	// 如果已经存在源字幕文件，则照常翻译
	if _, err := t.findSourceSRTPath(); err == nil {
		return false
	}
	if override, err := LoadVideoUploadConfigOverride(t.StateManager.CurrentDir); err == nil && override != nil && override.SkipSubtitles != nil && *override.SkipSubtitles {
		return true
	}
	if skipped, ok := taskCtx["step_skipped"].(bool); ok && skipped {
		return true
	}
	if t.DB != nil && strings.TrimSpace(t.StateManager.VideoID) != "" {
		var count int64
		if err := t.DB.Table("tb_task_steps").
			Where("video_id = ? AND step_name IN ? AND status = ?",
				t.StateManager.VideoID,
				[]string{"B站必剪转录", "生成字幕"},
				"skipped",
			).Count(&count).Error; err == nil && count > 0 {
			// 确保另一条分支也不是 completed
			var completedCount int64
			_ = t.DB.Table("tb_task_steps").
				Where("video_id = ? AND step_name IN ? AND status = ?",
					t.StateManager.VideoID,
					[]string{"B站必剪转录", "生成字幕"},
					"completed",
				).Count(&completedCount)
			if completedCount == 0 {
				return true
			}
		}
	}
	return false
}

func (t *TranslateSubtitle) findSourceSRTPath() (string, error) {
	if t.StateManager == nil {
		return "", fmt.Errorf("任务状态未初始化")
	}

	candidates := []string{
		t.StateManager.OriginalSRT,
		filepath.Join(t.StateManager.CurrentDir, "en.srt"),
		filepath.Join(t.StateManager.CurrentDir, fmt.Sprintf("%s.en.srt", t.StateManager.VideoID)),
		filepath.Join(t.StateManager.CurrentDir, fmt.Sprintf("%s.srt", t.StateManager.VideoID)),
	}

	seen := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		if _, ok := seen[candidate]; ok {
			continue
		}
		seen[candidate] = struct{}{}

		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}

	return "", fmt.Errorf("未找到字幕源文件")
}

// parseSRTContent 解析SRT文件内容
func (t *TranslateSubtitle) parseSRTContent(content string) ([]SRTEntry, error) {
	lines := strings.Split(content, "\n")
	var entries []SRTEntry
	var currentEntry SRTEntry
	var textLines []string
	stage := 0 // 0=等待序号, 1=等待时间码, 2=读取文本

	for _, line := range lines {
		line = strings.TrimSpace(line)

		if line == "" {
			// 空行表示一个条目结束
			if stage == 2 && len(textLines) > 0 {
				currentEntry.Text = strings.Join(textLines, "\n")
				entries = append(entries, currentEntry)
				textLines = nil
				stage = 0
			}
			continue
		}

		switch stage {
		case 0: // 读取序号
			var index int
			if _, err := fmt.Sscanf(line, "%d", &index); err == nil {
				currentEntry = SRTEntry{Index: index}
				stage = 1
			}
		case 1: // 读取时间码
			if strings.Contains(line, "-->") {
				currentEntry.TimeCode = line
				stage = 2
			}
		case 2: // 读取文本
			textLines = append(textLines, line)
		}
	}

	// 处理最后一个条目（如果文件末尾没有空行）
	if stage == 2 && len(textLines) > 0 {
		currentEntry.Text = strings.Join(textLines, "\n")
		entries = append(entries, currentEntry)
	}

	return entries, nil
}

// generateTranslatedSRTContent 生成翻译后的SRT内容（保持原时间轴）
func (t *TranslateSubtitle) generateTranslatedSRTContent(entries []SRTEntry, translatedTexts []string) string {
	var builder strings.Builder

	for i, entry := range entries {
		builder.WriteString(fmt.Sprintf("%d\n", entry.Index))
		builder.WriteString(fmt.Sprintf("%s\n", entry.TimeCode))

		if i < len(translatedTexts) {
			builder.WriteString(fmt.Sprintf("%s\n\n", translatedTexts[i]))
		} else {
			builder.WriteString(fmt.Sprintf("%s\n\n", entry.Text))
		}
	}

	return builder.String()
}

const translationCheckpointFile = "zh.translate.checkpoint.json"

type translationCheckpoint struct {
	SourceSRT     string           `json:"source_srt"`
	SourceModTime int64            `json:"source_mod_time,omitempty"`
	GroupSize     int              `json:"group_size"`
	TotalCount    int              `json:"total_count"`
	Completed     map[int][]string `json:"completed"`
}

func sourceFileModTime(sourcePath string) int64 {
	if strings.TrimSpace(sourcePath) == "" {
		return 0
	}
	if info, err := os.Stat(sourcePath); err == nil {
		return info.ModTime().UnixNano()
	}
	return 0
}

func (t *TranslateSubtitle) checkpointPath() string {
	if t.StateManager == nil || strings.TrimSpace(t.StateManager.CurrentDir) == "" {
		return ""
	}
	return filepath.Join(t.StateManager.CurrentDir, translationCheckpointFile)
}

func (t *TranslateSubtitle) loadTranslationCheckpoint(sourcePath string, sourceModTime int64, groupSize, totalCount int) map[int][]string {
	cpPath := t.checkpointPath()
	if cpPath == "" {
		return map[int][]string{}
	}
	data, err := os.ReadFile(cpPath)
	if err != nil {
		return map[int][]string{}
	}
	var cp translationCheckpoint
	if err := json.Unmarshal(data, &cp); err != nil {
		return map[int][]string{}
	}
	if cp.SourceSRT != sourcePath || cp.SourceModTime != sourceModTime || cp.GroupSize != groupSize || cp.TotalCount != totalCount || len(cp.Completed) == 0 {
		return map[int][]string{}
	}
	return cp.Completed
}

func (t *TranslateSubtitle) saveTranslationCheckpoint(sourcePath string, sourceModTime int64, groupSize, totalCount int, completed map[int][]string) {
	cpPath := t.checkpointPath()
	if cpPath == "" {
		return
	}
	payload, err := json.Marshal(translationCheckpoint{
		SourceSRT:     sourcePath,
		SourceModTime: sourceModTime,
		GroupSize:     groupSize,
		TotalCount:    totalCount,
		Completed:     completed,
	})
	if err != nil {
		return
	}
	tmpPath := cpPath + ".tmp"
	if err := os.WriteFile(tmpPath, payload, 0644); err != nil {
		return
	}
	_ = os.Rename(tmpPath, cpPath)
}

func (t *TranslateSubtitle) removeTranslationCheckpoint() {
	if cpPath := t.checkpointPath(); cpPath != "" {
		_ = os.Remove(cpPath)
	}
}

// translateTextsInGroupsConcurrent 并发分组翻译文本（无检查点入口）
func (t *TranslateSubtitle) translateTextsInGroupsConcurrent(texts []string) ([]string, error) {
	return t.translateTextsInGroupsWithFunc("", texts, t.translateGroupSimple)
}

// translateTextsInGroupsWithCheckpoint 并发分组翻译文本并按组持久化断点
func (t *TranslateSubtitle) translateTextsInGroupsWithCheckpoint(sourcePath string, texts []string) ([]string, error) {
	return t.translateTextsInGroupsWithFunc(sourcePath, texts, t.translateGroupSimple)
}

func (t *TranslateSubtitle) translateTextsInGroupsWithFunc(sourcePath string, texts []string, translateFn func([]string) ([]string, error)) ([]string, error) {
	groupSize := t.GroupSize
	if groupSize <= 0 {
		groupSize = 10
	}
	totalGroups := (len(texts) + groupSize - 1) / groupSize
	results := make([][]string, totalGroups)

	completed := map[int][]string{}
	sourceModTime := sourceFileModTime(sourcePath)
	if sourcePath != "" {
		completed = t.loadTranslationCheckpoint(sourcePath, sourceModTime, groupSize, len(texts))
	}

	type translateTask struct {
		groupIndex int
		texts      []string
	}

	pending := make([]translateTask, 0, totalGroups)
	reusedCount := 0
	for i := 0; i < len(texts); i += groupSize {
		end := i + groupSize
		if end > len(texts) {
			end = len(texts)
		}
		groupIdx := i / groupSize
		expectedLen := end - i
		if cached, ok := completed[groupIdx]; ok && len(cached) == expectedLen {
			results[groupIdx] = cached
			reusedCount++
			continue
		}
		pending = append(pending, translateTask{
			groupIndex: groupIdx,
			texts:      texts[i:end],
		})
	}
	if reusedCount > 0 && t.App != nil && t.App.Logger != nil {
		t.App.Logger.Infof("♻️ 从断点恢复了 %d/%d 组已翻译字幕", reusedCount, totalGroups)
	}
	if len(pending) == 0 {
		var allTranslated []string
		for _, groupResult := range results {
			allTranslated = append(allTranslated, groupResult...)
		}
		return allTranslated, nil
	}

	taskChannel := make(chan translateTask, len(pending))
	resultChannel := make(chan struct {
		groupIndex int
		result     []string
		err        error
	}, len(pending))

	var wg sync.WaitGroup
	workerCount := t.MaxWorkers
	if workerCount <= 0 {
		workerCount = 1
	}
	if workerCount > len(pending) {
		workerCount = len(pending)
	}

	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			if t.App != nil && t.App.Logger != nil {
				t.App.Logger.Debugf("🔧 启动翻译工作者 %d", workerID)
			}

			for task := range taskChannel {
				if t.App != nil && t.App.Logger != nil {
					t.App.Logger.Infof("⏳ 工作者 %d 处理第 %d/%d 组 (%d句)",
						workerID, task.groupIndex+1, totalGroups, len(task.texts))
				}

				translated, err := translateFn(task.texts)

				resultChannel <- struct {
					groupIndex int
					result     []string
					err        error
				}{
					groupIndex: task.groupIndex,
					result:     translated,
					err:        err,
				}
			}
		}(i)
	}

	go func() {
		for _, task := range pending {
			taskChannel <- task
		}
		close(taskChannel)
	}()

	go func() {
		wg.Wait()
		close(resultChannel)
	}()

	var lastErr error
	for result := range resultChannel {
		if result.err != nil {
			if t.App != nil && t.App.Logger != nil {
				t.App.Logger.Errorf("❌ 第 %d 组翻译失败: %v", result.groupIndex+1, result.err)
			}
			lastErr = result.err
			continue
		}
		results[result.groupIndex] = result.result
		if sourcePath != "" {
			completed[result.groupIndex] = result.result
			t.saveTranslationCheckpoint(sourcePath, sourceModTime, groupSize, len(texts), completed)
		}
	}

	if lastErr != nil {
		return nil, lastErr
	}

	var allTranslated []string
	for _, groupResult := range results {
		allTranslated = append(allTranslated, groupResult...)
	}

	return allTranslated, nil
}

// translateGroupSimple 简化的组翻译（按优先级依次回退：DeepLX → OpenAI 兼容 → DeepSeek → 免费服务）
func (t *TranslateSubtitle) translateGroupSimple(texts []string) ([]string, error) {
	if len(texts) == 0 {
		return []string{}, nil
	}

	providers := t.getTranslationProviders()
	var lastErr error
	for i, provider := range providers {
		var (
			translated []string
			err        error
		)
		switch provider {
		case "deeplx":
			translated, err = t.translateGroupWithDeepLX(texts)
		case "free":
			translated, err = t.translateGroupWithFreeProviders(texts)
		default:
			translated, err = t.translateGroupWithLLMProvider(provider, texts)
		}
		if err == nil {
			return translated, nil
		}
		lastErr = err
		if i < len(providers)-1 {
			t.App.Logger.Warnf("⚠️ 翻译提供方 %s 失败: %v，回退到 %s", provider, err, providers[i+1])
		}
	}
	return nil, lastErr
}

func (t *TranslateSubtitle) translateGroupWithLLMProvider(provider string, texts []string) ([]string, error) {
	// 直接组合文本
	combinedText := strings.Join(texts, "\n###SENTENCE_BREAK###\n")

	// 简化的系统提示
	systemPrompt := fmt.Sprintf(`你是一个专业的视频字幕翻译专家。将给出的 %d 句外语字幕翻译成中文。

翻译要求：
1. 自然流畅：使用口语化表达，符合中文字幕习惯
2. 准确传神：忠实原文含义，保持语气和情感
3. 简洁明了：字幕需要快速阅读，避免冗长
4. 数量严格：必须输出 %d 句翻译，不多不少
5. 分隔符：每句翻译用"###SENTENCE_BREAK###"分隔

输入格式：句子用"###SENTENCE_BREAK###"分隔
输出格式：只返回中文翻译，用"###SENTENCE_BREAK###"分隔

注意：只返回翻译的中文文本，不要添加序号、解释或其他内容。`, len(texts), len(texts))

	var (
		translatedText string
		err            error
	)
	switch provider {
	case "openai_compatible":
		translatedText, err = t.callOpenAICompatibleAPI(systemPrompt, combinedText)
	case "deepseek":
		translatedText, err = t.callDeepSeekAPI(systemPrompt, combinedText)
	default:
		return nil, fmt.Errorf("不支持的 LLM 翻译提供方: %s", provider)
	}
	if err != nil {
		return nil, err
	}

	translatedSentences := strings.Split(translatedText, "###SENTENCE_BREAK###")

	// 清理和验证
	for i := range translatedSentences {
		translatedSentences[i] = strings.TrimSpace(translatedSentences[i])
	}

	// 确保数量匹配
	if len(translatedSentences) != len(texts) {
		t.App.Logger.Warnf("⚠️  翻译结果数量不匹配: 期望%d句，实际%d句，正在修正...", len(texts), len(translatedSentences))
		for len(translatedSentences) < len(texts) {
			translatedSentences = append(translatedSentences, "[翻译缺失]")
		}
		if len(translatedSentences) > len(texts) {
			translatedSentences = translatedSentences[:len(texts)]
		}
	}

	return translatedSentences, nil
}

func (t *TranslateSubtitle) translateGroupWithDeepLX(texts []string) ([]string, error) {
	translated := make([]string, 0, len(texts))
	for i, text := range texts {
		result, err := t.callDeepLXAPI(text)
		if err != nil {
			return nil, fmt.Errorf("DeepLX 翻译第 %d 句失败: %w", i+1, err)
		}
		translated = append(translated, result)
	}
	return translated, nil
}

func (t *TranslateSubtitle) callDeepLXAPI(text string) (string, error) {
	cfg := t.App.Config.GetDeepLXConfig()
	if !cfg.Enabled {
		return "", fmt.Errorf("DeepLX 翻译服务未启用")
	}
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return "", fmt.Errorf("DeepLX endpoint 未配置")
	}

	sourceLang := cfg.SourceLang
	if sourceLang == "" {
		sourceLang = "EN"
	}
	targetLang := cfg.TargetLang
	if targetLang == "" {
		targetLang = "ZH"
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 30
	}

	payload := map[string]string{
		"text":        text,
		"source_lang": sourceLang,
		"target_lang": targetLang,
	}
	jsonData, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("序列化 DeepLX 请求失败: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, cfg.Endpoint, bytes.NewBuffer(jsonData))
	if err != nil {
		return "", fmt.Errorf("创建 DeepLX 请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := newProxyAwareHTTPClient(t.App.Config.GetProxyConfig(), cfg.Endpoint, time.Duration(timeout)*time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("发送 DeepLX 请求失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("读取 DeepLX 响应失败: %w", err)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("DeepLX 返回状态码 %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Code    int    `json:"code"`
		Data    string `json:"data"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("解析 DeepLX 响应失败: %w", err)
	}
	if result.Code != 0 && result.Code != http.StatusOK {
		if result.Message != "" {
			return "", fmt.Errorf("DeepLX 返回错误 %d: %s", result.Code, result.Message)
		}
		return "", fmt.Errorf("DeepLX 返回错误码 %d", result.Code)
	}
	if strings.TrimSpace(result.Data) == "" {
		return "", fmt.Errorf("DeepLX 响应缺少 data")
	}

	return strings.TrimSpace(result.Data), nil
}

// translateTextsInGroups 分组翻译文本（带上下文）- 保留原方法作为备用
func (t *TranslateSubtitle) translateTextsInGroups(texts []string) ([]string, error) {
	var translatedTexts []string
	totalGroups := (len(texts) + t.GroupSize - 1) / t.GroupSize

	for i := 0; i < len(texts); i += t.GroupSize {
		groupNum := (i / t.GroupSize) + 1
		end := i + t.GroupSize
		if end > len(texts) {
			end = len(texts)
		}

		currentGroup := texts[i:end]

		// 准备上下文窗口
		var prevContext, nextContext []string
		contextSize := 2 // 前后各取2句作为上下文

		// 获取前置上下文
		if i > 0 {
			prevStart := i - contextSize
			if prevStart < 0 {
				prevStart = 0
			}
			prevContext = texts[prevStart:i]
		}

		// 获取后置上下文
		if end < len(texts) {
			nextEnd := end + contextSize
			if nextEnd > len(texts) {
				nextEnd = len(texts)
			}
			nextContext = texts[end:nextEnd]
		}

		t.App.Logger.Infof("⏳ 翻译第 %d/%d 组 (上下文: 前%d句, 当前%d句, 后%d句)",
			groupNum, totalGroups, len(prevContext), len(currentGroup), len(nextContext))

		// 带上下文翻译
		groupTranslated, err := t.translateGroupWithContext(currentGroup, prevContext, nextContext)
		if err != nil {
			return nil, fmt.Errorf("翻译第 %d 组失败: %v", groupNum, err)
		}

		translatedTexts = append(translatedTexts, groupTranslated...)

		// 移除组间延迟，改为根据需要动态调整
		// 如果遇到API限制，可以在错误处理中添加重试和延迟
	}

	return translatedTexts, nil
}

// translateGroupWithContext 带上下文翻译一组文本
func (t *TranslateSubtitle) translateGroupWithContext(texts []string, prevContext []string, nextContext []string) ([]string, error) {
	// 构建包含上下文的完整文本
	var fullTexts []string
	targetStartIndex := 0

	// 添加前置上下文
	if len(prevContext) > 0 {
		fullTexts = append(fullTexts, prevContext...)
		targetStartIndex = len(fullTexts)
	}

	// 添加目标翻译文本
	fullTexts = append(fullTexts, texts...)
	targetEndIndex := len(fullTexts)

	// 添加后置上下文
	if len(nextContext) > 0 {
		fullTexts = append(fullTexts, nextContext...)
	}

	combinedText := strings.Join(fullTexts, "\n###SENTENCE_BREAK###\n")

	// 构建系统提示
	contextInfo := ""
	if len(prevContext) > 0 || len(nextContext) > 0 {
		contextInfo = fmt.Sprintf(`

上下文信息：
- 前置上下文：%d 句（仅供参考，不需要翻译）
- 目标翻译：%d 句（位于第 %d-%d 句，需要全部翻译）
- 后置上下文：%d 句（仅供参考，不需要翻译）

请只翻译目标部分（第 %d-%d 句），但要充分考虑前后文的连贯性。`,
			len(prevContext), len(texts), targetStartIndex+1, targetEndIndex,
			len(nextContext), targetStartIndex+1, targetEndIndex)
	}

	systemPrompt := fmt.Sprintf(`你是一个专业的视频字幕翻译专家。我将给你一段连续的英文字幕，其中包含 %d 句需要翻译的内容。%s

翻译要求：
1. 自然流畅：使用口语化表达，符合中文字幕习惯
2. 上下文连贯：理解整体语境，确保翻译前后呼应
3. 准确传神：忠实原文含义，保持语气和情感
4. 简洁明了：字幕需要快速阅读，避免冗长
5. 数量严格：必须输出 %d 句翻译，不多不少
6. 分隔符：每句翻译用"###SENTENCE_BREAK###"分隔

输入格式：句子用"###SENTENCE_BREAK###"分隔
输出格式：只返回目标部分的中文翻译，用"###SENTENCE_BREAK###"分隔

注意：只返回翻译的中文文本，不要添加序号、解释或其他内容。`, len(texts), contextInfo, len(texts))

	translatedText, err := t.callConfiguredLLMAPI(systemPrompt, combinedText)
	if err != nil {
		return nil, err
	}

	translatedSentences := strings.Split(translatedText, "###SENTENCE_BREAK###")

	// 清理和验证
	for i := range translatedSentences {
		translatedSentences[i] = strings.TrimSpace(translatedSentences[i])
	}

	// 确保数量匹配
	if len(translatedSentences) != len(texts) {
		t.App.Logger.Warnf("⚠️  翻译结果数量不匹配: 期望%d句，实际%d句，正在修正...", len(texts), len(translatedSentences))
		for len(translatedSentences) < len(texts) {
			translatedSentences = append(translatedSentences, "[翻译缺失]")
		}
		if len(translatedSentences) > len(texts) {
			translatedSentences = translatedSentences[:len(texts)]
		}
	}

	return translatedSentences, nil
}

func (t *TranslateSubtitle) callConfiguredLLMAPI(systemPrompt, userPrompt string) (string, error) {
	provider := t.getTranslationProvider()

	switch provider {
	case "openai_compatible":
		return t.callOpenAICompatibleAPI(systemPrompt, userPrompt)
	case "deepseek":
		return t.callDeepSeekAPI(systemPrompt, userPrompt)
	default:
		return "", fmt.Errorf("不支持的 LLM 翻译提供方: %s", provider)
	}
}

func (t *TranslateSubtitle) callOpenAICompatibleAPI(systemPrompt, userPrompt string) (string, error) {
	cfg := t.App.Config.GetOpenAICompatibleConfig()
	if !cfg.Enabled {
		return "", fmt.Errorf("OpenAI 兼容翻译 API 未启用")
	}

	temp := cfg.Temperature
	client := NewOpenAICompatibleClient(&OpenAIClientConfig{
		APIKey:         cfg.APIKey,
		BaseURL:        cfg.BaseURL,
		Model:          cfg.Model,
		Timeout:        cfg.Timeout,
		MaxTokens:      cfg.MaxTokens,
		Temperature:    temp,
		TemperaturePtr: &temp,
		ProxyConfig:    t.App.Config.GetProxyConfig(),
	})
	response, err := client.ChatCompletion(systemPrompt, userPrompt)
	if err != nil {
		return "", fmt.Errorf("调用 OpenAI 兼容翻译 API 失败: %v", err)
	}

	return response, nil
}

// callDeepSeekAPI 调用DeepSeek API（实时获取最新的DeepSeek配置快照）
func (t *TranslateSubtitle) callDeepSeekAPI(systemPrompt, userPrompt string) (string, error) {
	cfg := t.App.Config.GetDeepSeekConfig()
	if !cfg.Enabled {
		return "", fmt.Errorf("DeepSeek 翻译服务未启用")
	}
	if strings.TrimSpace(cfg.ApiKey) == "" {
		return "", fmt.Errorf("DeepSeek API Key 未配置")
	}

	// 添加调试日志，显示当前使用的API Key（用于验证热更新是否生效）
	t.App.Logger.Debugf("🔑 当前使用API Key: %s", maskAPIKey(cfg.ApiKey))

	client := NewDeepSeekClientWithConfigAndProxy(cfg, t.App.Config.GetProxyConfig())
	response, err := client.ChatCompletion(systemPrompt, userPrompt)
	if err != nil {
		return "", fmt.Errorf("调用DeepSeek API失败: %v", err)
	}

	return response, nil
}

// getTranslationError 将翻译错误转换为用户友好的错误信息
func (t *TranslateSubtitle) getTranslationError(err error) string {
	if freeErr, ok := isFreeProvidersError(err); ok {
		return fmt.Sprintf("默认免费翻译源暂时不可用（%s），请稍后重试，或在「系统设置 → 翻译与 AI」配置 DeepLX / OpenAI 兼容 / DeepSeek", strings.Join(freeErr.Details, "; "))
	}

	errorStr := err.Error()

	if strings.Contains(errorStr, "DeepSeek API Key 未配置") {
		return "外部翻译 API 未自行配置，已保留免费字幕流程"
	}

	if strings.Contains(errorStr, "401") || strings.Contains(errorStr, "unauthorized") {
		return "外部云翻译不可用，已保留免费字幕流程"
	}

	if strings.Contains(errorStr, "429") || strings.Contains(errorStr, "rate limit") {
		return "翻译失败：自配翻译 API 调用频率过快（429），请稍后重试"
	}

	if strings.Contains(errorStr, "insufficient_quota") || strings.Contains(errorStr, "quota") {
		return "翻译失败：云翻译服务当前不可用，已保留免费字幕流程"
	}

	if strings.Contains(errorStr, "timeout") || strings.Contains(errorStr, "deadline exceeded") {
		return "翻译失败：网络超时，请检查网络连接后重试"
	}

	if strings.Contains(errorStr, "connection") {
		return "翻译失败：网络连接异常，请检查网络状态"
	}

	if strings.Contains(errorStr, "max_tokens") {
		return "翻译失败：字幕内容过长，请尝试分段处理"
	}

	if strings.Contains(errorStr, "context_length_exceeded") {
		return "翻译失败：单次翻译内容过多，系统将自动分批重试"
	}

	if strings.Contains(errorStr, "API Key") {
		return "外部翻译 API 配置不可用，已保留免费字幕流程"
	}

	// 通用翻译错误
	return "翻译失败：AI翻译服务暂时不可用，请稍后重试"
}

// maskAPIKey 隐藏API Key的敏感信息用于日志显示
func isPredominantlyChinese(texts []string) bool {
	var hanCount, kanaCount, hangulCount, latinCount int
	for _, text := range texts {
		for _, r := range text {
			switch {
			case unicode.Is(unicode.Han, r):
				hanCount++
			case unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
				kanaCount++
			case unicode.Is(unicode.Hangul, r):
				hangulCount++
			case unicode.Is(unicode.Latin, r):
				latinCount++
			}
		}
	}
	total := hanCount + kanaCount + hangulCount + latinCount
	if total < 6 || kanaCount > 0 || hangulCount > 0 {
		return false
	}
	return float64(hanCount)/float64(total) >= 0.6
}

func maskAPIKey(apiKey string) string {
	if apiKey == "" {
		return ""
	}
	if len(apiKey) > 10 {
		return apiKey[:6] + "..." + apiKey[len(apiKey)-4:]
	}
	return "***"
}

// validateAndOptimizeSubtitles 校验和优化字幕质量
func (t *TranslateSubtitle) validateAndOptimizeSubtitles(originalPath, translatedPath string) (string, *utils.ValidationResult, error) {
	// 获取当前API Key用于修复
	apiKey, err := t.getCurrentAPIKey()
	if err != nil {
		return "", nil, fmt.Errorf("无法获取API Key进行校验: %v", err)
	}

	dsCfg := t.App.Config.GetDeepSeekConfig()
	proxyCfg := t.App.Config.GetProxyConfig()
	proxyURL := ""
	if proxyCfg.UseProxy {
		proxyURL = strings.TrimSpace(proxyCfg.ProxyHost)
	}

	// 创建校验器
	validator := utils.NewSubtitleValidatorWithConfig(t.App.Logger, utils.SubtitleValidatorConfig{
		APIKey:    apiKey,
		Endpoint:  dsCfg.Endpoint,
		Model:     dsCfg.Model,
		Timeout:   dsCfg.Timeout,
		MaxTokens: dsCfg.MaxTokens,
		ProxyURL:  proxyURL,
	})

	// 生成优化后的文件路径
	optimizedPath := filepath.Join(t.StateManager.CurrentDir, "zh_optimized.srt")

	// 执行校验和修复
	result, err := validator.ValidateAndFixSubtitles(originalPath, translatedPath, optimizedPath)
	if err != nil {
		return "", nil, err
	}

	// 如果有修复，返回优化文件路径
	if len(result.FixedEntries) > 0 {
		return optimizedPath, result, nil
	}

	// 没有问题或无法修复，返回空路径
	return "", result, nil
}
