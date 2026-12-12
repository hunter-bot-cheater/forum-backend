package article

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"forum-backend/internal/domain"
	"forum-backend/internal/model"
	"forum-backend/internal/testutil"
)

// seedBoard 直接插一个板块，绕开 resource 服务：
// 这里测的是「文章引用板块」，板块自身怎么建不是本用例的关注点。
func seedBoard(t *testing.T, db *gorm.DB, name string) *model.Board {
	t.Helper()

	owner := testutil.SeedUser(t, db, "board-owner-"+name)
	board := &model.Board{UserID: owner.ID, Name: name}
	if err := db.Create(board).Error; err != nil {
		t.Fatalf("插入板块 %q 失败: %v", name, err)
	}
	return board
}

// seedResource 往板块里插一条资料，用于验证引用卡片上的计数。
func seedResource(t *testing.T, db *gorm.DB, boardID, userID uint, name string) *model.Resource {
	t.Helper()

	row := &model.Resource{
		BoardID:     boardID,
		UserID:      userID,
		Title:       name,
		Filename:    name + ".pdf",
		Ext:         ".pdf",
		Mime:        "application/pdf",
		Size:        10,
		SHA256:      "deadbeef" + name,
		StoragePath: "2026/12/" + name + ".pdf",
	}
	if err := db.Create(row).Error; err != nil {
		t.Fatalf("插入资料 %q 失败: %v", name, err)
	}
	return row
}

// TestCreateLinksBoards 发布时带上两个板块，文章与关联表都要落下。
func TestCreateLinksBoards(t *testing.T) {
	db := testutil.NewDB(t)
	svc := NewArticleService(db, testutil.NewRedis(t), nil)
	author := testutil.SeedUser(t, db, "author")

	first := seedBoard(t, db, "软件安全")
	second := seedBoard(t, db, "高等数学")
	seedResource(t, db, first.ID, author.ID, "讲义")

	created, err := svc.Create(context.Background(), author.ID, "课程资料汇总", "正文",
		nil, first.ID, second.ID)
	if err != nil {
		t.Fatalf("发布失败: %v", err)
	}

	// 返回体里带着引用，前端发布后可以直接渲染。
	if len(created.Boards) != 2 {
		t.Fatalf("返回的引用 = %+v, want 2 条", created.Boards)
	}
	if created.Boards[0].ID != first.ID || created.Boards[0].Name != "软件安全" {
		t.Errorf("第一条引用 = %+v, want 软件安全", created.Boards[0])
	}
	if created.Boards[0].ResourceCount != 1 {
		t.Errorf("软件安全的资料数 = %d, want 1", created.Boards[0].ResourceCount)
	}

	// 库里真有这两行。
	var n int64
	if err := db.Model(&model.ArticleBoard{}).Where("article_id = ?", created.ID).Count(&n).Error; err != nil {
		t.Fatalf("统计关联失败: %v", err)
	}
	if n != 2 {
		t.Errorf("article_boards 行数 = %d, want 2", n)
	}
}

// TestCreateBoardsDedupeAndLimit 重复选的板块只留一条；超过 3 个直接拒绝。
func TestCreateBoardsDedupeAndLimit(t *testing.T) {
	db := testutil.NewDB(t)
	svc := NewArticleService(db, testutil.NewRedis(t), nil)
	author := testutil.SeedUser(t, db, "author")

	board := seedBoard(t, db, "软件安全")
	created, err := svc.Create(context.Background(), author.ID, "重复引用", "正文",
		nil, board.ID, board.ID, board.ID)
	if err != nil {
		t.Fatalf("重复选同一个板块不该报错: %v", err)
	}
	if len(created.Boards) != 1 {
		t.Errorf("引用 = %+v, want 去重后 1 条", created.Boards)
	}

	ids := make([]uint, 0, maxArticleBoards+1)
	for i := 0; i < maxArticleBoards+1; i++ {
		ids = append(ids, seedBoard(t, db, "板块"+string(rune('A'+i))).ID)
	}
	if _, err := svc.Create(context.Background(), author.ID, "引用太多", "正文", nil, ids...); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("超过上限应当报 ErrInvalidInput，实际 %v", err)
	}
}

// TestCreateRejectsUnknownBoard 引用不存在的板块要报错，不能静默丢掉。
// 静默丢掉的话，作者以为引用成功了，之后在文章里找不到，反复保存也修不好。
func TestCreateRejectsUnknownBoard(t *testing.T) {
	db := testutil.NewDB(t)
	svc := NewArticleService(db, testutil.NewRedis(t), nil)
	author := testutil.SeedUser(t, db, "author")

	if _, err := svc.Create(context.Background(), author.ID, "引用不存在", "正文", nil, 999999); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("不存在的板块应当报 ErrInvalidInput，实际 %v", err)
	}

	// 软删的板块同样算不存在：它的详情页已经 404，引用过去只会让人撞空。
	dead := seedBoard(t, db, "已删板块")
	if err := db.Delete(&model.Board{}, dead.ID).Error; err != nil {
		t.Fatalf("软删板块失败: %v", err)
	}
	if _, err := svc.Create(context.Background(), author.ID, "引用已删板块", "正文", nil, dead.ID); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("已删板块应当报 ErrInvalidInput，实际 %v", err)
	}

	// 失败一次之后不该留下「10 分钟内不许发同样内容」的占位：
	// 校验发生在占位之前，作者改完能立刻重发。
	if _, err := svc.Create(context.Background(), author.ID, "引用已删板块", "正文", nil); err != nil {
		t.Fatalf("改掉引用之后应当能立刻重发: %v", err)
	}
}

