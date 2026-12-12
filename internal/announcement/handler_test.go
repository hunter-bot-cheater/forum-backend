package announcement

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	os.Exit(m.Run())
}

// envelope 是所有接口共用的外壳。
type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// newTestRouter 按生产路径注册三条入口。
// 身份用中间件直接塞进 context，与 resource 的 handler 测试同一套做法：
// 这里验的是「参数 → service → 状态码」，JWT 解析由 router 的装配测试覆盖。
func newTestRouter(t *testing.T, svc *Service) *gin.Engine {
	t.Helper()

	h := NewHandler(svc)
	r := gin.New()
	r.GET("/api/announcement", h.Current)

	auth := r.Group("/api", func(c *gin.Context) {
		c.Set("userID", uint(7))
		c.Next()
	})
	// 真实路由上这两条在 RequireAdmin 组里，这里只验 handler 本身。
	admin := auth.Group("/admin")
	admin.GET("/announcement", h.Draft)
	admin.PUT("/announcement", h.Save)
	return r
}

func do(t *testing.T, r *gin.Engine, req *http.Request) (int, envelope) {
	t.Helper()

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	var env envelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("%s %s 返回的不是 JSON: %v, body=%q", req.Method, req.URL.Path, err, w.Body.String())
	}
	return w.Code, env
}

// TestCurrentEndpointReturnsNullWhenEmpty 没发布过时 data 必须是 null。
// 返回 {} 会让前端以为「有一份空公告」，弹出一个空框。
func TestCurrentEndpointReturnsNullWhenEmpty(t *testing.T) {
	svc, _ := newService(t)
	r := newTestRouter(t, svc)

	code, env := do(t, r, httptest.NewRequest(http.MethodGet, "/api/announcement", nil))
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if string(env.Data) != "null" {
		t.Errorf("data = %s, want null", env.Data)
	}
}

func TestAdminSaveThenPublicRead(t *testing.T) {
	svc, _ := newService(t)
	r := newTestRouter(t, svc)

	body := `{"title":"使用须知","content":"1. 先看版规\n2. 有问题发邮件","published":true}`
	code, env := do(t, r, httptest.NewRequest(http.MethodPut, "/api/admin/announcement", bytes.NewBufferString(body)))
	if code != http.StatusOK {
		t.Fatalf("保存 status = %d, body=%s", code, env.Message)
	}
	var saved View
	if err := json.Unmarshal(env.Data, &saved); err != nil {
		t.Fatalf("解析返回失败: %v", err)
	}
	if !saved.Published || saved.Title != "使用须知" || saved.Version == 0 {
		t.Fatalf("保存返回 %+v", saved)
	}

	// 公开读拿到同一份，换行原样保留（前端 pre-wrap 依赖它）。
	code, env = do(t, r, httptest.NewRequest(http.MethodGet, "/api/announcement", nil))
	if code != http.StatusOK {
		t.Fatalf("读公告 status = %d", code)
	}
	var got View
	if err := json.Unmarshal(env.Data, &got); err != nil {
		t.Fatalf("解析公告失败: %v", err)
	}
	if got.Content != "1. 先看版规\n2. 有问题发邮件" {
		t.Errorf("content = %q，换行应当保留", got.Content)
	}

	// 管理端读到的是同一份（此时已发布）。
	code, env = do(t, r, httptest.NewRequest(http.MethodGet, "/api/admin/announcement", nil))
	if code != http.StatusOK || string(env.Data) == "null" {
		t.Fatalf("管理端读草稿 status=%d data=%s", code, env.Data)
	}
}

func TestAdminSaveValidationAndUnauthorized(t *testing.T) {
	svc, _ := newService(t)
	h := NewHandler(svc)

	// 没有登录态：handler 自己会拒，不会走到 service。
	r := gin.New()
	r.PUT("/api/admin/announcement", h.Save)
	code, _ := do(t, r, httptest.NewRequest(http.MethodPut, "/api/admin/announcement",
		bytes.NewBufferString(`{"title":"标题","content":"正文","published":true}`)))
	if code != http.StatusUnauthorized {
		t.Errorf("未登录 status = %d, want 401", code)
	}

	r = newTestRouter(t, svc)
	for _, tc := range []struct{ name, body string }{
		{"标题为空", `{"title":"","content":"正文","published":true}`},
		{"正文为空", `{"title":"标题","content":"","published":true}`},
		{"标题超长", `{"title":"` + strings.Repeat("题", 61) + `","content":"正文","published":true}`},
		{"请求体不是 JSON", `not json`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, _ := do(t, r, httptest.NewRequest(http.MethodPut, "/api/admin/announcement", bytes.NewBufferString(tc.body)))
			if code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", code)
			}
		})
	}
}
