package resource

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"forum-backend/internal/httputil"
	"forum-backend/internal/paging"
	"forum-backend/internal/textutil"
	"forum-backend/pkg/response"
)

// multipartOverhead 是 multipart 表单本身的开销：分隔符、字段名、结尾。
// 请求体上限要比文件上限多留这么多，否则「正好 30 MB 的文件」会被
// 请求体限制拦掉，用户看到的却是「文件太大」。
const multipartOverhead = 64 << 10

// maxKeywordRunes 是资料搜索词上限，与文章列表同口径。
const maxKeywordRunes = 50

// Handler 是资料板块的 HTTP 入口。
type Handler struct {
	svc *Service
	// isAdmin 判定一个用户 id 是不是管理端白名单里的人。
	// 由路由层用 config 的 admin.user_ids 构造（middleware.AdminChecker），
	// 与 /users/me 的 is_admin 用同一个判定源，否则会出现「菜单说我是管理员、
	// 删别人的资料却是 403」。
	isAdmin func(uint) bool
}

// NewHandler 注入 service 与管理员判定，由 router 在装配期调用。
func NewHandler(svc *Service, isAdmin func(uint) bool) *Handler {
	return &Handler{svc: svc, isAdmin: isAdmin}
}

// BodyLimit 是路由层应当设置的请求体上限，比文件上限多留 multipart 的开销。
func (h *Handler) BodyLimit() int64 {
	return h.svc.MaxBytes() + multipartOverhead
}

// ListBoards godoc
// @Summary      板块列表
// @Description  返回全部资料板块，按新到旧。不分页：板块数量只有几十个。
// @Tags         resources
// @Produce      json
// @Success      200  {object}  httputil.SwaggerEnvelope{data=boardListResp}
// @Router       /boards [get]
// ListBoards 处理 GET /api/boards。
//
// 不需要登录：资料是公开可看的，板块名与资料数也不该藏起来。
func (h *Handler) ListBoards(c *gin.Context) {
	boards, err := h.svc.ListBoards(c.Request.Context())
	if err != nil {
		httputil.MapServiceError(c, "list boards", err)
		return
	}
	response.OK(c, boardListResp{List: boards})
}

// CreateBoard godoc
// @Summary      创建板块
// @Description  任何登录用户都能建；创建者取自 token，不接受客户端指定。
// @Tags         resources
// @Accept       json
// @Produce      json
// @Param        body  body  createBoardReq  true  "板块名与一句话说明"
// @Success      200   {object}  httputil.SwaggerEnvelope{data=BoardView}
// @Failure      400   {string}  string  "名字为空或超长、说明超长"
// @Failure      401   {string}  string  "未登录"
// @Security     Bearer
// @Router       /boards [post]
// CreateBoard 处理 POST /api/boards。
func (h *Handler) CreateBoard(c *gin.Context) {
	userID, ok := httputil.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}

	var req createBoardReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "请求体格式不正确")
		return
	}

	board, err := h.svc.CreateBoard(c.Request.Context(), userID, req.Name, req.Description)
	if err != nil {
		httputil.MapServiceError(c, "create board", err)
		return
	}
	response.OK(c, board)
}

// BoardDetail godoc
// @Summary      板块详情
// @Tags         resources
// @Produce      json
// @Param        id   path  int  true  "板块 ID"
// @Success      200  {object}  httputil.SwaggerEnvelope{data=BoardView}
// @Failure      400  {string}  string  "id 格式不正确"
// @Failure      404  {string}  string  "板块不存在"
// @Router       /boards/{id} [get]
// BoardDetail 处理 GET /api/boards/:id。
func (h *Handler) BoardDetail(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	board, err := h.svc.BoardDetail(c.Request.Context(), id)
	if err != nil {
		httputil.MapServiceError(c, "board detail", err)
		return
	}
	response.OK(c, board)
}

// ListResources godoc
// @Summary      板块内资料列表
// @Description  按新到旧分页；keyword 只匹配标题，不匹配说明与文件名。
// @Tags         resources
// @Produce      json
// @Param        id         path   int     true   "板块 ID"
// @Param        keyword    query  string  false  "标题关键词，最长 50 字"
// @Param        page       query  int     false  "页码，默认 1"
// @Param        page_size  query  int     false  "每页条数，默认 10，最大 50"
// @Success      200  {object}  httputil.SwaggerEnvelope{data=resourceListResp}
// @Failure      400  {string}  string  "id、分页参数或关键词不合法"
// @Failure      404  {string}  string  "板块不存在"
// @Router       /boards/{id}/resources [get]
// ListResources 处理 GET /api/boards/:id/resources。
func (h *Handler) ListResources(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}

	page, pageSize, err := httputil.ParsePage(c)
	if err != nil {
		httputil.MapServiceError(c, "list resources", err)
		return
	}
	// ParsePage 内部已经跑过 paging.New，这里只是把两个数装回 Query，
	// 好让 service 复用 Offset()。再调一次 New 只会把同一条规则判两遍。
	query := paging.Query{Page: page, PageSize: pageSize}

	keyword := strings.TrimSpace(c.Query("keyword"))
	if textutil.TooLongRunes(keyword, maxKeywordRunes) {
		response.Error(c, http.StatusBadRequest, "关键词最长 50 个字")
		return
	}

	list, total, err := h.svc.ListResources(c.Request.Context(), id, keyword, query)
	if err != nil {
		httputil.MapServiceError(c, "list resources", err)
		return
	}
	response.OK(c, resourceListResp{
		List:     list,
		Total:    total,
		Page:     query.Page,
		PageSize: query.PageSize,
	})
}

