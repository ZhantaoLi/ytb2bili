package handler

import (
	"encoding/json"
	"fmt"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/storage"
	"github.com/ZhantaoLi/ytb2bili/pkg/cos"
	bilibili2 "github.com/difyz9/bilibili-go-sdk/bilibili"
	"github.com/google/uuid"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

type UploadHandler struct {
	BaseHandler
}

func NewUploadHandler(app *core.AppServer) *UploadHandler {
	return &UploadHandler{
		BaseHandler: BaseHandler{App: app},
	}
}

// RegisterRoutes 注册上传相关路由
func (h *UploadHandler) RegisterRoutes(server *core.AppServer) {
	api := server.Engine.Group("/api/v1")

	upload := api.Group("/upload")
	{
		upload.POST("/video", h.uploadVideo)
		upload.POST("/cover", h.uploadCover)
		upload.POST("/submit", h.submitVideo)
	}
}

// UploadVideoRequest 上传视频请求
type UploadVideoRequest struct {
	LoginInfo *bilibili2.LoginInfo `json:"login_info" binding:"required"`
	VideoPath string               `json:"video_path" binding:"required"`
}

// UploadVideoResponse 上传视频响应
type UploadVideoResponse struct {
	Code    int              `json:"code"`
	Message string           `json:"message"`
	Video   *bilibili2.Video `json:"video,omitempty"`
}

// uploadVideo 上传视频文件（使用 COS 优化，不使用临时文件）
func (h *UploadHandler) uploadVideo(c *gin.Context) {
	// 处理文件上传（兼容前端 file 与 video 两种表单字段名）
	file, err := c.FormFile("video")
	if err != nil {
		file, err = c.FormFile("file")
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "No video file uploaded: " + err.Error(),
		})
		return
	}

	// 获取登录信息（未传 login_info 时回退读取服务端已绑定的 B 站登录信息）
	var loginInfo bilibili2.LoginInfo
	loginInfoStr := strings.TrimSpace(c.PostForm("login_info"))
	if loginInfoStr != "" {
		if err := json.Unmarshal([]byte(loginInfoStr), &loginInfo); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"code":    400,
				"message": "Invalid login info: " + err.Error(),
			})
			return
		}
	} else {
		stored, loadErr := storage.GetDefaultStore().Load()
		if loadErr != nil || stored == nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"code":    400,
				"message": "Login info is required (please bind a Bilibili account first)",
			})
			return
		}
		loginInfo = *stored
	}

	log.Printf("🚀 Starting COS-optimized video upload: filename=%s, size=%d", file.Filename, file.Size)

	if h.App.Config == nil || h.App.Config.TenCosConfig == nil || !h.App.Config.TenCosConfig.Enabled {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "COS storage is not enabled; please configure TenCosConfig or use local upload",
		})
		return
	}

	// 1. 先上传到腾讯云 COS
	cosClient, err := cos.NewCosClient(h.App.Config)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "Failed to initialize COS client: " + err.Error(),
		})
		return
	}

	// 打开上传的文件
	src, err := file.Open()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "Failed to open uploaded file: " + err.Error(),
		})
		return
	}
	defer src.Close()

	// 上传到 COS
	log.Printf("📤 Uploading to COS: %s", file.Filename)
	cosKey, cosURL, err := cosClient.UploadVideoFromReader(src, file.Filename)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "Failed to upload to COS: " + err.Error(),
		})
		return
	}

	log.Printf("✅ COS upload successful: key=%s, url=%s", cosKey, cosURL)

	// 2. 从 COS URL 直接上传到 Bilibili（不使用临时文件）
	uploadClient := bilibili2.NewUploadClient(&loginInfo)

	log.Printf("🎯 Uploading to Bilibili from COS URL: %s", cosURL)
	video, err := uploadClient.UploadVideoFromURL(cosURL, file.Filename, file.Size)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "Upload to Bilibili failed: " + err.Error(),
		})
		return
	}

	log.Printf("🎉 Upload completed successfully: filename=%s, title=%s", video.Filename, video.Title)

	c.JSON(http.StatusOK, APIResponse{
		Code:    200,
		Message: "Upload successful (via COS optimization)",
		Data:    video,
	})
}