// TestUpdateReplacesBoards 编辑时引用是整体替换：换成别的、或者清空。
func TestUpdateReplacesBoards(t *testing.T) {
	db := testutil.NewDB(t)
	svc := NewArticleService(db, testutil.NewRedis(t), nil)
	author := testutil.SeedUser(t, db, "author")

	oldBoard := seedBoard(t, db, "旧板块")
	newBoard := seedBoard(t, db, "新板块")

	created, err := svc.Create(context.Background(), author.ID, "会被改的文章", "正文", nil, oldBoard.ID)
	if err != nil {
		t.Fatalf("发布失败: %v", err)
	}

	updated, err := svc.Update(context.Background(), created.ID, author.ID, "会被改的文章", "改过的正文", nil, newBoard.ID)
	if err != nil {
		t.Fatalf("编辑失败: %v", err)
	}
	if len(updated.Boards) != 1 || updated.Boards[0].ID != newBoard.ID {
		t.Fatalf("编辑后引用 = %+v, want 只剩新板块", updated.Boards)
	}

	// 再编辑一次且一个都不选：引用应当被清空，而不是留着上一次的。
	cleared, err := svc.Update(context.Background(), created.ID, author.ID, "会被改的文章", "再改一次", nil)
	if err != nil {
		t.Fatalf("编辑失败: %v", err)
	}
	if len(cleared.Boards) != 0 {
		t.Errorf("清空后引用 = %+v, want 空", cleared.Boards)
	}
	var n int64
	if err := db.Model(&model.ArticleBoard{}).Where("article_id = ?", created.ID).Count(&n).Error; err != nil {
		t.Fatalf("统计关联失败: %v", err)
	}
	if n != 0 {
		t.Errorf("清空后 article_boards 还剩 %d 行", n)
	}
}

// TestDetailIncludesBoards 详情要从缓存里也带出引用，并且计数只数未删的资料。
func TestDetailIncludesBoards(t *testing.T) {
	db := testutil.NewDB(t)
	svc := NewArticleService(db, testutil.NewRedis(t), nil)
	author := testutil.SeedUser(t, db, "author")

	board := seedBoard(t, db, "软件安全")
	seedResource(t, db, board.ID, author.ID, "留下的")
	gone := seedResource(t, db, board.ID, author.ID, "删掉的")
	if err := db.Delete(&model.Resource{}, gone.ID).Error; err != nil {
		t.Fatalf("软删资料失败: %v", err)
	}

	created, err := svc.Create(context.Background(), author.ID, "带引用的文章", "正文", nil, board.ID)
	if err != nil {
		t.Fatalf("发布失败: %v", err)
	}

	// 第一次走库，第二次走缓存：两次都必须带引用。
	for _, round := range []string{"回源", "命中缓存"} {
		detail, err := svc.Detail(context.Background(), created.ID)
		if err != nil {
			t.Fatalf("%s 读详情失败: %v", round, err)
		}
		if len(detail.Boards) != 1 {
			t.Fatalf("%s 详情引用 = %+v, want 1 条", round, detail.Boards)
		}
		if detail.Boards[0].ResourceCount != 1 {
			t.Errorf("%s 资料数 = %d, want 1（只数未删的）", round, detail.Boards[0].ResourceCount)
		}
	}
}

// TestDetailHidesDeletedBoard 板块被删之后，文章照常能打开，只是那条引用不再显示。
// 让整篇文章 500 是最糟的处置：读者会以为文章本身坏了。
func TestDetailHidesDeletedBoard(t *testing.T) {
	db := testutil.NewDB(t)
	svc := NewArticleService(db, testutil.NewRedis(t), nil)
	author := testutil.SeedUser(t, db, "author")

	board := seedBoard(t, db, "会被删的板块")
	created, err := svc.Create(context.Background(), author.ID, "引用了一个短命板块", "正文", nil, board.ID)
	if err != nil {
		t.Fatalf("发布失败: %v", err)
	}

	if err := db.Delete(&model.Board{}, board.ID).Error; err != nil {
		t.Fatalf("软删板块失败: %v", err)
	}
	// 缓存里还留着带引用的旧值，先清掉才测得到回源路径。
	svc.InvalidateDetailCache(context.Background(), created.ID)

	detail, err := svc.Detail(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("板块被删后详情不该失败: %v", err)
	}
	if len(detail.Boards) != 0 {
		t.Errorf("引用 = %+v, want 空", detail.Boards)
	}
}
