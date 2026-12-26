package services

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
)

// VideoStorageItem 单条视频目录的磁盘占用统计。
type VideoStorageItem struct {
	VideoID       string `json:"video_id"`
	Title         string `json:"title,omitempty"`
	Status        string `json:"status,omitempty"`
	Dir           string `json:"dir"`
	TotalBytes    int64  `json:"total_bytes"`
	VideoBytes    int64  `json:"video_bytes"`
	TempBytes     int64  `json:"temp_bytes"`
	OtherBytes    int64  `json:"other_bytes"`
	CanCleanTemp  bool   `json:"can_clean_temp"`
	CanCleanVideo bool   `json:"can_clean_video"`
}

// StorageUsageReport fileUpDir 整体磁盘占用与可清理空间报告。
type StorageUsageReport struct {
	RootDir          string             `json:"root_dir"`
	TotalBytes       int64              `json:"total_bytes"`
	VideoBytes       int64              `json:"video_bytes"`
	TempBytes        int64              `json:"temp_bytes"`
	OtherBytes       int64              `json:"other_bytes"`
	ReclaimableTemp  int64              `json:"reclaimable_temp_bytes"`
	ReclaimableVideo int64              `json:"reclaimable_video_bytes"`
	VideoCount       int                `json:"video_count"`
	Items            []VideoStorageItem `json:"items"`
}

var cleanupActiveStatuses = map[string]struct{}{
	"001": {},
	"002": {},
	"201": {},
	"301": {},
}

func isActiveCleanupStatus(status string) bool {
	_, ok := cleanupActiveStatuses[status]
	return ok
}

func isTempArtifactFile(name string) bool {
	lower := strings.ToLower(name)
	ext := filepath.Ext(lower)
	switch ext {
	case ".mp3", ".wav", ".part", ".ytdl", ".tmp":
		return true
	}
	if lower == "translate_checkpoint.json" || lower == "zh.translate.checkpoint.json" || lower == "zh_optimized.srt" {
		return true
	}
	if strings.HasPrefix(lower, "youtube_captions") && strings.HasSuffix(lower, ".srt") {
		return true
	}
	return false
}

func isVideoMediaFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".mkv", ".webm", ".flv", ".avi", ".mov":
		return true
	default:
		return false
	}
}

// CleanTempArtifacts 清理单个视频目录中的临时音频、切片目录和中间缓存，保留视频、正式字幕、封面与配置。
func CleanTempArtifacts(videoDir string) (removedFiles int, freedBytes int64, err error) {
	if strings.TrimSpace(videoDir) == "" {
		return 0, 0, nil
	}
	entries, readErr := os.ReadDir(videoDir)
	if readErr != nil {
		if os.IsNotExist(readErr) {
			return 0, 0, nil
		}
		return 0, 0, readErr
	}

	for _, entry := range entries {
		fullPath := filepath.Join(videoDir, entry.Name())
		if entry.IsDir() {
			if entry.Name() == "bcut_segments" || entry.Name() == "asr_segments" {
				dirBytes, dirCount := dirSizeAndCount(fullPath)
				if rmErr := os.RemoveAll(fullPath); rmErr != nil {
					if err == nil {
						err = rmErr
					}
					continue
				}
				freedBytes += dirBytes
				removedFiles += dirCount
				if dirCount == 0 {
					removedFiles++
				}
			}
			continue
		}
		if !isTempArtifactFile(entry.Name()) {
			continue
		}
		info, statErr := entry.Info()
		var sz int64
		if statErr == nil {
			sz = info.Size()
		}
		if rmErr := os.Remove(fullPath); rmErr != nil {
			if err == nil {
				err = rmErr
			}
			continue
		}
		freedBytes += sz
		removedFiles++
	}
	return removedFiles, freedBytes, err
}

// CleanVideoFiles 清理单个视频目录中的大体积视频文件（mp4/mkv/webm 等），保留元数据与字幕记录。
func CleanVideoFiles(videoDir string) (removedFiles int, freedBytes int64, err error) {
	if strings.TrimSpace(videoDir) == "" {
		return 0, 0, nil
	}
	entries, readErr := os.ReadDir(videoDir)
	if readErr != nil {
		if os.IsNotExist(readErr) {
			return 0, 0, nil
		}
		return 0, 0, readErr
	}

	for _, entry := range entries {
		if entry.IsDir() || !isVideoMediaFile(entry.Name()) {
			continue
		}
		fullPath := filepath.Join(videoDir, entry.Name())
		info, statErr := entry.Info()
		var sz int64
		if statErr == nil {
			sz = info.Size()
		}
		if rmErr := os.Remove(fullPath); rmErr != nil {
			if err == nil {
				err = rmErr
			}
			continue
		}
		freedBytes += sz
		removedFiles++
	}
	return removedFiles, freedBytes, err
}