// SearchResources godoc
// @Summary      全站搜索资料
// @Description  跨全部板块按标题搜；不带 keyword 时返回最新资料。
// @Tags         resources
// @Produce      json
// @Param        keyword    query  string  false  "标题关键词，最长 50 字"
// @Param        page       query  int     false  "页码，默认 1"
// @Param        page_size  query  int     false  "每页条数，默认 10，最大 50"
// @Success      200  {object}  httputil.SwaggerEnvelope{data=resourceListResp}
// @Failure      400  {string}  string  "分页参数或关键词不合法"
// @Router       /resources [get]
// SearchResources 处理 GET /api/resources。
//
// 与板块内列表分开而不是共用 /boards/:id/resources：那条路径要求板块存在，
// 而「我要找一份忘了放在哪个板块的课件」正是这里的场景。
func (h *Handler) SearchResources(c *gin.Context) {
	page, pageSize, err := httputil.ParsePage(c)
	if err != nil {
		httputil.MapServiceError(c, "search resources", err)
		return
	}
	query := paging.Query{Page: page, PageSize: pageSize}

	keyword := strings.TrimSpace(c.Query("keyword"))
	if textutil.TooLongRunes(keyword, maxKeywordRunes) {
		response.Error(c, http.StatusBadRequest, "关键词最长 50 个字")
		return
	}

	list, total, err := h.svc.SearchResources(c.Request.Context(), keyword, query)
	if err != nil {
		httputil.MapServiceError(c, "search resources", err)
		return
	}
	response.OK(c, resourceListResp{
		List:     list,
		Total:    total,
		Page:     query.Page,
		PageSize: query.PageSize,
	})
}

// Detail godoc
// @Summary      资料详情
// @Tags         resources
// @Produce      json
// @Param        id   path  int  true  "资料 ID"
// @Success      200  {object}  httputil.SwaggerEnvelope{data=ResourceView}
// @Failure      400  {string}  string  "id 格式不正确"
// @Failure      404  {string}  string  "资料或所属板块不存在"
// @Router       /resources/{id} [get]
// Detail 处理 GET /api/resources/:id。
func (h *Handler) Detail(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	view, err := h.svc.ResourceDetail(c.Request.Context(), id)
	if err != nil {
		httputil.MapServiceError(c, "resource detail", err)
		return
	}
	response.OK(c, view)
}

// Upload godoc
// @Summary      上传资料
// @Description  multipart 表单：file 必传，title 留空时用原文件名去掉扩展名。
//
//	只看扩展名与文件头，不看客户端声明的 Content-Type。
//
// @Tags         resources
// @Accept       multipart/form-data
// @Produce      json
// @Param        id           path      int     true   "板块 ID"
// @Param        file         formData  file    true   "文件，支持 pdf/jpg/png/gif/webp/doc/docx/xls/xlsx/ppt/pptx/txt/md/zip"
// @Param        title        formData  string  false  "资料标题，最长 60 字"
// @Param        description  formData  string  false  "一句话说明，最长 200 字"
// @Success      200  {object}  httputil.SwaggerEnvelope{data=ResourceView}
// @Failure      400  {string}  string  "文件为空、内容与扩展名不符、标题超长"
// @Failure      401  {string}  string  "未登录"
// @Failure      404  {string}  string  "板块不存在"
// @Failure      413  {string}  string  "文件或账号配额超限"
// @Failure      415  {string}  string  "扩展名不在白名单里"
// @Security     Bearer
// @Router       /boards/{id}/resources [post]
// Upload 处理 POST /api/boards/:id/resources。
func (h *Handler) Upload(c *gin.Context) {
	userID, ok := httputil.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}
	boardID, ok := parseID(c)
	if !ok {
		return
	}

	file, err := c.FormFile("file")
	if err != nil {
		// 请求体超限时 FormFile 报的是「读 body 失败」，不是「没有 file 字段」。
		// 不区分的话，用户传一个 40 MB 的 PDF 会看到「没有收到文件」，
		// 而文件明明选好了——他会以为是按钮坏了，反复重试。
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			response.ErrorWithCode(c, http.StatusRequestEntityTooLarge, response.ErrCodeInvalidInput,
				fmt.Sprintf("文件不能超过 %d MB", h.svc.MaxBytes()>>20))
			return
		}
		response.ErrorWithCode(c, http.StatusBadRequest, response.ErrCodeInvalidInput, "没有收到文件，请选择一个资料文件")
		return
	}
	// 先按声明的大小拒一次，省掉把超限文件完整读一遍的过程。
	// 这个值来自客户端可以撒谎，所以真正的上限仍然是路由上的 MaxBytesReader。
	if file.Size > h.svc.MaxBytes() {
		response.ErrorWithCode(c, http.StatusRequestEntityTooLarge, response.ErrCodeInvalidInput,
			fmt.Sprintf("文件不能超过 %d MB", h.svc.MaxBytes()>>20))
		return
	}

	f, err := file.Open()
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "文件读取失败，请重试")
		return
	}
	defer f.Close()

	view, err := h.svc.Upload(c.Request.Context(), UploadInput{
		UserID:      userID,
		BoardID:     boardID,
		Title:       c.PostForm("title"),
		Description: c.PostForm("description"),
		Filename:    file.Filename,
		Content:     f,
	})
	if err != nil {
		h.fail(c, err)
		return
	}
	response.OK(c, view)
}

