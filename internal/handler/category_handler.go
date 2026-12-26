package handler

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/storage"
	pkgservices "github.com/ZhantaoLi/ytb2bili/pkg/services"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
	"github.com/difyz9/bilibili-go-sdk/bilibili"
	"github.com/gin-gonic/gin"
)

const categoryCacheTTL = 30 * time.Minute

type CategoryHandler struct {
	BaseHandler
	accountService  *pkgservices.BilibiliAccountService
	loginStore      *storage.LoginStore
	fetchCategories func(cookies string) ([]bilibili.PartitionType, error)

	cacheMu     sync.RWMutex
	cachedTypes []bilibili.PartitionType
	cacheExpiry time.Time
}

func NewCategoryHandler(app *core.AppServer, accountService *pkgservices.BilibiliAccountService) *CategoryHandler {
	return &CategoryHandler{
		BaseHandler:    BaseHandler{App: app},
		accountService: accountService,
		fetchCategories: func(cookies string) ([]bilibili.PartitionType, error) {
			client := bilibili.NewClient()
			archiveData, err := client.GetArchivePre(cookies)
			if err != nil {
				return nil, err
			}
			if archiveData == nil {
				return nil, nil
			}
			return archiveData.TypeList, nil
		},
	}
}

// RegisterRoutes 注册分类相关路由
func (h *CategoryHandler) RegisterRoutes(server *core.AppServer) {
	api := server.Engine.Group("/api/v1")

	category := api.Group("/category")
	{
		category.GET("/list", h.getCategoryList)
	}
}

func (h *CategoryHandler) resolveBilibiliCookies(c *gin.Context) (cookies string, fromHeader bool) {
	if headerCookie := strings.TrimSpace(c.GetHeader("Cookie")); headerCookie != "" {
		return headerCookie, true
	}

	if h.accountService != nil {
		var binding *model.AccountBinding
		if uidVal, exists := c.Get("admin_user_id"); exists {
			if uid, ok := uidVal.(string); ok && strings.TrimSpace(uid) != "" {
				if b, err := h.accountService.GetPrimaryBinding(uid, model.PlatformBilibili); err == nil && b != nil {
					binding = b
				}
			}
		}
		if binding == nil {
			if b, err := h.accountService.GetLatestBinding(model.PlatformBilibili); err == nil && b != nil {
				binding = b
			}
		}
		if binding != nil {
			if decrypted, err := h.accountService.GetDecryptedCookies(binding); err == nil && strings.TrimSpace(decrypted) != "" {
				return strings.TrimSpace(decrypted), false
			}
		}
	}

	store := h.loginStore
	if store == nil {
		store = storage.GetDefaultStore()
	}
	if loginInfo, err := store.Load(); err == nil && loginInfo != nil {
		if str := strings.TrimSpace(buildCookieString(loginInfo.CookieInfo)); str != "" {
			return str, false
		}
	}

	return "", false
}

