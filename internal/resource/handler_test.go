package resource

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"forum-backend/internal/testutil"
	"forum-backend/internal/user"
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	os.Exit(m.Run())
}

// asUser 模拟 JWTAuth 解析成功后的产物：把用户 id 写进 gin.Context。
// 与 article 的 handler 测试同一套做法，不引入真实的 token 签名流程。
func asUser(id uint) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set("userID", id)
		c.Next()
	}
}

// newTestRouter 按生产路径注册本模块的全部入口。
//
// 中间件只挂 asUser（或干脆不挂）来区分登录与游客：
// 真正的限流、封禁检查在 router 包里由装配测试覆盖，
// 这里要验的是「参数解析 → service → 状态码」这一段。
func newTestRouter(t *testing.T, svc *Service, adminIDs ...uint) (*gin.Engine, *Handler) {
	t.Helper()

	isAdmin := func(id uint) bool {
		for _, a := range adminIDs {
			if a == id {
				return true
			}
		}
		return false
	}
	h := NewHandler(svc, isAdmin)

	r := gin.New()
	r.GET("/api/boards", h.ListBoards)
	r.GET("/api/boards/:id", h.BoardDetail)
	r.GET("/api/boards/:id/resources", h.ListResources)
	r.GET("/api/resources", h.SearchResources)
	r.GET("/api/resources/:id", h.Detail)
	r.GET("/api/resources/:id/file", h.File)

	// 登录后的三条：建板块、删资料、传文件。
	// 上传在真实路由上单独成组（body 上限不同），这里直接挂同一段路径。
	auth := r.Group("/api", asUser(1))
	auth.POST("/boards", h.CreateBoard)
	auth.DELETE("/resources/:id", h.Delete)
	auth.POST("/boards/:id/resources", h.Upload)
	return r, h
}

// envelope 是所有接口共用的外壳。code=0 表示成功。
type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// do 发一次请求并返回状态码与外壳。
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

// getJSON 发 GET 并把 data 解到 out（out 可以为 nil，表示不关心 data）。
func getJSON(t *testing.T, r *gin.Engine, path string, out any) (int, envelope) {
	t.Helper()

	code, env := do(t, r, httptest.NewRequest(http.MethodGet, path, nil))
	if out != nil && len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, out); err != nil {
			t.Fatalf("data 解析失败: %v, raw=%s", err, env.Data)
		}
	}
	return code, env
}

// multipartBody 拼一个上传请求体。
func multipartBody(t *testing.T, filename string, content []byte, fields map[string]string) (*bytes.Buffer, string) {
	t.Helper()

	body := &bytes.Buffer{}
	w := multipart.NewWriter(body)
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			t.Fatalf("写字段 %s 失败: %v", k, err)
		}
	}
	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("创建表单文件失败: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("写文件内容失败: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("关闭 multipart 失败: %v", err)
	}
	return body, w.FormDataContentType()
}

// setup 建一个干净库 + 临时目录，并造一个用户与一个板块。
// 用户 id 固定是 1：路由里的 asUser(1) 就是它。
func setup(t *testing.T) (*gin.Engine, *Service, *Handler, uint, uint) {
	t.Helper()

	f := testutil.NewFixture(t)
	svc, err := NewService(f.DB(), user.NewUserService(f.DB()), Config{
		Dir:      t.TempDir(),
		MaxBytes: 1 << 20,
	})
	if err != nil {
		t.Fatalf("建 service 失败: %v", err)
	}
	u := f.User("uploader")
	if u.ID != 1 {
		t.Fatalf("夹具应当把第一个用户建成 id=1，got %d", u.ID)
	}
	board, err := svc.CreateBoard(context.Background(), u.ID, "软件安全", "课件与实验报告")
	if err != nil {
		t.Fatalf("建板块失败: %v", err)
	}

	r, h := newTestRouter(t, svc)
	return r, svc, h, u.ID, board.ID
}

