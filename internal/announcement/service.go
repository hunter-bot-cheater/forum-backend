// Package announcement 实现站内公告：管理员维护一份说明，进站的人先看到，
// 之后随时可以从顶栏的公告图标再打开。
//
// 只有一行数据（见 model.Announcement），所以这里不需要列表、分页与排序：
// 读的是「当前那份」，写的是「把当前这份换掉」。
package announcement

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"forum-backend/internal/cache"
	"forum-backend/internal/domain"
	"forum-backend/internal/keys"
	"forum-backend/internal/metrics"
	"forum-backend/internal/model"
)

const (
	// 公告是弹窗里的一屏字，不是文档。标题超过 60 字会折成两行，
	// 正文超过 8000 字已经不是「进站先看一眼」的东西了。
	maxTitleRunes   = 60
	maxContentRunes = 8000
	// rowID 是唯一那一行的主键。常量写死而不是自增：
	// 自增意味着可以出现第二行，而第二行的存在本身就是一个 bug。
	rowID = 1
)

// 缓存 TTL。公告是「每个访客每次打开页面都要读」的数据，
// 但它读的是同一行，命中率接近 100%，所以 TTL 可以给得比较长：
//
//   - 有公告时 5 分钟：内容几天才改一次，而保存时一定会主动删缓存，
//     TTL 只是「删除失败」时的兜底，不是主要的失效手段。
//   - 没有公告时 1 分钟：这段空窗期很短（站长正在写第一份公告），
//     TTL 长一点能让「还没发公告」这个状态也吃掉全部流量；
//     万一是多实例、别的实例刚发了公告没删到这份缓存，最多也只滞后一分钟。
const (
	announcementTTL      = 5 * time.Minute
	announcementEmptyTTL = time.Minute
	// 5 分钟的 TTL 再抖 30 秒：避免所有实例的缓存在同一秒一起过期，
	// 那一下会同时回源，等于缓存没起作用。
	announcementTTLJitter = 30 * time.Second
)

// View 是公告对外的形状。游客与管理员拿到的字段相同，
// 区别只在「published=false 的那份只有管理员读得到」。
type View struct {
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	Published bool      `json:"published"`
	UpdatedAt time.Time `json:"updated_at"`
	// Version 是前端用来判断「这份公告我看过没」的版本号。
	//
	// 用毫秒时间戳而不是自增版本列：管理员改一个字也算新版本，
	// 而时间戳天然单调，不用维护一个额外的计数器。
	// 用毫秒是因为两次保存可能落在同一秒里（改错字立刻再存一次），
	// 秒级时间戳会让前端以为「还是上次那份」，弹窗就不再出现。
	Version int64 `json:"version"`
}

// Service 是公告的业务实现。
type Service struct {
	db *gorm.DB
	// rdb 可以为 nil：为 nil 时退化成每次直查数据库。
	// 保留这个分支是为了让只关心公告逻辑的单元测试不必造一个 Redis。
	rdb *redis.Client
}

// NewService 由 router 在装配期调用一次。
func NewService(db *gorm.DB, rdb *redis.Client) *Service {
	return &Service{db: db, rdb: rdb}
}

// cachedAnnouncement 是缓存里的完整值。
//
// 用一个包装结构而不是直接存 *View：nil 无法自己表达「缓存里有这个 key、
// 但它表示没有公告」，而「没有公告」正是需要被缓存的状态——
// 不然刚上线、还没写公告的那几天，每个访客都会打一次数据库。
type cachedAnnouncement struct {
	View *View `json:"view"`
}

// Current 返回当前发布的公告，没有发布过时返回 (nil, nil)。
//
// 用 nil 而不是「空公告」表示没有：前端据此决定要不要弹窗，
// 返回一个空对象会让它以为「有一份内容为空的公告」，照样弹一个空框。
func (s *Service) Current(ctx context.Context) (*View, error) {
	// 先读缓存。Redis 故障或值坏了都只记一笔降级，然后照常回源：
	// 公告读不到会让顶上来的弹窗消失，但不该让整个页面报错。
	if s.rdb != nil {
		var cached cachedAnnouncement
		hit, err := cache.LoadJSON(ctx, s.rdb, keys.AnnouncementKey, &cached)
		if err != nil {
			metrics.AnnouncementCacheEvents.WithLabelValues("degrade").Inc()
			slog.WarnContext(ctx, "load announcement cache", "error", err)
		}
		if hit {
			metrics.AnnouncementCacheEvents.WithLabelValues("hit").Inc()
			return cached.View, nil
		}
		metrics.AnnouncementCacheEvents.WithLabelValues("miss").Inc()
	}

	view, err := s.loadPublished(ctx)
	if err != nil {
		return nil, err
	}
	s.storeCurrent(ctx, view)
	return view, nil
}

