package announcement

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"forum-backend/internal/domain"
	"forum-backend/internal/model"
	"forum-backend/internal/testutil"
)

// newService 准备一个干净库上的公告服务。
func newService(t *testing.T) (*Service, *testutil.Fixture) {
	t.Helper()

	f := testutil.NewFixture(t)
	return NewService(f.DB(), testutil.NewRedis(t)), f
}

// TestCurrentOnlyReturnsPublished 草稿不该被游客看到，这是「先写完再发」的前提。
func TestCurrentOnlyReturnsPublished(t *testing.T) {
	svc, f := newService(t)
	ctx := context.Background()
	admin := f.User("admin")

	// 一开始什么都没有：返回 nil 而不是空对象。
	if view, err := svc.Current(ctx); err != nil {
		t.Fatalf("读空公告失败: %v", err)
	} else if view != nil {
		t.Fatalf("空库应当返回 nil，实际 %+v", view)
	}

	draft, err := svc.Save(ctx, SaveInput{
		UserID:    admin.ID,
		Title:     "使用须知",
		Content:   "发文章前先看看版规。",
		Published: false,
	})
	if err != nil {
		t.Fatalf("存草稿失败: %v", err)
	}
	if draft.Published {
		t.Fatalf("草稿的 published 应当是 false")
	}

	// 草稿阶段游客仍然看不到。
	if view, err := svc.Current(ctx); err != nil {
		t.Fatalf("读公告失败: %v", err)
	} else if view != nil {
		t.Fatalf("未发布的公告不该对外可见，实际 %+v", view)
	}

	// 管理后台能读到这份草稿，表单回填要用。
	got, err := svc.Draft(ctx)
	if err != nil {
		t.Fatalf("读草稿失败: %v", err)
	}
	if got == nil || got.Title != "使用须知" || got.Published {
		t.Fatalf("草稿 = %+v, want 未发布的「使用须知」", got)
	}

	// 发布之后对所有人可见。
	if _, err := svc.Save(ctx, SaveInput{
		UserID:    admin.ID,
		Title:     "使用须知",
		Content:   "发文章前先看看版规。",
		Published: true,
	}); err != nil {
		t.Fatalf("发布失败: %v", err)
	}
	view, err := svc.Current(ctx)
	if err != nil {
		t.Fatalf("读公告失败: %v", err)
	}
	if view == nil || !view.Published || view.Title != "使用须知" {
		t.Fatalf("发布后 = %+v, want 可见的「使用须知」", view)
	}
	if view.Version == 0 {
		t.Error("version 不该是 0：前端靠它判断公告是否已读")
	}
}

// TestSaveKeepsSingleRow 反复保存永远只有一行。
// 多出行会让「当前公告」变成一次选择，而选择规则没人维护就会漂。
func TestSaveKeepsSingleRow(t *testing.T) {
	svc, f := newService(t)
	ctx := context.Background()
	admin := f.User("admin")

	for _, title := range []string{"第一版", "第二版", "第三版"} {
		if _, err := svc.Save(ctx, SaveInput{
			UserID:    admin.ID,
			Title:     title,
			Content:   "正文",
			Published: true,
		}); err != nil {
			t.Fatalf("保存 %q 失败: %v", title, err)
		}
	}

	if n := f.Count("announcements"); n != 1 {
		t.Errorf("announcements 行数 = %d, want 1", n)
	}
	view, err := svc.Current(ctx)
	if err != nil {
		t.Fatalf("读公告失败: %v", err)
	}
	if view == nil || view.Title != "第三版" {
		t.Errorf("当前公告 = %+v, want 第三版", view)
	}

	// 最后一次修改的人要记下来，出问题能对上是谁改的。
	var row model.Announcement
	if err := f.DB().First(&row, rowID).Error; err != nil {
		t.Fatalf("读模型失败: %v", err)
	}
	if row.UpdatedBy != admin.ID {
		t.Errorf("updated_by = %d, want %d", row.UpdatedBy, admin.ID)
	}
}