func TestBoardListIsPublicAndShape(t *testing.T) {
	r, _, _, _, boardID := setup(t)

	var data struct {
		List []BoardView `json:"list"`
	}
	code, env := getJSON(t, r, "/api/boards", &data)
	if code != http.StatusOK || env.Code != 0 {
		t.Fatalf("status=%d code=%d msg=%s", code, env.Code, env.Message)
	}
	if len(data.List) != 1 || data.List[0].ID != boardID {
		t.Fatalf("list = %+v, want 一条板块 %d", data.List, boardID)
	}

	// 板块详情同样是公开的。
	detailPath := "/api/boards/" + strconv.FormatUint(uint64(boardID), 10)
	var detail BoardView
	if code, _ := getJSON(t, r, detailPath, &detail); code != http.StatusOK || detail.Name != "软件安全" {
		t.Errorf("board detail status=%d name=%q", code, detail.Name)
	}
}

func TestBoardDetailBadID(t *testing.T) {
	r, _, _, _, _ := setup(t)

	// 非数字 id 必须在边界挡掉，不能把原始字符串带进查询。
	if code, env := getJSON(t, r, "/api/boards/abc", nil); code != http.StatusBadRequest || env.Code == 0 {
		t.Errorf("status=%d code=%d, want 400 且 code != 0", code, env.Code)
	}
	// id=0 不是合法主键，同样按参数错误处理。
	if code, _ := getJSON(t, r, "/api/boards/0", nil); code != http.StatusBadRequest {
		t.Errorf("id=0 status=%d, want 400", code)
	}
	// 不存在是 404，而不是 200 + 空对象：前端据此显示「板块不见了」。
	if code, _ := getJSON(t, r, "/api/boards/99999", nil); code != http.StatusNotFound {
		t.Errorf("不存在的板块 status=%d, want 404", code)
	}
}

func TestCreateBoardValidation(t *testing.T) {
	r, _, _, _, _ := setup(t)

	// 空名字：binding:"required" 在 ShouldBindJSON 就挡掉。
	body := strings.NewReader(`{"name":"   "}`)
	req := httptest.NewRequest(http.MethodPost, "/api/boards", body)
	req.Header.Set("Content-Type", "application/json")
	if code, _ := do(t, r, req); code != http.StatusBadRequest {
		t.Errorf("空名字 status=%d, want 400", code)
	}

	// 合法请求返回板块本体，前端可以直接插进列表。
	body = strings.NewReader(`{"name":"算法竞赛","description":"题解与模板"}`)
	req = httptest.NewRequest(http.MethodPost, "/api/boards", body)
	req.Header.Set("Content-Type", "application/json")
	var created BoardView
	code, env := do(t, r, req)
	if code != http.StatusOK || env.Code != 0 {
		t.Fatalf("status=%d code=%d msg=%s", code, env.Code, env.Message)
	}
	if err := json.Unmarshal(env.Data, &created); err != nil {
		t.Fatalf("解析 data 失败: %v", err)
	}
	if created.Name != "算法竞赛" || created.ID == 0 {
		t.Errorf("created = %+v", created)
	}

	// 非法 JSON 不能把 500 抛给客户端。
	req = httptest.NewRequest(http.MethodPost, "/api/boards", strings.NewReader(`{`))
	req.Header.Set("Content-Type", "application/json")
	if code, _ := do(t, r, req); code != http.StatusBadRequest {
		t.Errorf("坏 JSON status=%d, want 400", code)
	}
}