func dirSizeAndCount(dir string) (int64, int) {
	var total int64
	var count int
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, infoErr := d.Info(); infoErr == nil {
			total += info.Size()
		}
		count++
		return nil
	})
	return total, count
}

// ScanStorageUsage 扫描 fileUpDir 下按 <date>/<videoID> 组织的目录占用情况。
func ScanStorageUsage(fileUpDir string, videos []model.SavedVideo) (*StorageUsageReport, error) {
	absRoot := fileUpDir
	if abs, err := filepath.Abs(fileUpDir); err == nil {
		absRoot = abs
	}
	report := &StorageUsageReport{
		RootDir: absRoot,
		Items:   []VideoStorageItem{},
	}

	videoMap := make(map[string]model.SavedVideo, len(videos))
	for _, v := range videos {
		videoMap[v.VideoID] = v
	}

	dateEntries, err := os.ReadDir(absRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return report, nil
		}
		return nil, err
	}

	for _, dateEntry := range dateEntries {
		if !dateEntry.IsDir() {
			continue
		}
		// 跳过非日期内部目录（如 cookies / secrets）
		name := dateEntry.Name()
		if name == "cookies" || name == "secrets" || name == "tools" {
			continue
		}
		datePath := filepath.Join(absRoot, name)
		videoEntries, readErr := os.ReadDir(datePath)
		if readErr != nil {
			continue
		}
		for _, vEntry := range videoEntries {
			if !vEntry.IsDir() {
				continue
			}
			videoID := vEntry.Name()
			vDir := filepath.Join(datePath, videoID)
			item := scanSingleVideoDir(vDir, videoID, videoMap)
			report.Items = append(report.Items, item)
			report.TotalBytes += item.TotalBytes
			report.VideoBytes += item.VideoBytes
			report.TempBytes += item.TempBytes
			report.OtherBytes += item.OtherBytes
			if item.CanCleanTemp {
				report.ReclaimableTemp += item.TempBytes
			}
			if item.CanCleanVideo {
				report.ReclaimableVideo += item.VideoBytes
			}
		}
	}

	sort.Slice(report.Items, func(i, j int) bool {
		return report.Items[i].TotalBytes > report.Items[j].TotalBytes
	})
	report.VideoCount = len(report.Items)
	return report, nil
}

func isUploadedVideoCleanableStatus(status string) bool {
	switch status {
	case "300", "399", "400":
		return true
	default:
		return false
	}
}

func scanSingleVideoDir(videoDir, videoID string, videoMap map[string]model.SavedVideo) VideoStorageItem {
	item := VideoStorageItem{
		VideoID: videoID,
		Dir:     videoDir,
	}
	v, found := videoMap[videoID]
	if found {
		item.Title = v.Title
		item.Status = v.Status
	}

	entries, err := os.ReadDir(videoDir)
	if err != nil {
		return item
	}
	for _, entry := range entries {
		fullPath := filepath.Join(videoDir, entry.Name())
		if entry.IsDir() {
			sz, _ := dirSizeAndCount(fullPath)
			item.TotalBytes += sz
			if entry.Name() == "bcut_segments" || entry.Name() == "asr_segments" {
				item.TempBytes += sz
			} else {
				item.OtherBytes += sz
			}
			continue
		}
		info, statErr := entry.Info()
		if statErr != nil {
			continue
		}
		sz := info.Size()
		item.TotalBytes += sz
		switch {
		case isTempArtifactFile(entry.Name()):
			item.TempBytes += sz
		case isVideoMediaFile(entry.Name()):
			item.VideoBytes += sz
		default:
			item.OtherBytes += sz
		}
	}

	if !found {
		item.CanCleanTemp = false
		item.CanCleanVideo = false
		return item
	}
	active := isActiveCleanupStatus(item.Status)
	item.CanCleanTemp = !active && item.TempBytes > 0
	item.CanCleanVideo = !active && isUploadedVideoCleanableStatus(item.Status) && item.VideoBytes > 0
	return item
}

// CleanupExpiredCompletedVideos 清理已上传(300/399/400)且超过 retentionDays 天的本地视频文件。
func CleanupExpiredCompletedVideos(fileUpDir string, videos []model.SavedVideo, retentionDays int, now time.Time) (removedFiles int, freedBytes int64) {
	if retentionDays <= 0 || strings.TrimSpace(fileUpDir) == "" {
		return 0, 0
	}
	cutoff := now.AddDate(0, 0, -retentionDays)
	for _, v := range videos {
		if (v.Status != "300" && v.Status != "399" && v.Status != "400") || v.UpdatedAt.After(cutoff) {
			continue
		}
		dateStr := v.CreatedAt.Format("2006-01-02")
		vDir := filepath.Join(fileUpDir, dateStr, v.VideoID)
		rm, freed, err := CleanVideoFiles(vDir)
		if err == nil {
			removedFiles += rm
			freedBytes += freed
		}
	}
	return removedFiles, freedBytes
}