// Delete godoc
// @Summary      删除资料
// @Description  上传者本人、板块创建者、管理员可以删。只删库里的记录，磁盘文件留给清理任务。
// @Tags         resources
// @Produce      json
// @Param        id   path  int  true  "资料 ID"
// @Success      200  {object}  httputil.SwaggerEnvelope
// @Failure      400  {string}  string  "id 格式不正确"
// @Failure      401  {string}  string  "未登录"
// @Failure      403  {string}  string  "不是上传者、不是板块创建者、也不是管理员"
// @Failure      404  {string}  string  "资料不存在"
// @Security     Bearer
// @Router       /resources/{id} [delete]
// Delete 处理 DELETE /api/resources/:id。
func (h *Handler) Delete(c *gin.Context) {
	userID, ok := httputil.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}
	id, ok := parseID(c)
	if !ok {
		return
	}

	isAdmin := h.isAdmin != nil && h.isAdmin(userID)
	if err := h.svc.Delete(c.Request.Context(), userID, id, isAdmin); err != nil {
		h.fail(c, err)
		return
	}
	response.OK(c, nil)
}

// File godoc
// @Summary      下载或预览资料
// @Description  不带 dl 参数时按 inline 返回，图片与 PDF 可以直接在页面里看；
//
//	带 dl=1 时按 attachment 返回并计入下载数。
//
// @Tags         resources
// @Produce      octet-stream
// @Param        id  path   int     true   "资料 ID"
// @Param        dl  query  string  false  "传 1 表示下载而不是预览"
// @Success      200  {file}  file
// @Failure      400  {string}  string  "id 格式不正确"
// @Failure      404  {string}  string  "资料不存在"
// @Router       /resources/{id}/file [get]
// File 处理 GET /api/resources/:id/file。
//
// 下载必须走这个接口而不是直接把磁盘目录挂成静态目录：
// 静态目录一旦公开，任何人猜到 hash 就能拿到文件，删除记录也不会生效。
// 生产把发字节这一步交给 Nginx（X-Accel-Redirect），Go 只做鉴权与记账。
func (h *Handler) File(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}

	row, abs, err := h.svc.File(c.Request.Context(), id)
	if err != nil {
		httputil.MapServiceError(c, "resource file", err)
		return
	}

	disposition := "inline"
	if c.Query("dl") == "1" {
		disposition = "attachment"
		// 只统计下载，不统计预览：预览是「点开看一眼」，
		// 把它算进下载数会让这个数字失去意义。
		h.svc.RecordDownload(c.Request.Context(), id)
	}

	// Content-Type 取白名单里写死的那一个，不用数据库里的 ext 反推：
	// 这两者在入库时已经一致，取常量能保证将来改白名单不会漏掉下载路径。
	c.Header("Content-Type", row.Mime)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", contentDisposition(disposition, row.Filename))
	// 允许浏览器缓存 5 分钟：翻回上一页不该重新下一遍 30 MB 的 PDF。
	// 用 private 而不是 public：内容虽然公开，但不该被中间代理长期留住，
	// 否则删掉一条资料后，代理还会继续把它发给下一个人。
	c.Header("Cache-Control", "private, max-age=300")

	if accel := h.svc.AccelPrefix(); accel != "" {
		// 只把相对路径拼给 Nginx，绝对路径不出现在响应头里：
		// 那等于把服务器的目录结构告诉了每一个下载的人。
		c.Header("X-Accel-Redirect", accel+"/"+strings.TrimPrefix(row.StoragePath, "/"))
		c.Status(http.StatusOK)
		return
	}

	// 本机开发直接由 Go 发文件。ServeFile 会自己处理 Range 请求，
	// 所以 PDF 阅读器翻页、断点续传都能用。
	http.ServeFile(c.Writer, c.Request, abs)
}