func TestCreateBoardRequiresLogin(t *testing.T) {
	// 不挂 asUser，模拟游客直接打这个接口。
	svc, f := newService(t, 1<<20, 0)
	_ = f
	h := NewHandler(svc, nil)
	r := gin.New()
	r.POST("/api/boards", h.CreateBoard)

	req := httptest.NewRequest(http.MethodPost, "/api/boards", strings.NewReader(`{"name":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	if code, _ := do(t, r, req); code != http.StatusUnauthorized {
		t.Errorf("status=%d, want 401", code)
	}
}

func TestUploadEndpoint(t *testing.T) {
	r, _, _, _, boardID := setup(t)
	path := "/api/boards/" + strconv.FormatUint(uint64(boardID), 10) + "/resources"

	body, contentType := multipartBody(t, "第3章 实验报告.pdf", pdfBytes(256), map[string]string{
		"title":       "第 3 章 缓冲区溢出",
		"description": "含实验步骤与截图",
	})
	req := httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", contentType)

	var view ResourceView
	code, env := do(t, r, req)
	if code != http.StatusOK || env.Code != 0 {
		t.Fatalf("status=%d code=%d msg=%s", code, env.Code, env.Message)
	}
	if err := json.Unmarshal(env.Data, &view); err != nil {
		t.Fatalf("解析 data 失败: %v", err)
	}
	if view.Title != "第 3 章 缓冲区溢出" || view.Ext != ".pdf" || view.Preview != "pdf" {
		t.Errorf("view = %+v", view)
	}
	if view.Uploader.ID != 1 || view.Uploader.Name == "" {
		t.Errorf("上传者信息缺失: %+v", view.Uploader)
	}

	// 不支持的扩展名要回 415 而不是 400：前端据此提示「换个格式」，
	// 而不是「参数错了，自己找找哪里错」。
	body, contentType = multipartBody(t, "run.exe", []byte("MZ"), nil)
	req = httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", contentType)
	if code, env := do(t, r, req); code != http.StatusUnsupportedMediaType {
		t.Errorf("exe status=%d code=%d, want 415", code, env.Code)
	}

	// 内容与扩展名不符是 400，文案要提示「别改后缀名」。
	body, contentType = multipartBody(t, "假的.pdf", []byte("not a pdf"), nil)
	req = httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", contentType)
	if code, _ := do(t, r, req); code != http.StatusBadRequest {
		t.Errorf("假 pdf status=%d, want 400", code)
	}

	// 没带 file 字段：400，且不能是 500。
	body = &bytes.Buffer{}
	w := multipart.NewWriter(body)
	_ = w.WriteField("title", "只有标题")
	_ = w.Close()
	req = httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	if code, _ := do(t, r, req); code != http.StatusBadRequest {
		t.Errorf("缺文件 status=%d, want 400", code)
	}

	// 板块不存在要回 404，而不是把文件存下来再挂一条查不到的资料。
	missing := "/api/boards/99999/resources"
	body, contentType = multipartBody(t, "a.pdf", pdfBytes(32), nil)
	req = httptest.NewRequest(http.MethodPost, missing, body)
	req.Header.Set("Content-Type", contentType)
	if code, _ := do(t, r, req); code != http.StatusNotFound {
		t.Errorf("板块不存在 status=%d, want 404", code)
	}
}

func TestUploadEndpointQuotaAndSize(t *testing.T) {
	f := testutil.NewFixture(t)
	svc, err := NewService(f.DB(), user.NewUserService(f.DB()), Config{
		Dir:            t.TempDir(),
		MaxBytes:       128,
		UserQuotaBytes: 150,
	})
	if err != nil {
		t.Fatalf("建 service 失败: %v", err)
	}
	u := f.User("uploader")
	board, err := svc.CreateBoard(context.Background(), u.ID, "软件安全", "")
	if err != nil {
		t.Fatalf("建板块失败: %v", err)
	}
	r, _ := newTestRouter(t, svc)
	path := "/api/boards/" + strconv.FormatUint(uint64(board.ID), 10) + "/resources"

	// 单文件超上限：413，文案要给具体的 MB 数。
	body, contentType := multipartBody(t, "大.pdf", pdfBytes(256), nil)
	req := httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", contentType)
	code, env := do(t, r, req)
	if code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status=%d code=%d, want 413", code, env.Code)
	}
	if !strings.Contains(env.Message, "MB") {
		t.Errorf("message = %q, 应当带上限提示", env.Message)
	}

	// 第一份占掉 100 字节，第二份 100 会顶破 150 的配额。
	body, contentType = multipartBody(t, "一.pdf", pdfBytes(90), nil)
	req = httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", contentType)
	if code, env := do(t, r, req); code != http.StatusOK {
		t.Fatalf("第一份 status=%d msg=%s", code, env.Message)
	}

	secondPDF := append(pdfBytes(90), 'B')
	body, contentType = multipartBody(t, "二.pdf", secondPDF, nil)
	req = httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", contentType)
	code, env = do(t, r, req)
	if code != http.StatusRequestEntityTooLarge {
		t.Fatalf("超配额 status=%d, want 413", code)
	}
	// 文案要告诉用户「清一下自己的空间」，不能只说"失败"。
	if !strings.Contains(env.Message, "空间") {
		t.Errorf("message = %q, 应当说明是配额问题", env.Message)
	}
}

func TestDownloadHeadersAndCounting(t *testing.T) {
	r, svc, _, _, boardID := setup(t)
	content := pdfBytes(512)
	view, err := svc.Upload(context.Background(), UploadInput{
		UserID:   1,
		BoardID:  boardID,
		Title:    "讲义",
		Filename: "第1讲 绪论.pdf",
		Content:  bytes.NewReader(content),
	})
	if err != nil {
		t.Fatalf("上传失败: %v", err)
	}
	filePath := "/api/resources/" + strconv.FormatUint(uint64(view.ID), 10) + "/file"

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, filePath, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); got != "application/pdf" {
		t.Errorf("Content-Type = %q, want application/pdf", got)
	}
	// 预览默认 inline：PDF 要在 iframe 里直接打开，不能一打开就弹下载框。
	if got := w.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "inline;") {
		t.Errorf("Content-Disposition = %q, want inline", got)
	}
	// nosniff 不能少：浏览器猜类型猜成 text/html 时，一个 txt 就能当页面执行。
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
	if !bytes.Equal(w.Body.Bytes(), content) {
		t.Errorf("下载内容与上传内容不一致: %d vs %d bytes", w.Body.Len(), len(content))
	}

	// 中文文件名：filename= 里只能是 ASCII（否则有些客户端整条头都不认），
	// 真正的名字放 filename*=，RFC 5987 的百分号编码。
	cd := w.Header().Get("Content-Disposition")
	if !strings.Contains(cd, "filename*=UTF-8''") {
		t.Errorf("Content-Disposition 缺少 filename*: %q", cd)
	}
	if !strings.Contains(cd, "%E7%AC%AC1%E8%AE%B2") {
		t.Errorf("中文文件名没有正确编码: %q", cd)
	}

	// 预览不计下载数：否则「点开看一眼」也会被算成一次下载。
	afterPreview, err := svc.ResourceDetail(context.Background(), view.ID)
	if err != nil {
		t.Fatalf("读详情失败: %v", err)
	}
	if afterPreview.DownloadCount != 0 {
		t.Errorf("预览后 download_count = %d, want 0", afterPreview.DownloadCount)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, filePath+"?dl=1", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("下载 status=%d", w.Code)
	}
	if got := w.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "attachment;") {
		t.Errorf("下载时 Content-Disposition = %q, want attachment", got)
	}

	afterDownload, err := svc.ResourceDetail(context.Background(), view.ID)
	if err != nil {
		t.Fatalf("读详情失败: %v", err)
	}
	if afterDownload.DownloadCount != 1 {
		t.Errorf("下载后 download_count = %d, want 1", afterDownload.DownloadCount)
	}

	// 不存在的资料是 404，不是空文件。
	if code, _ := getJSON(t, r, "/api/resources/9999/file", nil); code != http.StatusNotFound {
		t.Errorf("不存在 status=%d, want 404", code)
	}
}

func TestBodyLimitLeavesRoomForMultipart(t *testing.T) {
	svc, _ := newService(t, 1<<20, 0)
	h := NewHandler(svc, nil)

	// 请求体上限必须比文件上限大：multipart 的分隔符与字段名也算在 body 里，
	// 卡成恰好等于文件上限，「正好 30 MB 的文件」就会在边缘被 413 挡掉。
	if got, want := h.BodyLimit(), int64(1<<20)+multipartOverhead; got != want {
		t.Errorf("BodyLimit() = %d, want %d", got, want)
	}
}

func TestResourceDetailEndpoint(t *testing.T) {
	r, svc, _, _, boardID := setup(t)
	view, err := svc.Upload(context.Background(), UploadInput{
		UserID:      1,
		BoardID:     boardID,
		Title:       "讲义",
		Description: "含实验步骤",
		Filename:    "a.pdf",
		Content:     bytes.NewReader(pdfBytes(64)),
	})
	if err != nil {
		t.Fatalf("上传失败: %v", err)
	}

	var got ResourceView
	path := "/api/resources/" + strconv.FormatUint(uint64(view.ID), 10)
	if code, _ := getJSON(t, r, path, &got); code != http.StatusOK {
		t.Fatalf("status=%d", code)
	}
	// 详情比列表多带板块名：从一条资料点进去时要能显示「属于哪个板块」。
	if got.ID != view.ID || got.BoardName != "软件安全" || got.Title != "讲义" {
		t.Errorf("detail = %+v", got)
	}
	if got.Description != "含实验步骤" {
		t.Errorf("description = %q", got.Description)
	}

	if code, _ := getJSON(t, r, "/api/resources/9999", nil); code != http.StatusNotFound {
		t.Errorf("不存在 status=%d, want 404", code)
	}
}

func TestDeleteEndpointPermissions(t *testing.T) {
	r, svc, h, _, boardID := setup(t)
	view, err := svc.Upload(context.Background(), UploadInput{
		UserID:   1,
		BoardID:  boardID,
		Title:    "讲义",
		Filename: "a.pdf",
		Content:  bytes.NewReader(pdfBytes(64)),
	})
	if err != nil {
		t.Fatalf("上传失败: %v", err)
	}
	path := "/api/resources/" + strconv.FormatUint(uint64(view.ID), 10)

	// 路由里的身份固定是 1，也就是上传者本人，先确认他能删。
	req := httptest.NewRequest(http.MethodDelete, path, nil)
	if code, _ := do(t, r, req); code != http.StatusOK {
		t.Fatalf("上传者删除 status=%d, want 200", code)
	}

	// 换一个身份（3 号，既不是上传者也不是板块创建者）走同一个 handler。
	other, err := svc.Upload(context.Background(), UploadInput{
		UserID:   1,
		BoardID:  boardID,
		Title:    "另一份",
		Filename: "b.pdf",
		Content:  bytes.NewReader(append(pdfBytes(64), 'B')),
	})
	if err != nil {
		t.Fatalf("上传失败: %v", err)
	}
	r2 := gin.New()
	r2.DELETE("/api/resources/:id", asUser(3), h.Delete)
	req = httptest.NewRequest(http.MethodDelete, "/api/resources/"+strconv.FormatUint(uint64(other.ID), 10), nil)
	if code, env := do(t, r2, req); code != http.StatusForbidden {
		t.Errorf("陌生人删除 status=%d code=%d, want 403", code, env.Code)
	}

	// 管理员可以删别人的资料。这里换一个 handler，只把 3 号判成管理员，
	// 请求身份也换成 3 号：既不是上传者、也不是板块创建者，
	// 能删成就只可能是走了「管理员」这条分支。
	adminH := NewHandler(svc, func(id uint) bool { return id == 3 })
	r3 := gin.New()
	r3.DELETE("/api/resources/:id", asUser(3), adminH.Delete)
	req = httptest.NewRequest(http.MethodDelete, "/api/resources/"+strconv.FormatUint(uint64(other.ID), 10), nil)
	if code, _ := do(t, r3, req); code != http.StatusOK {
		t.Errorf("管理员删除 status=%d, want 200", code)
	}
}

func TestListResourcesPagingAndSearch(t *testing.T) {
	r, svc, _, _, boardID := setup(t)
	path := "/api/boards/" + strconv.FormatUint(uint64(boardID), 10) + "/resources"

	for i := 0; i < 3; i++ {
		if _, err := svc.Upload(context.Background(), UploadInput{
			UserID:   1,
			BoardID:  boardID,
			Title:    fmt.Sprintf("第 %d 章", i+1),
			Filename: "x.pdf",
			Content:  bytes.NewReader(append(pdfBytes(32), byte('a'+i))),
		}); err != nil {
			t.Fatalf("上传失败: %v", err)
		}
	}

	var data struct {
		List     []ResourceView `json:"list"`
		Total    int64          `json:"total"`
		Page     int            `json:"page"`
		PageSize int            `json:"page_size"`
	}
	if code, _ := getJSON(t, r, path+"?page=1&page_size=2", &data); code != http.StatusOK {
		t.Fatalf("status=%d", code)
	}
	if data.Total != 3 || len(data.List) != 2 || data.PageSize != 2 {
		t.Errorf("total=%d len=%d page_size=%d, want 3/2/2", data.Total, len(data.List), data.PageSize)
	}
	// 新的在前：第 3 章应当排第一。
	if data.List[0].Title != "第 3 章" {
		t.Errorf("第一条 = %q, want 第 3 章", data.List[0].Title)
	}

	if code, _ := getJSON(t, r, path+"?keyword="+"%E7%AC%AC%202", &data); code != http.StatusOK {
		t.Fatalf("搜索 status=%d", code)
	}
	if data.Total != 1 {
		t.Errorf("搜索 total = %d, want 1", data.Total)
	}

	// page=0 与 page_size=0 都是参数错误，不能静默返回第一页。
	for _, q := range []string{"?page=0", "?page_size=0", "?page_size=999", "?page=abc"} {
		if code, _ := getJSON(t, r, path+q, nil); code != http.StatusBadRequest {
			t.Errorf("%s status=%d, want 400", q, code)
		}
	}
	// 关键词超过 50 字直接 400，而不是截断后再搜。
	if code, _ := getJSON(t, r, path+"?keyword="+strings.Repeat("a", 51), nil); code != http.StatusBadRequest {
		t.Errorf("超长关键词 status=%d, want 400", code)
	}

	// 空板块返回 [] 而不是 null：前端直接 .map 不会炸。
	empty, err := svc.CreateBoard(context.Background(), 1, "空板块", "")
	if err != nil {
		t.Fatalf("建板块失败: %v", err)
	}
	emptyPath := "/api/boards/" + strconv.FormatUint(uint64(empty.ID), 10) + "/resources"
	code, env := getJSON(t, r, emptyPath, nil)
	if code != http.StatusOK {
		t.Fatalf("空板块 status=%d", code)
	}
	if !strings.Contains(string(env.Data), `"list":[]`) {
		t.Errorf("空板块 data = %s, want list 是 []", env.Data)
	}
}

// TestSearchResourcesEndpoint 全站搜索是公开只读接口：
// 游客能搜、结果带板块名、参数错照样 400。
func TestSearchResourcesEndpoint(t *testing.T) {
	r, svc, _, _, boardID := setup(t)

	board, err := svc.BoardDetail(context.Background(), boardID)
	if err != nil {
		t.Fatalf("读板块失败: %v", err)
	}
	for i, title := range []string{"矩阵习题", "概率论笔记"} {
		if _, err := svc.Upload(context.Background(), UploadInput{
			UserID:   1,
			BoardID:  boardID,
			Title:    title,
			Filename: "x.pdf",
			Content:  bytes.NewReader(append(pdfBytes(32), byte('a'+i))),
		}); err != nil {
			t.Fatalf("上传 %q 失败: %v", title, err)
		}
	}

	var data struct {
		List  []ResourceView `json:"list"`
		Total int64          `json:"total"`
	}
	if code, _ := getJSON(t, r, "/api/resources?keyword=%E7%9F%A9%E9%98%B5", &data); code != http.StatusOK {
		t.Fatalf("搜索 status=%d, want 200", code)
	}
	if data.Total != 1 || len(data.List) != 1 || data.List[0].Title != "矩阵习题" {
		t.Fatalf("搜索命中 %+v, want 只有矩阵习题", data.List)
	}
	// 跨板块搜索必须带板块名，否则列表里一列同名文件分不清出处。
	if data.List[0].BoardName != board.Name {
		t.Errorf("board_name = %q, want %q", data.List[0].BoardName, board.Name)
	}

	// 不带关键词等于最新资料，两条都在。
	if code, _ := getJSON(t, r, "/api/resources", &data); code != http.StatusOK {
		t.Fatalf("空关键词 status=%d", code)
	}
	if data.Total != 2 {
		t.Errorf("空关键词 total=%d, want 2", data.Total)
	}

	for _, q := range []string{"?page=0", "?page_size=999", "?keyword=" + strings.Repeat("a", 51)} {
		if code, _ := getJSON(t, r, "/api/resources"+q, nil); code != http.StatusBadRequest {
			t.Errorf("%s status=%d, want 400", q, code)
		}
	}
}
