package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"github.com/ZhantaoLi/ytb2bili/internal/storage"
	pkgservices "github.com/ZhantaoLi/ytb2bili/pkg/services"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
	"github.com/difyz9/bilibili-go-sdk/bilibili"
	"github.com/glebarez/sqlite"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func TestCategoryListFallsBackToBuiltinWithoutCookies(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	app := core.NewServer(types.NewDefaultConfig(), zap.NewNop().Sugar())
	app.Init(nil)

	h := NewCategoryHandler(app, nil)
	h.loginStore = storage.NewLoginStore(filepath.Join(home, "login.json"))
	h.RegisterRoutes(app)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/category/list", nil)
	rec := httptest.NewRecorder()
	app.Engine.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	var resp struct {
		Code int `json:"code"`
		Data struct {
			Source   string                   `json:"source"`
			TypeList []bilibili.PartitionType `json:"typelist"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.Data.Source != "builtin_fallback" {
		t.Fatalf("source = %q, want builtin_fallback", resp.Data.Source)
	}
	found122, found21 := false, false
	for _, parent := range resp.Data.TypeList {
		for _, child := range parent.Children {
			if child.ID == 122 && child.Name == "野生技能协会" {
				found122 = true
			}
			if child.ID == 21 && child.Name == "日常" {
				found21 = true
			}
		}
	}
	if !found122 || !found21 {
		t.Fatalf("expected builtin fallback to contain 122=野生技能协会 and 21=日常 (found122=%v found21=%v)", found122, found21)
	}
}

func TestCategoryListUsesBoundAccountCookiesWithCacheAndRefresh(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("YTB2BILI_ACCOUNT_ENCRYPTION_KEY", "1234567890123456")

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.AccountBinding{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	acctSvc := pkgservices.NewBilibiliAccountService(db, zap.NewNop().Sugar())
	if err := acctSvc.SaveBinding(&model.AccountBinding{
		UserID:      "admin-1",
		Platform:    model.PlatformBilibili,
		PlatformUID: "10001",
		Username:    "test-up",
		Cookies:     "SESSDATA=secret_sess; bili_jct=csrf",
		Status:      model.BindingStatusBound,
		IsPrimary:   true,
	}); err != nil {
		t.Fatalf("save binding: %v", err)
	}

	app := core.NewServer(types.NewDefaultConfig(), zap.NewNop().Sugar())
	app.Init(db)

	fetchCalls := 0
	h := NewCategoryHandler(app, acctSvc)
	h.loginStore = storage.NewLoginStore(filepath.Join(home, "login.json"))
	h.fetchCategories = func(cookies string) ([]bilibili.PartitionType, error) {
		fetchCalls++
		if cookies != "SESSDATA=secret_sess; bili_jct=csrf" {
			t.Fatalf("unexpected cookies passed to fetch: %q", cookies)
		}
		return []bilibili.PartitionType{
			{ID: 36, Name: "知识", Children: []bilibili.PartitionType{{ID: 122, Name: "野生技能协会"}}},
		}, nil
	}
	h.RegisterRoutes(app)

	// First request hits live API
	rec1 := httptest.NewRecorder()
	app.Engine.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/api/v1/category/list", nil))
	if rec1.Code != http.StatusOK || fetchCalls != 1 {
		t.Fatalf("first call status=%d fetchCalls=%d", rec1.Code, fetchCalls)
	}

	// Second request hits memory cache
	rec2 := httptest.NewRecorder()
	app.Engine.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/v1/category/list", nil))
	if rec2.Code != http.StatusOK || fetchCalls != 1 {
		t.Fatalf("second call should hit cache: status=%d fetchCalls=%d", rec2.Code, fetchCalls)
	}

	// Refresh query bypasses cache
	rec3 := httptest.NewRecorder()
	app.Engine.ServeHTTP(rec3, httptest.NewRequest(http.MethodGet, "/api/v1/category/list?refresh=1", nil))
	if rec3.Code != http.StatusOK || fetchCalls != 2 {
		t.Fatalf("refresh call should bypass cache: status=%d fetchCalls=%d", rec3.Code, fetchCalls)
	}

	// Live fetch error gracefully falls back
	h.fetchCategories = func(string) ([]bilibili.PartitionType, error) {
		return nil, errors.New("upstream 503")
	}
	rec4 := httptest.NewRecorder()
	app.Engine.ServeHTTP(rec4, httptest.NewRequest(http.MethodGet, "/api/v1/category/list?refresh=1", nil))
	if rec4.Code != http.StatusOK {
		t.Fatalf("fallback on error status=%d, want 200", rec4.Code)
	}
	var errResp struct {
		Data struct {
			Source string `json:"source"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec4.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("unmarshal fallback: %v", err)
	}
	if errResp.Data.Source != "builtin_fallback" {
		t.Fatalf("source = %q, want builtin_fallback", errResp.Data.Source)
	}
}
