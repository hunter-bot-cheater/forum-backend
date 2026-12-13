// Package resource 实现资料板块：建板块、传文件、列资料、下载。
//
// 与 internal/upload 的分工：
//   - upload 管头像，图片必须重编码成小图，只保留 256 px；
//   - 这里管课件与试卷，原文件一个字节都不能动，用户下载下来要和上传前一模一样。
//
// 两者共用的三条做法是：内容哈希命名、临时文件 + rename 原子落盘、按扩展名白名单收文件。
//
// 文件不放在 uploads/ 下面：那个目录被 Nginx 整目录公开，
// 资料放进去等于绕过鉴权，任何人拿到地址就能下载。
package resource

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"forum-backend/internal/domain"
	"forum-backend/internal/model"
	"forum-backend/internal/paging"
	"forum-backend/internal/user"
)

const (
	// defaultMaxBytes 是单个文件的上限。
	// 30 MB 覆盖扫描版讲义与带图的实验报告；再大的多半是整本教材或视频，
	// 那类文件应该走网盘，不该塞进一台只剩十几 G 的服务器。
	defaultMaxBytes = 30 << 20

	// defaultUserQuota 是每个用户占用的总和上限。
	// 按一个班 30 人、每人 300 MB 算，最坏情况 9 GB，仍在当前磁盘余量之内。
	defaultUserQuota = 300 << 20

	// maxNameRunes 与 boards.name 的列宽对齐。
	maxBoardNameRunes = 32
	// maxTitleRunes 是资料标题上限，比列宽 120 字节留出中文三字节的余量。
	maxTitleRunes = 60
	// maxDescRunes 是资料说明上限，列表里最多展示三行。
	maxDescRunes = 200
)

// 文件类型。判定只看两样东西：扩展名 + 文件头。
// 不看 Content-Type：它由浏览器给，改一个字符就能骗过去。
type fileKind int

const (
	kindPDF fileKind = iota
	kindImage
	kindZip
	kindOLE
	kindText
)

// fileSpec 描述一种允许上传的类型。
type fileSpec struct {
	mime string
	kind fileKind
	// preview 告诉前端能不能在页面里直接看：
	// "image" 用 img，"pdf" 用 iframe 内置阅读器，
	// "office" 交前端解析（docx-preview / pptx-preview），
	// "text" 按纯文本展示，"none" 只给下载按钮，
	// "pending" 表示老格式正在后台转 PDF，转完会变成 "pdf"。
	//
	// 这里只声明「这类文件浏览器侧有可能读得动」，真正读不读得动由前端判断：
	// 加密的 docx、版式过怪的 pptx 会解析失败，那时前端回落到下载。
	// .ppt / .doc 这一格写 "none" 只是静态默认值：这两种文件要先经过
	// 后台转 PDF，最终给前端什么值由 previewOf 按转换结果决定。
	preview string
}