// TestVersionChangesOnEverySave 版本号必须每次都变：
// 管理员改一个错字再保存，看过的用户也应该重新看到一次。
func TestVersionChangesOnEverySave(t *testing.T) {
	svc, f := newService(t)
	ctx := context.Background()
	admin := f.User("admin")

	first, err := svc.Save(ctx, SaveInput{UserID: admin.ID, Title: "公告", Content: "第一版", Published: true})
	if err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	// 连续保存可能落在同一毫秒里，等 2ms 才谈得上「版本变了」。
	// 版本号本身用的是毫秒时间戳，这也是它必须是毫秒的原因。
	time.Sleep(2 * time.Millisecond)
	second, err := svc.Save(ctx, SaveInput{UserID: admin.ID, Title: "公告", Content: "第二版", Published: true})
	if err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	if second.Version <= first.Version {
		t.Errorf("version %d -> %d，应当递增", first.Version, second.Version)
	}
}

func TestSaveValidation(t *testing.T) {
	svc, f := newService(t)
	ctx := context.Background()
	admin := f.User("admin")

	cases := []struct {
		name string
		in   SaveInput
	}{
		{"没有操作者", SaveInput{Title: "标题", Content: "正文"}},
		{"标题为空", SaveInput{UserID: admin.ID, Title: "   ", Content: "正文"}},
		{"正文为空", SaveInput{UserID: admin.ID, Title: "标题", Content: "\n\t"}},
		{"标题超长", SaveInput{UserID: admin.ID, Title: strings.Repeat("题", maxTitleRunes+1), Content: "正文"}},
		{"正文超长", SaveInput{UserID: admin.ID, Title: "标题", Content: strings.Repeat("文", maxContentRunes+1)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.Save(ctx, tc.in); !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("err = %v, want domain.ErrInvalidInput", err)
			}
		})
	}

	// 边界值不能误伤：正好 60 字标题、正好 8000 字正文都要能存。
	if _, err := svc.Save(ctx, SaveInput{
		UserID:    admin.ID,
		Title:     strings.Repeat("题", maxTitleRunes),
		Content:   strings.Repeat("文", maxContentRunes),
		Published: true,
	}); err != nil {
		t.Fatalf("边界值应当能保存: %v", err)
	}
}

// TestCurrentUsesCacheUntilInvalidated 读的是缓存，保存会把它删掉。
//
// 验证手法：绕过 service 直接改库，如果 Current 立刻看到新值，说明它根本没走缓存。
func TestCurrentUsesCacheUntilInvalidated(t *testing.T) {
	svc, f := newService(t)
	ctx := context.Background()
	admin := f.User("admin")

	if _, err := svc.Save(ctx, SaveInput{UserID: admin.ID, Title: "第一版", Content: "正文", Published: true}); err != nil {
		t.Fatalf("发布失败: %v", err)
	}

	// 第一次读回源，并把结果写进缓存。
	if view, err := svc.Current(ctx); err != nil {
		t.Fatalf("读公告失败: %v", err)
	} else if view == nil || view.Title != "第一版" {
		t.Fatalf("公告 = %+v, want 第一版", view)
	}

	// 偷偷改库（不走 Save，所以不会删缓存）。
	if err := f.DB().Model(&model.Announcement{}).Where("id = ?", rowID).
		Update("title", "绕过缓存改的").Error; err != nil {
		t.Fatalf("改库失败: %v", err)
	}

	// 仍然读到旧标题，证明这次确实命中了缓存。
	if view, err := svc.Current(ctx); err != nil {
		t.Fatalf("读公告失败: %v", err)
	} else if view == nil || view.Title != "第一版" {
		t.Fatalf("公告 = %+v, want 仍然命中缓存的 第一版", view)
	}

	// 走 Save 保存会删缓存，下一次读就能看到新内容。
	if _, err := svc.Save(ctx, SaveInput{UserID: admin.ID, Title: "第二版", Content: "正文", Published: true}); err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	if view, err := svc.Current(ctx); err != nil {
		t.Fatalf("读公告失败: %v", err)
	} else if view == nil || view.Title != "第二版" {
		t.Fatalf("公告 = %+v, want 第二版", view)
	}
}