// getCategoryList 获取分区列表（优先复用已绑定 B 站账号 Cookie + 短期内存缓存，失败或未绑定时回退内置常用分区表）
func (h *CategoryHandler) getCategoryList(c *gin.Context) {
	forceRefresh := c.Query("refresh") == "1" || strings.EqualFold(c.Query("refresh"), "true")
	cookies, fromHeader := h.resolveBilibiliCookies(c)

	if !fromHeader && !forceRefresh {
		h.cacheMu.RLock()
		if len(h.cachedTypes) > 0 && time.Now().Before(h.cacheExpiry) {
			cached := h.cachedTypes
			h.cacheMu.RUnlock()
			c.JSON(http.StatusOK, APIResponse{
				Code:    200,
				Message: "success",
				Data: gin.H{
					"typelist": cached,
					"source":   "bilibili_api",
				},
			})
			return
		}
		h.cacheMu.RUnlock()
	}

	if cookies == "" {
		c.JSON(http.StatusOK, APIResponse{
			Code:    200,
			Message: "success",
			Data: gin.H{
				"typelist":        defaultBilibiliCategories(),
				"source":          "builtin_fallback",
				"fallback_reason": "未绑定 B 站账号，使用内置常用分区列表",
			},
		})
		return
	}

	fetch := h.fetchCategories
	if fetch == nil {
		fetch = func(ck string) ([]bilibili.PartitionType, error) {
			archiveData, err := bilibili.NewClient().GetArchivePre(ck)
			if err != nil || archiveData == nil {
				return nil, err
			}
			return archiveData.TypeList, nil
		}
	}

	typeList, err := fetch(cookies)
	if err != nil || len(typeList) == 0 {
		reason := "拉取 B 站分区失败，已回退内置常用分区列表"
		if err != nil {
			reason = "拉取 B 站分区失败（" + err.Error() + "），已回退内置常用分区列表"
		}
		c.JSON(http.StatusOK, APIResponse{
			Code:    200,
			Message: "success",
			Data: gin.H{
				"typelist":        defaultBilibiliCategories(),
				"source":          "builtin_fallback",
				"fallback_reason": reason,
			},
		})
		return
	}

	if !fromHeader {
		h.cacheMu.Lock()
		h.cachedTypes = typeList
		h.cacheExpiry = time.Now().Add(categoryCacheTTL)
		h.cacheMu.Unlock()
	}

	c.JSON(http.StatusOK, APIResponse{
		Code:    200,
		Message: "success",
		Data: gin.H{
			"typelist": typeList,
			"source":   "bilibili_api",
		},
	})
}

