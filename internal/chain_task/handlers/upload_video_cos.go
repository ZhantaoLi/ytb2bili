package handlers

import (
	"gorm.io/gorm"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/base"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/models"
	"github.com/ZhantaoLi/ytb2bili/pkg/cos"
	"github.com/ZhantaoLi/ytb2bili/pkg/utils"
)

//从tb_upload表中提取视频转码并上传到腾讯cos

type UploadVideo2CosHandler struct {
	base.BaseTask
	App *core.AppServer
	DB  *gorm.DB
}

func NewUploadVideo2CosHandler(name string, app *core.AppServer, stateManager *manager.StateManager, client *cos.CosClient) *UploadVideo2CosHandler {
	return &UploadVideo2CosHandler{
		BaseTask: base.BaseTask{
			Name:         name,
			StateManager: stateManager,
			Client:       client,
		},
		App: app,
	}
}

func (t *UploadVideo2CosHandler) ProcessThumbnail() {
	err := utils.ExtractThumbnail(t.StateManager.InputVideoPath, t.StateManager.ImageCover)
	if err != nil {
		if t.App != nil && t.App.Logger != nil {
			t.App.Logger.Errorf("提取视频封面失败: %v", err)
		}
		return
	}
	imgKey, err := t.Client.UploadImageToCOS(t.StateManager.ImageCover, "")
	if err != nil {
		if t.App != nil && t.App.Logger != nil {
			t.App.Logger.Errorf("上传图片到cos失败: %v", err)
		}
		return
	}
	tbVideo := &models.TbVideo{
		Id:      t.StateManager.Id,
		VideoId: t.StateManager.VideoID,
		ImgURL:  imgKey,
		Status:  "img",
	}
	if err := t.StateManager.UpdateTBVideo(tbVideo); err != nil && t.App != nil && t.App.Logger != nil {
		t.App.Logger.Errorf("更新视频封面记录失败: %v", err)
	}
}

func (t *UploadVideo2CosHandler) Execute(context map[string]interface{}) bool {
	t.ProcessThumbnail()

	newKeyName, err := t.Client.UploadVideoToCOS(t.StateManager.InputVideoPath, "")
	if err != nil {
		if t.App != nil && t.App.Logger != nil {
			t.App.Logger.Errorf("上传视频到cos失败: %v", err)
		}
		return false
	}

	tbVideo := &models.TbVideo{
		Id:      t.StateManager.Id,
		VcosKey: newKeyName,
		VideoId: t.StateManager.VideoID,
		Status:  "uideo",
	}
	if err := t.StateManager.UpdateTBVideo(tbVideo); err != nil && t.App != nil && t.App.Logger != nil {
		t.App.Logger.Errorf("更新视频 COS 记录失败: %v", err)
	}

	return true
}
