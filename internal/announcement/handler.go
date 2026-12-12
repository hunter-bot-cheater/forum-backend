package announcement

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"forum-backend/internal/domain"
	"forum-backend/internal/httputil"
	"forum-backend/pkg/response"
)

// Handler 是公告的 HTTP 入口：一个公开读、两个管理员读写。
type Handler struct {
	svc *Service
}

// NewHandler 由 router 在装配期调用一次。
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// saveReq 是保存公告的请求体。
type saveReq struct {
	Title     string `json:"title"`
	Content   string `json:"content"`
	Published bool   `json:"published"`
}

// Current godoc
// @Summary      当前公告
// @Description  没有发布过公告时 data 为 null。
// @Tags         announcement
// @Produce      json
// @Success      200  {object}  httputil.SwaggerEnvelope{data=announcement.View}
// @Router       /announcement [get]
// Current 处理 GET /api/announcement。
//
// 公开：公告就是给「还没登录的人」看的，要求登录等于让它在最该出现的时候消失。
func (h *Handler) Current(c *gin.Context) {
	view, err := h.svc.Current(c.Request.Context())
	if err != nil {
		httputil.MapServiceError(c, "load announcement", err)
		return
	}
	// view 为 nil 时 JSON 里是 null，前端判空即可。
	response.OK(c, view)
}

// Draft godoc
// @Summary      公告草稿（管理端）
// @Description  不管有没有发布都返回库里的那份，未发布过时 data 为 null。
// @Tags         announcement
// @Produce      json
// @Success      200  {object}  httputil.SwaggerEnvelope{data=announcement.View}
// @Failure      401  {string}  string  "未登录"
// @Failure      403  {string}  string  "不是管理员"
// @Security     Bearer
// @Router       /admin/announcement [get]
// Draft 处理 GET /api/admin/announcement。
func (h *Handler) Draft(c *gin.Context) {
	view, err := h.svc.Draft(c.Request.Context())
	if err != nil {
		httputil.MapServiceError(c, "load announcement draft", err)
		return
	}
	response.OK(c, view)
}

// Save godoc
// @Summary      保存或发布公告（管理端）
// @Description  published=true 立即对所有人可见；false 只存进库，游客看不到。
// @Tags         announcement
// @Accept       json
// @Produce      json
// @Param        body  body  announcement.saveReq  true  "标题、正文与是否发布"
// @Success      200  {object}  httputil.SwaggerEnvelope{data=announcement.View}
// @Failure      400  {string}  string  "标题或正文为空/超长"
// @Failure      401  {string}  string  "未登录"
// @Failure      403  {string}  string  "不是管理员"
// @Security     Bearer
// @Router       /admin/announcement [put]
// Save 处理 PUT /api/admin/announcement。
func (h *Handler) Save(c *gin.Context) {
	userID, ok := httputil.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}

	var req saveReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorWithCode(c, http.StatusBadRequest, response.ErrCodeBadRequest, "请求体格式不正确")
		return
	}

	view, err := h.svc.Save(c.Request.Context(), SaveInput{
		UserID:    userID,
		Title:     req.Title,
		Content:   req.Content,
		Published: req.Published,
	})
	if err != nil {
		if errors.Is(err, domain.ErrInvalidInput) {
			response.Error(c, http.StatusBadRequest, "标题不能为空且不超过 60 字，正文不能为空且不超过 8000 字")
			return
		}
		httputil.MapServiceError(c, "save announcement", err)
		return
	}
	response.OK(c, view)
}