// defaultBilibiliCategories 提供未绑定 B 站账号或接口异常时的常用中文分区映射表。
func defaultBilibiliCategories() []bilibili.PartitionType {
	return []bilibili.PartitionType{
		{
			ID: 36, Name: "知识",
			Children: []bilibili.PartitionType{
				{ID: 122, Name: "野生技能协会", Desc: "实用技巧、经验分享、DIY 等"},
				{ID: 201, Name: "科学科普", Desc: "自然科学、工程科普"},
				{ID: 124, Name: "社科·法律·心理", Desc: "社会科学、法律与心理学"},
				{ID: 228, Name: "人文历史", Desc: "历史、文化、艺术"},
				{ID: 207, Name: "财经商业", Desc: "金融、经济、商业分析"},
				{ID: 208, Name: "校园学习", Desc: "课程学习、考试经验"},
				{ID: 209, Name: "职业职场", Desc: "求职、职场技能"},
			},
		},
		{
			ID: 188, Name: "科技",
			Children: []bilibili.PartitionType{
				{ID: 95, Name: "数码", Desc: "手机、电脑、摄影器材与评测"},
				{ID: 230, Name: "软件应用", Desc: "效率工具、软件教程"},
				{ID: 231, Name: "计算机技术", Desc: "编程、AI、开发与架构"},
				{ID: 232, Name: "科工机械", Desc: "硬件、机器人、工程制造"},
				{ID: 233, Name: "极客DIY", Desc: "极客改造、电子制作"},
			},
		},
		{
			ID: 160, Name: "生活",
			Children: []bilibili.PartitionType{
				{ID: 21, Name: "日常", Desc: "Vlog、生活记录"},
				{ID: 138, Name: "搞笑", Desc: "搞笑段子、趣味日常"},
				{ID: 250, Name: "出行", Desc: "旅行、户外、露营"},
				{ID: 239, Name: "家居房产", Desc: "装修、家居、收纳"},
				{ID: 161, Name: "手工", Desc: "手工艺、模型制作"},
				{ID: 162, Name: "绘画", Desc: "插画、板绘、手绘"},
			},
		},
		{
			ID: 4, Name: "游戏",
			Children: []bilibili.PartitionType{
				{ID: 17, Name: "单机游戏", Desc: "主机与 PC 单机游戏"},
				{ID: 171, Name: "电子竞技", Desc: "电竞赛事与攻略"},
				{ID: 172, Name: "手机游戏", Desc: "手游实况与评测"},
				{ID: 65, Name: "网络游戏", Desc: "端游、MMO 与多人联机"},
			},
		},
		{
			ID: 3, Name: "音乐",
			Children: []bilibili.PartitionType{
				{ID: 28, Name: "原创音乐", Desc: "原创词曲与制作"},
				{ID: 31, Name: "翻唱", Desc: "歌曲翻唱"},
				{ID: 59, Name: "演奏", Desc: "乐器演奏"},
				{ID: 130, Name: "音乐综合", Desc: "乐评、音乐现场与综合"},
			},
		},
		{
			ID: 211, Name: "美食",
			Children: []bilibili.PartitionType{
				{ID: 76, Name: "美食制作", Desc: "料理教程与食谱"},
				{ID: 212, Name: "美食侦探", Desc: "探店与街头美食"},
				{ID: 213, Name: "美食测评", Desc: "零食与食材测评"},
			},
		},
		{
			ID: 181, Name: "影视",
			Children: []bilibili.PartitionType{
				{ID: 182, Name: "影视杂谈", Desc: "影评与深度解析"},
				{ID: 183, Name: "影视剪辑", Desc: "混剪与二次创作"},
				{ID: 184, Name: "预告·资讯", Desc: "影视预告与资讯"},
			},
		},
		{
			ID: 234, Name: "运动",
			Children: []bilibili.PartitionType{
				{ID: 164, Name: "健身", Desc: "力量训练与减脂"},
				{ID: 235, Name: "篮球", Desc: "篮球教学与赛事"},
				{ID: 249, Name: "足球", Desc: "足球赛事与集锦"},
				{ID: 238, Name: "运动综合", Desc: "跑步、骑行、综合运动"},
			},
		},
		{
			ID: 217, Name: "动物圈",
			Children: []bilibili.PartitionType{
				{ID: 218, Name: "喵星人", Desc: "猫咪日常"},
				{ID: 219, Name: "汪星人", Desc: "狗狗日常"},
				{ID: 75, Name: "动物综合", Desc: "野生动物与萌宠综合"},
			},
		},
		{
			ID: 1, Name: "动画",
			Children: []bilibili.PartitionType{
				{ID: 24, Name: "MAD·AMV", Desc: "动画剪辑"},
				{ID: 25, Name: "MMD·3D", Desc: "3D 动画与模型"},
				{ID: 27, Name: "综合", Desc: "动漫杂谈与综合"},
			},
		},
		{
			ID: 5, Name: "娱乐",
			Children: []bilibili.PartitionType{
				{ID: 71, Name: "综艺", Desc: "综艺节目与片段"},
				{ID: 241, Name: "娱乐杂谈", Desc: "娱乐盘点与评论"},
			},
		},
		{
			ID: 223, Name: "汽车",
			Children: []bilibili.PartitionType{
				{ID: 176, Name: "汽车生活", Desc: "试驾、评测与用车"},
				{ID: 227, Name: "购车攻略", Desc: "车型对比与选购"},
			},
		},
		{
			ID: 155, Name: "时尚",
			Children: []bilibili.PartitionType{
				{ID: 157, Name: "美妆护肤", Desc: "美妆教程与护肤"},
				{ID: 158, Name: "仿妆cos", Desc: "仿妆与 Cosplay"},
				{ID: 159, Name: "穿搭", Desc: "服装搭配"},
			},
		},
		{
			ID: 202, Name: "资讯",
			Children: []bilibili.PartitionType{
				{ID: 203, Name: "热点", Desc: "热点事件"},
				{ID: 204, Name: "环球", Desc: "国际资讯"},
				{ID: 205, Name: "社会", Desc: "社会民生"},
				{ID: 206, Name: "综合", Desc: "综合资讯"},
			},
		},
	}
}