// loadPublished 是真正的回源查询。
func (s *Service) loadPublished(ctx context.Context) (*View, error) {
	var row model.Announcement
	err := s.db.WithContext(ctx).Where("published = ?", true).First(&row, rowID).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("load announcement: %w", err)
	}
	return toView(&row), nil
}

// storeCurrent 回填缓存，失败只记日志。
//
// 回填失败不能影响本次响应：数据库已经查到了，用户该看到公告。
func (s *Service) storeCurrent(ctx context.Context, view *View) {
	if s.rdb == nil {
		return
	}
	ttl := announcementTTL
	if view == nil {
		ttl = announcementEmptyTTL
	} else {
		ttl = cache.JitterTTL(ttl, announcementTTLJitter)
	}
	if err := cache.StoreJSON(ctx, s.rdb, keys.AnnouncementKey, cachedAnnouncement{View: view}, ttl); err != nil {
		metrics.AnnouncementCacheEvents.WithLabelValues("degrade").Inc()
		slog.WarnContext(ctx, "store announcement cache", "error", err)
	}
}

// Draft 返回库里的那份，不管有没有发布，供管理后台回填表单。
func (s *Service) Draft(ctx context.Context) (*View, error) {
	var row model.Announcement
	err := s.db.WithContext(ctx).First(&row, rowID).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("load announcement: %w", err)
	}
	return toView(&row), nil
}

// SaveInput 是一次保存的入参。
type SaveInput struct {
	UserID    uint
	Title     string
	Content   string
	Published bool
}

// Save 覆盖写入公告。
//
// 发布与存草稿是同一条 SQL：published 只是这个结构体里的一个字段。
// 分成两个方法会让「先存草稿、再点发布」写两遍校验，而校验规则必须一致。
func (s *Service) Save(ctx context.Context, in SaveInput) (*View, error) {
	if in.UserID == 0 {
		return nil, domain.ErrInvalidInput
	}
	title := strings.TrimSpace(in.Title)
	content := strings.TrimSpace(in.Content)
	if title == "" || utf8.RuneCountInString(title) > maxTitleRunes {
		return nil, fmt.Errorf("%w: announcement title must be 1..%d characters", domain.ErrInvalidInput, maxTitleRunes)
	}
	if content == "" || utf8.RuneCountInString(content) > maxContentRunes {
		return nil, fmt.Errorf("%w: announcement content must be 1..%d characters", domain.ErrInvalidInput, maxContentRunes)
	}

	row := model.Announcement{
		ID:        rowID,
		Title:     title,
		Content:   content,
		Published: in.Published,
		UpdatedBy: in.UserID,
	}
	// OnConflict UpdateAll 就是一条 upsert：第一次保存是 INSERT，
	// 之后每次都是 UPDATE。用 Save 也能达到同样效果，但它先 UPDATE 再判断
	// RowsAffected，两次往返之间可能被另一个管理员插进来。
	err := s.db.WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error
	if err != nil {
		return nil, fmt.Errorf("save announcement: %w", err)
	}

	// 写入成功就删掉缓存。删在写库之后：反过来会出现「先删缓存、再写库失败」，
	// 删掉的这段时间别人回源读到旧值又回填，反而把旧值续了 5 分钟。
	//
	// 删失败不算保存失败（数据库已经改了）：TTL 是兜底，
	// 最坏情况是访客多看到 5 分钟旧公告。
	if s.rdb != nil {
		if err := cache.Delete(ctx, s.rdb, keys.AnnouncementKey); err != nil {
			slog.WarnContext(ctx, "invalidate announcement cache", "error", err)
		} else {
			metrics.AnnouncementCacheEvents.WithLabelValues("invalidate").Inc()
		}
	}

	// 重新读一次：UpdatedAt 由数据库/回调填，直接用内存里的值会因为
	// 「插入时 CreatedAt 为空」这类情况算错 version。
	saved, err := s.Draft(ctx)
	if err != nil {
		return nil, err
	}
	if saved == nil {
		return nil, errors.New("announcement: saved row disappeared")
	}
	return saved, nil
}

// toView 把模型转成对外结构，并算出前端用的版本号。
func toView(row *model.Announcement) *View {
	return &View{
		Title:     row.Title,
		Content:   row.Content,
		Published: row.Published,
		UpdatedAt: row.UpdatedAt,
		Version:   row.UpdatedAt.UnixMilli(),
	}
}