// TestEmptyAnnouncementIsCachedToo 「还没有公告」这个状态也要进缓存。
//
// 否则刚上线、站长还没写公告的那几天，每个访客每打开一次页面就打一次数据库——
// 而这恰好是最需要扛住的阶段。
func TestEmptyAnnouncementIsCachedToo(t *testing.T) {
	svc, f := newService(t)
	ctx := context.Background()
	admin := f.User("admin")

	if view, err := svc.Current(ctx); err != nil {
		t.Fatalf("读空公告失败: %v", err)
	} else if view != nil {
		t.Fatalf("空库应当返回 nil，实际 %+v", view)
	}

	// 直接插一行已发布的公告（不经过 Save，所以缓存不会被删）。
	row := model.Announcement{ID: rowID, Title: "突然出现的公告", Content: "正文", Published: true}
	if err := f.DB().Create(&row).Error; err != nil {
		t.Fatalf("插公告失败: %v", err)
	}
	if view, err := svc.Current(ctx); err != nil {
		t.Fatalf("读公告失败: %v", err)
	} else if view != nil {
		t.Fatalf("空状态被缓存了，这里不该看到新公告，实际 %+v", view)
	}

	// 走一次正常的保存（会删缓存），新内容立刻可见。
	if _, err := svc.Save(ctx, SaveInput{UserID: admin.ID, Title: "正式发布的公告", Content: "正文", Published: true}); err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	if view, err := svc.Current(ctx); err != nil {
		t.Fatalf("读公告失败: %v", err)
	} else if view == nil || view.Title != "正式发布的公告" {
		t.Fatalf("公告 = %+v, want 正式发布的公告", view)
	}
}

// TestCurrentFallsBackWhenRedisIsDown Redis 挂了公告照常能读。
// 缓存是加速手段，不该成为可用性的单点。
func TestCurrentFallsBackWhenRedisIsDown(t *testing.T) {
	f := testutil.NewFixture(t)
	// 127.0.0.1:1 上没有服务，连接会被立刻拒绝，不必等超时。
	dead := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1})
	t.Cleanup(func() { _ = dead.Close() })

	svc := NewService(f.DB(), dead)
	admin := f.User("admin")
	ctx := context.Background()

	if _, err := svc.Save(ctx, SaveInput{UserID: admin.ID, Title: "降级也要能读", Content: "正文", Published: true}); err != nil {
		t.Fatalf("Redis 不可用时保存不该失败: %v", err)
	}
	if view, err := svc.Current(ctx); err != nil {
		t.Fatalf("Redis 不可用时应退化成直查库: %v", err)
	} else if view == nil || view.Title != "降级也要能读" {
		t.Fatalf("公告 = %+v, want 降级也要能读", view)
	}
}

// TestNilRedisStillWorks 不传 Redis 时直接查库，用于只关心公告逻辑的单元测试。
func TestNilRedisStillWorks(t *testing.T) {
	f := testutil.NewFixture(t)
	svc := NewService(f.DB(), nil)
	admin := f.User("admin")
	ctx := context.Background()

	if _, err := svc.Save(ctx, SaveInput{UserID: admin.ID, Title: "没有缓存", Content: "正文", Published: true}); err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	if view, err := svc.Current(ctx); err != nil {
		t.Fatalf("读公告失败: %v", err)
	} else if view == nil || view.Title != "没有缓存" {
		t.Fatalf("公告 = %+v, want 没有缓存", view)
	}
}