// Preview 处理 GET /api/resources/:id/preview。
//
// 和 File 共用两种发字节方式（Nginx X-Accel 或 Go 直发），区别只有三点：
// 读的是派生文件（老格式转好的 PDF），老格式没有派生文件就回原件；
// Content-Type 用 service 给的，转换产物固定 application/pdf；
// 永远是 inline，且不计下载数（预览是「点开看一眼」）。
func (h *Handler) Preview(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}

	target, err := h.svc.PreviewFile(c.Request.Context(), id)
	if err != nil {
		httputil.MapServiceError(c, "resource preview", err)
		return
	}

	c.Header("Content-Type", target.Mime)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", contentDisposition("inline", target.Filename))
	c.Header("Cache-Control", "private, max-age=300")

	if accel := h.svc.AccelPrefix(); accel != "" {
		c.Header("X-Accel-Redirect", accel+"/"+strings.TrimPrefix(target.Rel, "/"))
		c.Status(http.StatusOK)
		return
	}
	http.ServeFile(c.Writer, c.Request, target.Abs)
}

// parseID 取并校验路径上的 :id。
// 失败时已经写过 400 响应，调用方直接 return。
func parseID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		response.Error(c, http.StatusBadRequest, "id 格式不正确")
		return 0, false
	}
	return uint(id), true
}

// fail 把 service 的哨兵错误翻成 HTTP 语义。
//
// 400 与 413、415 分开是有意义的：前端据此决定提示「换个文件」
// 还是「文件太大，先压一下」还是「清理一下自己的空间」，
// 笼统地回 400 让前端只能猜。
func (h *Handler) fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrEmpty):
		response.ErrorWithCode(c, http.StatusBadRequest, response.ErrCodeInvalidInput, "文件是空的，换一个吧")
	case errors.Is(err, ErrTooLarge):
		response.ErrorWithCode(c, http.StatusRequestEntityTooLarge, response.ErrCodeInvalidInput,
			fmt.Sprintf("文件不能超过 %d MB", h.svc.MaxBytes()>>20))
	case errors.Is(err, ErrBadType):
		response.ErrorWithCode(c, http.StatusUnsupportedMediaType, response.ErrCodeInvalidInput,
			"不支持这种文件类型，可传 PDF、图片、Office 文档、TXT 或 ZIP")
	case errors.Is(err, ErrBadMagic):
		response.ErrorWithCode(c, http.StatusBadRequest, response.ErrCodeInvalidInput,
			"文件内容与扩展名不符，请确认没有改过后缀名")
	case errors.Is(err, ErrQuota):
		response.ErrorWithCode(c, http.StatusRequestEntityTooLarge, response.ErrCodeInvalidInput,
			fmt.Sprintf("你的资料空间已满（%d MB），先删掉一些旧资料再传", h.svc.UserQuota()>>20))
	case errors.Is(err, ErrForbidden):
		response.ErrorWithCode(c, http.StatusForbidden, response.ErrCodeForbidden, "只能删除自己上传的资料")
	default:
		httputil.MapServiceError(c, "resource operation", err)
	}
}

// contentDisposition 生成同时兼容老浏览器与中文文件名的响应头。
//
// filename= 里只放 ASCII：HTTP 头是 ISO-8859-1，直接塞 UTF-8 中文，
// 有些客户端会显示成乱码、有些会直接拒收整个头。
// 真正的名字放 filename*=，这是 RFC 5987 规定的编码方式，Chrome、Safari、
// 微信内置浏览器都认，下载下来的文件名就是上传时的原样。
func contentDisposition(kind, filename string) string {
	return fmt.Sprintf("%s; filename=%q; filename*=UTF-8''%s",
		kind, asciiFallback(filename), url.PathEscape(filename))
}

// asciiFallback 把文件名压成纯 ASCII，供不认 filename* 的老客户端使用。
//
// 引号与反斜杠必须去掉：它们在 quoted-string 里是语法字符，
// 一个文件名里带引号就能把整个响应头拆成两段。
func asciiFallback(name string) string {
	var b strings.Builder
	for _, r := range path.Base(name) {
		switch {
		case r < 0x20 || r == 0x7f:
			b.WriteByte('_')
		case r == '"' || r == '\\':
			b.WriteByte('_')
		case r < 0x80:
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" || out == "." || out == "/" {
		return "download"
	}
	return out
}