// allowedFiles 是唯一的白名单。
//
// 刻意不收 svg 与 html：这两种文件内联展示时就是一段可执行的页面，
// 等于给任何人一个在本站域下发 XSS 的入口。要收也可以，只能强制下载，
// 但「下载一个打不开的文件」对用户没有价值，不如直接拒掉。
var allowedFiles = map[string]fileSpec{
	".pdf":  {mime: "application/pdf", kind: kindPDF, preview: "pdf"},
	".jpg":  {mime: "image/jpeg", kind: kindImage, preview: "image"},
	".jpeg": {mime: "image/jpeg", kind: kindImage, preview: "image"},
	".png":  {mime: "image/png", kind: kindImage, preview: "image"},
	".gif":  {mime: "image/gif", kind: kindImage, preview: "image"},
	".webp": {mime: "image/webp", kind: kindImage, preview: "image"},
	".doc":  {mime: "application/msword", kind: kindOLE, preview: "none"},
	".xls":  {mime: "application/vnd.ms-excel", kind: kindOLE, preview: "none"},
	".ppt":  {mime: "application/vnd.ms-powerpoint", kind: kindOLE, preview: "none"},
	".docx": {mime: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", kind: kindZip, preview: "office"},
	".xlsx": {mime: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", kind: kindZip, preview: "none"},
	".pptx": {mime: "application/vnd.openxmlformats-officedocument.presentationml.presentation", kind: kindZip, preview: "office"},
	".txt":  {mime: "text/plain", kind: kindText, preview: "text"},
	".md":   {mime: "text/markdown", kind: kindText, preview: "text"},
	".zip":  {mime: "application/zip", kind: kindZip, preview: "none"},
}

// 上传失败的原因。handler 按类型映射状态码，不靠文案匹配。
var (
	ErrEmpty     = errors.New("resource: empty file")
	ErrTooLarge  = errors.New("resource: file exceeds size limit")
	ErrBadType   = errors.New("resource: file type not allowed")
	ErrBadMagic  = errors.New("resource: file content does not match extension")
	ErrQuota     = errors.New("resource: user quota exceeded")
	ErrForbidden = errors.New("resource: no permission")
)

// Config 是资源模块的运行参数，对应 config.yaml 的 resource 段。
type Config struct {
	// Dir 是资料根目录，必须是数据卷里的绝对路径或相对工作目录的路径。
	Dir string
	// MaxBytes 是单文件上限，0 表示用默认值。
	MaxBytes int64
	// UserQuotaBytes 是每个用户的总占用上限，0 表示用默认值。
	UserQuotaBytes int64
	// AccelPrefix 非空时下载改由 Nginx 发字节，这里只返回 X-Accel-Redirect。
	// 例如 /_files，Nginx 侧对应 location /_files/ { internal; alias ...; }。
	AccelPrefix string
	// ConvertBin 是 soffice 可执行文件路径，例如 /usr/bin/soffice。
	// 为空表示不做老格式（.ppt/.doc）转换，这类文件只给下载按钮。
	ConvertBin string
	// ConvertMaxBytes 是允许转换的单文件上限，0 表示用默认值 10 MB。
	ConvertMaxBytes int64
}

// Service 是资料板块的业务实现。
type Service struct {
	db        *gorm.DB
	users     *user.UserService
	dir       string
	maxBytes  int64
	userQuota int64
	accel     string
	// now 单独抽出来，测试里换成固定时间才能断言日期分目录。
	now func() time.Time

	// 老格式转换相关的字段见 convert.go。
	convertBin      string
	convertMaxBytes int64
	convertTimeout  time.Duration
	convertQueue    chan convertJob
}

// NewService 校验参数并建好根目录。
//
// 目录在启动时创建：磁盘没挂上、权限不对应该让服务起不来，
// 而不是让第一个上传的人吃一个 500。
func NewService(db *gorm.DB, users *user.UserService, cfg Config) (*Service, error) {
	dir := strings.TrimSpace(cfg.Dir)
	if dir == "" {
		return nil, errors.New("resource: dir is required")
	}
	// 先转成绝对路径再往下走。
	//
	// 配置里写的是「storage」这种相对路径，容器的工作目录是 /app，
	// 落盘本身能跑，但转换那一步会炸：LibreOffice 的 -env:UserInstallation
	// 要求 file:///<绝对路径>，拼上相对路径会变成 file://storage/...
	// 也就是「主机名=storage、路径为空」，soffice 会卡在那里不动
	// （实测进程活着、CPU 时间为 0，一直占着那一次转换的名额）。
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resource: resolve dir %s: %w", dir, err)
	}
	dir = absDir
	s := &Service{
		db:              db,
		users:           users,
		dir:             dir,
		maxBytes:        cfg.MaxBytes,
		userQuota:       cfg.UserQuotaBytes,
		accel:           strings.TrimSuffix(strings.TrimSpace(cfg.AccelPrefix), "/"),
		now:             time.Now,
		convertBin:      strings.TrimSpace(cfg.ConvertBin),
		convertMaxBytes: cfg.ConvertMaxBytes,
		convertTimeout:  defaultConvertTimeout,
		convertQueue:    make(chan convertJob, convertQueueLen),
	}
	if s.maxBytes <= 0 {
		s.maxBytes = defaultMaxBytes
	}
	if s.userQuota <= 0 {
		s.userQuota = defaultUserQuota
	}
	if s.convertMaxBytes <= 0 {
		s.convertMaxBytes = defaultConvertMaxBytes
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("resource: create dir %s: %w", dir, err)
	}
	// 转换 worker 与历史补转都放在装配期启动：
	// 前者必须在上传请求进来之前就绪，后者要能覆盖到发版前已经存在的老文件。
	s.startConverter()
	go s.backfillConversions()
	return s, nil
}

// MaxBytes 返回单文件上限，供路由层设置请求体限制。
func (s *Service) MaxBytes() int64 {
	return s.maxBytes
}

// UserQuota 返回每人配额，前端用来显示「还剩多少」。
func (s *Service) UserQuota() int64 {
	return s.userQuota
}

// Uploader 是列表里展示的上传者。
type Uploader struct {
	ID        uint   `json:"id"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
}

// BoardView 是板块列表与详情共用的形状。
type BoardView struct {
	ID            uint      `json:"id"`
	Name          string    `json:"name"`
	Description   string    `json:"description"`
	Owner         Uploader  `json:"owner"`
	ResourceCount int64     `json:"resource_count"`
	CreatedAt     time.Time `json:"created_at"`
}

// ResourceView 是一条资料。
type ResourceView struct {
	ID            uint      `json:"id"`
	BoardID       uint      `json:"board_id"`
	BoardName     string    `json:"board_name"`
	Title         string    `json:"title"`
	Description   string    `json:"description"`
	Filename      string    `json:"filename"`
	Ext           string    `json:"ext"`
	Mime          string    `json:"mime"`
	Size          int64     `json:"size"`
	DownloadCount int64     `json:"download_count"`
	Uploader      Uploader  `json:"uploader"`
	Preview       string    `json:"preview"`
	CreatedAt     time.Time `json:"created_at"`
}

// CreateBoard 建一个板块。当前规则是任何登录用户都能建，所以这里只校验字段。
func (s *Service) CreateBoard(ctx context.Context, userID uint, name, description string) (*BoardView, error) {
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	if userID == 0 {
		return nil, domain.ErrInvalidInput
	}
	if name == "" || utf8.RuneCountInString(name) > maxBoardNameRunes {
		return nil, fmt.Errorf("%w: board name must be 1..%d characters", domain.ErrInvalidInput, maxBoardNameRunes)
	}
	if utf8.RuneCountInString(description) > 300 {
		return nil, fmt.Errorf("%w: description too long", domain.ErrInvalidInput)
	}

	board := model.Board{UserID: userID, Name: name, Description: description}
	if err := s.db.WithContext(ctx).Create(&board).Error; err != nil {
		return nil, fmt.Errorf("create board: %w", err)
	}

	// 建完立刻查一次带计数的视图，前端拿到就能直接插进列表，不用再请求一遍。
	return s.boardView(ctx, board.ID)
}

// ListBoards 返回全部板块，按新到旧。
//
// 板块数量在可预见的规模里只有几十个，一次全返回比做分页更简单，
// 前端也能在本地做搜索。
//
// 刻意不进 Redis 缓存，理由有三条，都跟「省下来的那点」有关：
//   - 流量不大：一次进入资料页、一次打开写作页才读一遍，不像公告那样每次访问都要；
//   - 失效点很密：建板块、传资料、删资料都会改变 resource_count，
//     每条写路径都得记得清缓存，漏一处就出现「板块里明明有 5 份资料，页面上写 3」；
//   - 这条 SQL 本身很轻：几十行数据 + 一个按索引的计数子查询，亚毫秒级。
//
// 换成 Redis 之后省下的查询时间，抵不上「计数不对」被当成 bug 报上来的成本。
// 真到了板块上千、列表请求变热的时候，再按「列表 + 计数拆两次查、只缓存列表」的方式改。
func (s *Service) ListBoards(ctx context.Context) ([]BoardView, error) {
	rows := make([]model.Board, 0, 16)
	err := s.db.WithContext(ctx).
		Model(&model.Board{}).
		Select("boards.*, (SELECT COUNT(*) FROM resources r WHERE r.board_id = boards.id AND r.deleted_at IS NULL) AS resource_count").
		Order("boards.id DESC").
		Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("list boards: %w", err)
	}
	return s.boardViews(ctx, rows)
}

// BoardDetail 返回单个板块，不存在时是 domain.ErrNotFound。
func (s *Service) BoardDetail(ctx context.Context, boardID uint) (*BoardView, error) {
	return s.boardView(ctx, boardID)
}

// ListResources 返回一个板块下的资料，按新到旧分页。
// q 非空时按标题模糊匹配，空字符串表示不过滤。
func (s *Service) ListResources(ctx context.Context, boardID uint, q string, page paging.Query) ([]ResourceView, int64, error) {
	board, err := s.BoardDetail(ctx, boardID)
	if err != nil {
		return nil, 0, err
	}

	base := s.db.WithContext(ctx).Model(&model.Resource{}).Where("board_id = ?", boardID)
	q = strings.TrimSpace(q)
	if q != "" {
		// 只转义 LIKE 的通配符，其余字符按字面匹配。
		// 不转义的话，搜一个 % 会把整板块的资料都命中，看起来像搜索坏了。
		escaped := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(q)
		base = base.Where("title LIKE ?", "%"+escaped+"%")
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count resources: %w", err)
	}
	if total == 0 {
		return []ResourceView{}, 0, nil
	}

	rows := make([]model.Resource, 0, page.PageSize)
	if err := base.Order("id DESC").Offset(page.Offset()).Limit(page.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("list resources: %w", err)
	}

	views, err := s.resourceViews(ctx, rows, map[uint]string{board.ID: board.Name})
	if err != nil {
		return nil, 0, err
	}
	return views, total, nil
}

// SearchResources 跨全部板块按标题搜资料，空关键词等于「最新资料」。
//
// 板块内搜索由 ListResources 负责：那时板块名已经知道，只查一张表。
// 这里要跨板块，所以结果里必须带板块名，否则一列同名文件分不清出处。
//
// 搜索不进缓存：关键词是用户输入，key 空间没有上界，
// 命中率低到缓存反而成为「一次多余的 Redis 往返 + 一堆待过期的垃圾 key」。
// 也不给 title 建索引：LIKE '%kw%' 用不上 B+Tree 索引（前缀不定），
// 建了只会拖慢写入。按现在的规模（几千条资料）全表扫一遍是毫秒级；
// 真到十万条以上再换 MySQL FULLTEXT（ngram 分词器）或独立搜索服务，
// 那时搜索的排序与相关度也本来就该重做。
// 先分页取 id 再补名字，而不是 JOIN 之后一起分页：
// JOIN 不会改变行数（一个板块对应一条资料），但把子查询（资料计数）挪到
// 分页之后执行，只对当前页的板块算一次。
func (s *Service) SearchResources(ctx context.Context, q string, page paging.Query) ([]ResourceView, int64, error) {
	base := s.db.WithContext(ctx).Model(&model.Resource{})
	q = strings.TrimSpace(q)
	if q != "" {
		escaped := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(q)
		base = base.Where("title LIKE ?", "%"+escaped+"%")
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count resources: %w", err)
	}
	if total == 0 {
		return []ResourceView{}, 0, nil
	}

	rows := make([]model.Resource, 0, page.PageSize)
	if err := base.Order("id DESC").Offset(page.Offset()).Limit(page.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("search resources: %w", err)
	}

	names, err := s.boardNames(ctx, rows)
	if err != nil {
		return nil, 0, err
	}
	views, err := s.resourceViews(ctx, rows, names)
	if err != nil {
		return nil, 0, err
	}
	return views, total, nil
}

// boardNames 一次查回这一批资料所属板块的名字。
// 板块被删（软删）时查不到，用空名字兜住：列表里宁可少一行出处，
// 也不该让整页 500。
func (s *Service) boardNames(ctx context.Context, rows []model.Resource) (map[uint]string, error) {
	ids := make([]uint, 0, len(rows))
	seen := make(map[uint]struct{}, len(rows))
	for i := range rows {
		id := rows[i].BoardID
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	names := make(map[uint]string, len(ids))
	if len(ids) == 0 {
		return names, nil
	}

	var boards []model.Board
	if err := s.db.WithContext(ctx).Select("id", "name").Where("id IN ?", ids).Find(&boards).Error; err != nil {
		return nil, fmt.Errorf("load board names: %w", err)
	}
	for _, b := range boards {
		names[b.ID] = b.Name
	}
	return names, nil
}

// ResourceDetail 返回单条资料。
func (s *Service) ResourceDetail(ctx context.Context, id uint) (*ResourceView, error) {
	var row model.Resource
	if err := s.db.WithContext(ctx).First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("load resource: %w", err)
	}
	board, err := s.BoardDetail(ctx, row.BoardID)
	if err != nil {
		return nil, err
	}
	views, err := s.resourceViews(ctx, []model.Resource{row}, map[uint]string{board.ID: board.Name})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// UploadInput 是一次上传需要的字段。Content 由 handler 从 multipart 里取。
type UploadInput struct {
	UserID      uint
	BoardID     uint
	Title       string
	Description string
	Filename    string
	Content     io.Reader
}

// Upload 校验并保存一个文件，成功返回带 id 的资料视图。
//
// 顺序是刻意的：先校验字段，再写临时文件并顺手算哈希，最后才查配额。
// 配额查询要扫这个用户的所有资料行，放到文件校验前面做，
// 会让「传一个 exe 改名成 pdf」的请求也白跑一次聚合查询。
func (s *Service) Upload(ctx context.Context, in UploadInput) (*ResourceView, error) {
	if in.UserID == 0 {
		return nil, domain.ErrInvalidInput
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		// 没填标题就用原文件名去掉扩展名，省得前端强行要求用户再想一个名字。
		title = strings.TrimSuffix(filepath.Base(in.Filename), filepath.Ext(in.Filename))
	}
	if title == "" || utf8.RuneCountInString(title) > maxTitleRunes {
		return nil, fmt.Errorf("%w: title must be 1..%d characters", domain.ErrInvalidInput, maxTitleRunes)
	}
	description := strings.TrimSpace(in.Description)
	if utf8.RuneCountInString(description) > maxDescRunes {
		return nil, fmt.Errorf("%w: description too long", domain.ErrInvalidInput)
	}

	// 板块必须存在，否则会写出一条挂在空板块下的资料，列表里永远看不到。
	var board model.Board
	if err := s.db.WithContext(ctx).Select("id", "name").First(&board, in.BoardID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("load board: %w", err)
	}

	cleanName := cleanFilename(in.Filename)
	ext := strings.ToLower(filepath.Ext(cleanName))
	spec, ok := allowedFiles[ext]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrBadType, ext)
	}

	written, err := s.writeFile(ext, in.Content)
	if err != nil {
		return nil, err
	}

	// 落盘之后才发现超配额时，临时文件必须删掉，否则每被拒一次就漏一份残留。
	used, err := s.usedBytes(ctx, in.UserID)
	if err != nil {
		written.discard()
		return nil, err
	}
	if used+written.size > s.userQuota {
		written.discard()
		return nil, ErrQuota
	}

	row := model.Resource{
		BoardID:     in.BoardID,
		UserID:      in.UserID,
		Title:       title,
		Description: description,
		Filename:    cleanName,
		Ext:         ext,
		Mime:        spec.mime,
		Size:        written.size,
		SHA256:      written.sum,
		StoragePath: written.rel,
	}
	// 老格式先定下预转换状态，随记录一起入库，省掉入库后再 UPDATE 一趟。
	// 这一步只写状态，真正耗时几秒的转换由后台 worker 异步做，
	// 上传接口的返回时间不受影响。
	wantConvert := s.convertBin != "" && needsConvert(ext)
	if wantConvert {
		if row.Size > s.convertMaxBytes {
			// 超过上限，直接标失败，前端显示「下载后查看」。
			row.PreviewState = previewFailed
			wantConvert = false
		} else {
			row.PreviewState = previewPending
		}
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		// 文件可能是刚创建的，也可能是已存在的同内容文件。
		// 只删刚创建的那个，重复上传时把别人的文件删掉就出大事了。
		written.discard()
		return nil, fmt.Errorf("create resource: %w", err)
	}
	// 入队必须在入库之后：队列里带的是自增主键。
	// 队列满时把状态改成 failed，不让人对着一个永远「转换中」的页面等。
	if wantConvert && !s.enqueueConvert(row) {
		s.markPreview(row.ID, previewFailed, "")
		row.PreviewState = previewFailed
	}

	views, err := s.resourceViews(ctx, []model.Resource{row}, map[uint]string{board.ID: board.Name})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// Delete 删除一条资料。只有上传者本人与管理员能删。
//
// 板块创建者不再能删别人的资料：建板块只是「开个话题让人往里放东西」，
// 不等于拥有里面每一份内容。能删别人传的课件，等于把「谁往这门课里放了什么」
// 交给一个人决定，误删之后只能靠数据库备份找回。
func (s *Service) Delete(ctx context.Context, userID uint, id uint, isAdmin bool) error {
	var row model.Resource
	if err := s.db.WithContext(ctx).First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return domain.ErrNotFound
		}
		return fmt.Errorf("load resource: %w", err)
	}
	if !isAdmin && row.UserID != userID {
		return ErrForbidden
	}
	if err := s.db.WithContext(ctx).Delete(&model.Resource{}, id).Error; err != nil {
		return fmt.Errorf("delete resource: %w", err)
	}
	// 磁盘文件不删：同一份内容可能被别的板块或别的用户引用（按哈希去重）。
	// 真要回收空间，应该由一个扫描「库里没有任何行为引用的哈希」的清理任务来做，
	// 而不是在删除路径上猜有没有别人在用。
	return nil
}

// File 返回下载一条资料需要的元信息与磁盘绝对路径。
func (s *Service) File(ctx context.Context, id uint) (*model.Resource, string, error) {
	var row model.Resource
	if err := s.db.WithContext(ctx).First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, "", domain.ErrNotFound
		}
		return nil, "", fmt.Errorf("load resource: %w", err)
	}
	abs, err := s.resolveStoragePath(row.StoragePath)
	if err != nil {
		return nil, "", err
	}
	return &row, abs, nil
}

// previewTarget 是「页内预览该发哪个文件」的答案。
type previewTarget struct {
	// Rel 是相对资源根目录的路径，走 X-Accel 时拼给 Nginx 用。
	Rel string
	// Abs 是绝对路径，本机开发时由 Go 直接发字节。
	Abs string
	// Mime 是响应的 Content-Type。老格式的转换产物固定 application/pdf，
	// 不能沿用原件的 mime，否则 iframe 会把它当附件触发下载。
	Mime string
	// Filename 是展示用文件名，下载与预览都用用户上传时的原名。
	Filename string
}

// PreviewFile 决定页内预览该发哪个文件。
//
// 老格式转换成功的读派生 PDF；其余格式没有派生文件，直接回原文件。
// 这样前端只需要记一个地址，不用自己判断「这份资料该读哪一份」。
func (s *Service) PreviewFile(ctx context.Context, id uint) (*previewTarget, error) {
	var row model.Resource
	if err := s.db.WithContext(ctx).First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("load resource: %w", err)
	}
	target := previewTarget{Rel: row.StoragePath, Mime: row.Mime, Filename: row.Filename}
	if row.PreviewPath != "" {
		target.Rel = row.PreviewPath
		target.Mime = "application/pdf"
	}
	abs, err := s.resolveStoragePath(target.Rel)
	if err != nil {
		return nil, err
	}
	target.Abs = abs
	return &target, nil
}

// resolveStoragePath 把库里存的相对路径拼成绝对路径，并确认没有跑出根目录。
//
// 路径由服务端生成，理论上不会带 ..；这里再验一次是为了让漏洞只可能来自
// 代码 bug，而不是数据库里被手工改过的一行。
func (s *Service) resolveStoragePath(rel string) (string, error) {
	abs, err := filepath.Abs(filepath.Join(s.dir, filepath.FromSlash(rel)))
	if err != nil {
		return "", fmt.Errorf("resolve path: %w", err)
	}
	root, err := filepath.Abs(s.dir)
	if err != nil {
		return "", fmt.Errorf("resolve root: %w", err)
	}
	if abs != root && !strings.HasPrefix(abs, root+string(os.PathSeparator)) {
		return "", domain.ErrNotFound
	}
	return abs, nil
}

// AccelPrefix 返回 Nginx 内部路径前缀，空字符串表示由 Go 直接发文件。
func (s *Service) AccelPrefix() string {
	return s.accel
}

// RecordDownload 下载计数加一。
// 只加不改别的列，避免和「删除」这类并发操作互相覆盖整行。
func (s *Service) RecordDownload(ctx context.Context, id uint) {
	err := s.db.WithContext(ctx).
		Model(&model.Resource{}).
		Where("id = ?", id).
		UpdateColumn("download_count", gorm.Expr("download_count + 1")).Error
	if err != nil {
		// 计数失败不该影响已经发出的下载，所以只记日志不返回错误。
		// 这里没有 logger 依赖，交给调用方决定是否关心。
		return
	}
}

// usedBytes 统计一个用户当前占用的字节数。
func (s *Service) usedBytes(ctx context.Context, userID uint) (int64, error) {
	var total int64
	err := s.db.WithContext(ctx).
		Model(&model.Resource{}).
		Where("user_id = ?", userID).
		Select("COALESCE(SUM(size), 0)").
		Scan(&total).Error
	if err != nil {
		return 0, fmt.Errorf("sum user usage: %w", err)
	}
	return total, nil
}

// boardView 查单个板块并补上创建者与资料数。
func (s *Service) boardView(ctx context.Context, id uint) (*BoardView, error) {
	var row model.Board
	err := s.db.WithContext(ctx).
		Model(&model.Board{}).
		Select("boards.*, (SELECT COUNT(*) FROM resources r WHERE r.board_id = boards.id AND r.deleted_at IS NULL) AS resource_count").
		First(&row, id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("load board: %w", err)
	}
	views, err := s.boardViews(ctx, []model.Board{row})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// boardViews 批量补创建者信息。
func (s *Service) boardViews(ctx context.Context, rows []model.Board) ([]BoardView, error) {
	ids := make([]uint, 0, len(rows))
	for i := range rows {
		ids = append(ids, rows[i].UserID)
	}
	briefs, err := s.users.Briefs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]BoardView, 0, len(rows))
	for i := range rows {
		out = append(out, BoardView{
			ID:            rows[i].ID,
			Name:          rows[i].Name,
			Description:   rows[i].Description,
			Owner:         toUploader(briefs[rows[i].UserID]),
			ResourceCount: rows[i].ResourceCount,
			CreatedAt:     rows[i].CreatedAt,
		})
	}
	return out, nil
}

// resourceViews 批量补上传者信息与预览方式。boardNames 按板块 id 给出名字，
// 板块页只有一块（单元素 map），全站搜索则是一批。
func (s *Service) resourceViews(ctx context.Context, rows []model.Resource, boardNames map[uint]string) ([]ResourceView, error) {
	ids := make([]uint, 0, len(rows))
	for i := range rows {
		ids = append(ids, rows[i].UserID)
	}
	briefs, err := s.users.Briefs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]ResourceView, 0, len(rows))
	for i := range rows {
		out = append(out, ResourceView{
			ID:            rows[i].ID,
			BoardID:       rows[i].BoardID,
			BoardName:     boardNames[rows[i].BoardID],
			Title:         rows[i].Title,
			Description:   rows[i].Description,
			Filename:      rows[i].Filename,
			Ext:           rows[i].Ext,
			Mime:          rows[i].Mime,
			Size:          rows[i].Size,
			DownloadCount: rows[i].DownloadCount,
			Uploader:      toUploader(briefs[rows[i].UserID]),
			Preview:       previewOf(rows[i]),
			CreatedAt:     rows[i].CreatedAt,
		})
	}
	return out, nil
}

// previewOf 决定这条资料在页面里能怎么展示。
//
// 新格式（pptx / docx / 图片 / PDF / 文本）只看扩展名就够；
// 老格式（.ppt / .doc）取决于后台转换有没有成，
// 所以要把 pending / ready / none 三种情况分开告诉前端，
// 前端才能决定是等一会儿再刷，还是直接给下载按钮。
func previewOf(row model.Resource) string {
	if !needsConvert(row.Ext) {
		return allowedFiles[row.Ext].preview
	}
	switch row.PreviewState {
	case previewReady:
		return "pdf"
	case previewPending:
		return "pending"
	default:
		return "none"
	}
}

// toUploader 把 user.Brief 转成对外的形状。查不到用户时给一个占位名，
// 不让注销账号把整页资料变成空白。
func toUploader(b user.Brief) Uploader {
	name := b.DisplayName()
	if name == "" {
		name = "已注销用户"
	}
	return Uploader{ID: b.ID, Name: name, AvatarURL: b.AvatarURL}
}

// writtenFile 是一次落盘的结果。
type writtenFile struct {
	rel  string
	size int64
	sum  string
	// created 表示这个文件是本次新建的。重复内容复用了已有文件时为 false，
	// 出错回滚时只能删 created 为 true 的那份。
	created bool
	// abs 是绝对路径，删除临时文件时用。
	abs string
	// final 是 rename 之后的位置。
	final string
}

// discard 在入库失败或超配额时清掉这次留下的垃圾。
func (w writtenFile) discard() {
	if w.created {
		_ = os.Remove(w.final)
	}
}

// writeFile 把内容写到临时文件，校验文件头，再按内容哈希 rename 到最终位置。
//
// 全程流式处理：30 MB 的文件不整个读进内存，2 GB 的机器经不起来几个并发上传。
func (s *Service) writeFile(ext string, src io.Reader) (writtenFile, error) {
	tmp, err := os.CreateTemp(s.dir, ".incoming-*")
	if err != nil {
		return writtenFile{}, fmt.Errorf("resource: create temp: %w", err)
	}
	tmpName := tmp.Name()
	// 任何提前返回都要关掉并删掉临时文件；成功 rename 之后这个路径已经不存在，
	// Remove 失败也无所谓，所以统一 defer 是最省心的写法。
	defer func() {
		tmp.Close()
		os.Remove(tmpName)
	}()

	// 先读 512 字节判文件头。不够 512 的文件本身也过不了校验（空文件直接拒），
	// 所以这里把 ErrUnexpectedEOF 当成正常结束处理。
	head := make([]byte, 512)
	n, readErr := io.ReadFull(src, head)
	if readErr != nil && !errors.Is(readErr, io.ErrUnexpectedEOF) && !errors.Is(readErr, io.EOF) {
		return writtenFile{}, fmt.Errorf("resource: read head: %w", readErr)
	}
	head = head[:n]
	if n == 0 {
		return writtenFile{}, ErrEmpty
	}
	if err := verifyMagic(ext, head); err != nil {
		return writtenFile{}, err
	}

	hasher := sha256.New()
	// 多读一个字节：正好等于上限时才能区分「刚好」和「被截断」。
	body := io.LimitReader(io.MultiReader(bytes.NewReader(head), src), s.maxBytes+1)
	size, err := io.Copy(io.MultiWriter(tmp, hasher), body)
	if err != nil {
		return writtenFile{}, fmt.Errorf("resource: write temp: %w", err)
	}
	if size > s.maxBytes {
		return writtenFile{}, ErrTooLarge
	}
	if err := tmp.Close(); err != nil {
		return writtenFile{}, fmt.Errorf("resource: close temp: %w", err)
	}
	// 临时文件默认 0600，Nginx 用另一个用户读，必须放宽到 0644。
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return writtenFile{}, fmt.Errorf("resource: chmod temp: %w", err)
	}

	sum := hex.EncodeToString(hasher.Sum(nil))
	rel := path.Join(s.now().Format("2006"), s.now().Format("01"), sum[:16]+ext)
	final := filepath.Join(s.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return writtenFile{}, fmt.Errorf("resource: create subdir: %w", err)
	}

	// 同一份内容重复上传时直接复用已有文件，不再写一遍。
	if _, statErr := os.Stat(final); statErr == nil {
		return writtenFile{rel: rel, size: size, sum: sum, created: false, abs: tmpName, final: final}, nil
	}
	if err := os.Rename(tmpName, final); err != nil {
		return writtenFile{}, fmt.Errorf("resource: rename: %w", err)
	}
	return writtenFile{rel: rel, size: size, sum: sum, created: true, abs: final, final: final}, nil
}

// verifyMagic 按扩展名检查文件头。
//
// 只挡「把可执行文件改名成 pdf」这一类误传与恶意上传；
// 真正危险的是能被浏览器当页面执行的文件，而它们根本不在白名单里。
func verifyMagic(ext string, head []byte) error {
	spec, ok := allowedFiles[ext]
	if !ok {
		return ErrBadType
	}
	switch spec.kind {
	case kindPDF:
		if !bytes.HasPrefix(head, []byte("%PDF-")) {
			return ErrBadMagic
		}
	case kindImage:
		if !isImage(ext, head) {
			return ErrBadMagic
		}
	case kindZip:
		if !bytes.HasPrefix(head, []byte("PK\x03\x04")) {
			return ErrBadMagic
		}
	case kindOLE:
		// 旧版 Office 的复合文档头，固定 8 个字节。
		if !bytes.HasPrefix(head, []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}) {
			return ErrBadMagic
		}
	case kindText:
		// 纯文本没有魔数。这里不校验编码：Windows 上导出的中文 txt 常是 GBK，
		// 强行要求 UTF-8 会把正常文件拒掉，而它最终只当附件下载，不会被执行。
	}
	return nil
}

// isImage 按图片格式各自的魔数判断。
func isImage(ext string, head []byte) bool {
	switch ext {
	case ".jpg", ".jpeg":
		return bytes.HasPrefix(head, []byte{0xFF, 0xD8, 0xFF})
	case ".png":
		return bytes.HasPrefix(head, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A})
	case ".gif":
		return bytes.HasPrefix(head, []byte("GIF87a")) || bytes.HasPrefix(head, []byte("GIF89a"))
	case ".webp":
		// RIFF????WEBP：中间四字节是文件长度，不参与判断。
		return len(head) >= 12 && bytes.HasPrefix(head, []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP"))
	}
	return false
}

// cleanFilename 去掉路径与控制字符，只留给人看的文件名。
//
// 浏览器一般只传 basename，但 multipart 的内容是客户端说了算：
// 一个 "../../etc/passwd" 会被原样编码进来。这里只取最后一段，
// 并且把控制字符换成下划线，避免日志与下载头里出现换行。
func cleanFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == "/" {
		return "未命名文件"
	}
	// 列宽 200 字节，中文一个字三字节，留出余量按 120 个字符截。
	runes := []rune(name)
	if len(runes) > 80 {
		name = string(runes[:80])
	}
	return name
}