// UploadCoverRequest 上传封面请求
type UploadCoverRequest struct {
	LoginInfo *bilibili2.LoginInfo `json:"login_info" binding:"required"`
	ImagePath string               `json:"image_path" binding:"required"`
}

// UploadCoverResponse 上传封面响应
type UploadCoverResponse struct {
	Code     int    `json:"code"`
	Message  string `json:"message"`
	CoverURL string `json:"cover_url,omitempty"`
}

// uploadCover 上传封面
func (h *UploadHandler) uploadCover(c *gin.Context) {
	// 处理文件上传
	file, err := c.FormFile("cover")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "No cover file uploaded: " + err.Error(),
		})
		return
	}

	// 获取登录信息
	loginInfoStr := c.PostForm("login_info")
	if loginInfoStr == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "Login info is required",
		})
		return
	}

	var loginInfo bilibili2.LoginInfo
	if err := json.Unmarshal([]byte(loginInfoStr), &loginInfo); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "Invalid login info: " + err.Error(),
		})
		return
	}

	// 创建临时目录
	tempDir := "./temp"
	if err := os.MkdirAll(tempDir, 0755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "Failed to create temp directory: " + err.Error(),
		})
		return
	}

	// 保存上传的文件
	tempPath, err := safeUploadTempPath(tempDir, file.Filename)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "Invalid cover filename: " + err.Error(),
		})
		return
	}
	if err := c.SaveUploadedFile(file, tempPath); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "Failed to save uploaded file: " + err.Error(),
		})
		return
	}

	// 确保在函数结束时删除临时文件
	defer os.Remove(tempPath)

	uploadClient := bilibili2.NewUploadClient(&loginInfo)

	coverURL, err := uploadClient.UploadCover(tempPath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "Cover upload failed: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, APIResponse{
		Code:    200,
		Message: "Cover upload successful",
		Data: gin.H{
			"cover_url": coverURL,
		},
	})
}

func safeUploadTempPath(tempDir, filename string) (string, error) {
	filename = strings.TrimSpace(filename)
	if filename == "" || filename == "." || filename == ".." {
		return "", fmt.Errorf("empty filename")
	}
	if filepath.IsAbs(filename) || strings.ContainsAny(filename, `/\:`) || hasControlRune(filename) {
		return "", fmt.Errorf("path separators or invalid characters are not allowed")
	}

	return filepath.Join(tempDir, fmt.Sprintf("%s_%s", uuid.NewString(), filename)), nil
}

// SubmitVideoRequest 提交视频请求
type SubmitVideoRequest struct {
	LoginInfo *bilibili2.LoginInfo `json:"login_info" binding:"required"`
	Studio    *bilibili2.Studio    `json:"studio" binding:"required"`
}

// SubmitVideoResponse 提交视频响应
type SubmitVideoResponse struct {
	Code    int                     `json:"code"`
	Message string                  `json:"message"`
	Result  *bilibili2.ResponseData `json:"result,omitempty"`
}

// submitVideo 提交视频到B站
func (h *UploadHandler) submitVideo(c *gin.Context) {
	var req SubmitVideoRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		log.Printf("Request binding error: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "Invalid request parameters: " + err.Error(),
		})
		return
	}

	log.Printf("Submit video request: Studio=%+v", req.Studio)

	uploadClient := bilibili2.NewUploadClient(req.LoginInfo)

	result, err := uploadClient.SubmitVideo(req.Studio)
	if err != nil {
		log.Printf("Submit video error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "Submit failed: " + err.Error(),
		})
		return
	}

	log.Printf("Submit video result: Code=%d, Message=%s, Data=%+v", result.Code, result.Message, result.Data)

	if result.Code != 0 {
		log.Printf("Submit failed with code %d: %s", result.Code, result.Message)
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    result.Code,
			"message": "Submit failed: " + result.Message,
		})
		return
	}

	c.JSON(http.StatusOK, APIResponse{
		Code:    200,
		Message: "Submit successful",
		Data:    result,
	})
}
