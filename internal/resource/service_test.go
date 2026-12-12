package resource

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forum-backend/internal/domain"
	"forum-backend/internal/model"
	"forum-backend/internal/paging"
	"forum-backend/internal/testutil"
	"forum-backend/internal/user"
)

// newService 建一个落在 t.TempDir() 里的 service，测试结束自动清干净。
//
// 用临时目录而不是仓库里的 storage/：用例会写几十个文件，
// 落在项目目录里既污染工作区，也会让下一次 go test 读到上一次的残留。
// maxBytes 给 1 MB、quota 按用例传，超限与超配额的用例才好造。
func newService(t *testing.T, maxBytes, quota int64) (*Service, *testutil.Fixture) {
	t.Helper()

	f := testutil.NewFixture(t)
	svc, err := NewService(f.DB(), user.NewUserService(f.DB()), Config{
		Dir:            t.TempDir(),
		MaxBytes:       maxBytes,
		UserQuotaBytes: quota,
	})
	if err != nil {
		t.Fatalf("建 service 失败: %v", err)
	}
	return svc, f
}

// pdfBytes 造一段以 %PDF- 开头的内容。
// 不需要真的是合法 PDF：入库只校验文件头，真正打开它的人不是这些用例。
func pdfBytes(payload int) []byte {
	out := append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("A"), payload)...)
	return out
}

// uploadOne 走一次完整的上传，返回视图或错误。
func uploadOne(svc *Service, userID, boardID uint, name string, content []byte) (*ResourceView, error) {
	return svc.Upload(context.Background(), UploadInput{
		UserID:   userID,
		BoardID:  boardID,
		Filename: name,
		Content:  bytes.NewReader(content),
	})
}

// storageFiles 返回资料根目录下的普通文件（相对路径），用来断言
// 「该落盘的落了」「被拒的请求没留下垃圾」。
func storageFiles(t *testing.T, dir string) []string {
	t.Helper()

	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(dir, path)
		if relErr != nil {
			return relErr
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatalf("遍历资料目录失败: %v", err)
	}
	return out
}

func TestCreateBoardTrimsAndValidates(t *testing.T) {
	svc, f := newService(t, 1<<20, 0)
	ctx := context.Background()
	owner := f.User("owner")

	board, err := svc.CreateBoard(ctx, owner.ID, "  软件安全  ", "  课件与实验报告  ")
	if err != nil {
		t.Fatalf("建板块失败: %v", err)
	}
	// 首尾空格要去掉：列表里「 软件安全」和「软件安全」看起来是两个板块，
	// 点进去却是同一个，用户只会以为系统在重复建。
	if board.Name != "软件安全" {
		t.Errorf("name = %q, want 软件安全", board.Name)
	}
	if board.Description != "课件与实验报告" {
		t.Errorf("description = %q, want 去掉首尾空格", board.Description)
	}
	if board.Owner.ID != owner.ID {
		t.Errorf("owner.id = %d, want %d", board.Owner.ID, owner.ID)
	}
	// 空板块的资料数必须是 0 而不是 NULL：前端拿它做「N 份资料」，
	// JSON 里出现 null 会让模板渲染出 "null 份"。
	if board.ResourceCount != 0 {
		t.Errorf("resource_count = %d, want 0", board.ResourceCount)
	}

	cases := []struct {
		name  string
		title string
		desc  string
	}{
		{name: "空名字", title: "   ", desc: ""},
		{name: "名字过长", title: strings.Repeat("课", maxBoardNameRunes+1), desc: ""},
		{name: "说明过长", title: "正常", desc: strings.Repeat("说", 301)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.CreateBoard(ctx, owner.ID, tc.title, tc.desc); !errors.Is(err, domain.ErrInvalidInput) {
				t.Errorf("err = %v, want domain.ErrInvalidInput", err)
			}
		})
	}

	// 边界：正好 32 个汉字要能过。少判一个 >= 就会把合法名字挡在外面，
	// 而这种错只在「名字刚好卡在上限」时出现，平时看不出来。
	if _, err := svc.CreateBoard(ctx, owner.ID, strings.Repeat("课", maxBoardNameRunes), ""); err != nil {
		t.Errorf("名字正好 %d 字应当通过，got %v", maxBoardNameRunes, err)
	}
}

func TestUploadRejectsBadFiles(t *testing.T) {
	svc, f := newService(t, 1024, 0)
	ctx := context.Background()
	u := f.User("uploader")
	board, err := svc.CreateBoard(ctx, u.ID, "软件安全", "")
	if err != nil {
		t.Fatalf("建板块失败: %v", err)
	}

	cases := []struct {
		name    string
		file    string
		content []byte
		want    error
	}{
		{name: "空文件", file: "空.pdf", content: nil, want: ErrEmpty},
		{name: "可执行文件改后缀", file: "木马.pdf", content: []byte("MZ\x90\x00恶意内容"), want: ErrBadMagic},
		{name: "不在白名单", file: "脚本.exe", content: []byte("MZ"), want: ErrBadType},
		{name: "svg 也不收", file: "图.svg", content: []byte("<svg></svg>"), want: ErrBadType},
		{name: "docx 不是 zip", file: "报告.docx", content: []byte("不是压缩包"), want: ErrBadMagic},
		{name: "png 头不对", file: "截图.png", content: []byte("GIF89a"), want: ErrBadMagic},
		{name: "超过单文件上限", file: "大.pdf", content: pdfBytes(2048), want: ErrTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := uploadOne(svc, u.ID, board.ID, tc.file, tc.content)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}

	// 全被拒之后库里不能留下记录，磁盘上也不能留下临时文件。
	// 漏删临时文件的话，每被拒一次就漏一份 30 MB 的残留，磁盘迟早被吃满。
	if n := f.Count("resources"); n != 0 {
		t.Errorf("resources 行数 = %d, want 0", n)
	}
	if files := storageFiles(t, svc.dir); len(files) != 0 {
		t.Errorf("资料目录里还有文件: %v", files)
	}
}

func TestUploadSavesFileAndDedupesByContent(t *testing.T) {
	svc, f := newService(t, 1<<20, 0)
	ctx := context.Background()
	u := f.User("uploader")
	board, err := svc.CreateBoard(ctx, u.ID, "软件安全", "")
	if err != nil {
		t.Fatalf("建板块失败: %v", err)
	}

	content := pdfBytes(4096)
	first, err := uploadOne(svc, u.ID, board.ID, "第 3 章 缓冲区溢出.pdf", content)
	if err != nil {
		t.Fatalf("第一次上传失败: %v", err)
	}
	second, err := uploadOne(svc, u.ID, board.ID, "第 3 章 缓冲区溢出（重传）.pdf", content)
	if err != nil {
		t.Fatalf("第二次上传失败: %v", err)
	}

	// 标题留空时用原文件名去掉扩展名，重传时两个标题会不同，这是预期的：
	// 它们本来就是两条资料。这里关心的是「文件只存了一份」。
	if first.Size != int64(len(content)) || second.Size != int64(len(content)) {
		t.Errorf("size = %d / %d, want %d", first.Size, second.Size, len(content))
	}
	if first.Preview != "pdf" {
		t.Errorf("preview = %q, want pdf", first.Preview)
	}

	row1, path1, err := svc.File(ctx, first.ID)
	if err != nil {
		t.Fatalf("取第一条文件失败: %v", err)
	}
	row2, path2, err := svc.File(ctx, second.ID)
	if err != nil {
		t.Fatalf("取第二条文件失败: %v", err)
	}
	if row1.StoragePath != row2.StoragePath {
		t.Errorf("同内容应当落在同一个路径: %q vs %q", row1.StoragePath, row2.StoragePath)
	}
	if path1 != path2 {
		t.Errorf("绝对路径应当一致: %q vs %q", path1, path2)
	}

	// 下载到的字节必须和上传的一模一样：资料不做任何重编码，
	// 课件里的一张图被重新压过，学生打出来的报告就和老师的不一致了。
	got, err := os.ReadFile(path1)
	if err != nil {
		t.Fatalf("读落盘文件失败: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Errorf("落盘内容与上传内容不一致: got %d bytes, want %d", len(got), len(content))
	}

	if files := storageFiles(t, svc.dir); len(files) != 1 {
		t.Errorf("同内容上传两次应当只有 1 个物理文件，got %v", files)
	}
	// 路径形如 2026/12/<sha256 前 16 位>.pdf，文件名必须带上扩展名，
	// 否则 Nginx 发文件时没有可依赖的类型线索。
	if !strings.HasSuffix(row1.StoragePath, ".pdf") {
		t.Errorf("storage_path = %q, want 以 .pdf 结尾", row1.StoragePath)
	}
	// 相对路径不能是绝对路径：换机器、换挂载点时库里的数据不该失效。
	if filepath.IsAbs(row1.StoragePath) {
		t.Errorf("storage_path 应当是相对路径，got %q", row1.StoragePath)
	}
}

func TestUploadQuotaCountsBytesAndCleansUp(t *testing.T) {
	// 配额 1500 字节：第一份 1000 能过，第二份 1000 会顶破上限。
	svc, f := newService(t, 1<<20, 1500)
	ctx := context.Background()
	u := f.User("uploader")
	board, err := svc.CreateBoard(ctx, u.ID, "软件安全", "")
	if err != nil {
		t.Fatalf("建板块失败: %v", err)
	}

	if _, err := uploadOne(svc, u.ID, board.ID, "一.pdf", pdfBytes(1000)); err != nil {
		t.Fatalf("第一份应当成功: %v", err)
	}
	// 内容必须不同，否则会命中哈希去重、复用同一个物理文件，
	// 配额判断就变成「同样的内容能不能再挂一条记录」，测不到超配额。
	second := append(pdfBytes(1000), 'B')
	if _, err := uploadOne(svc, u.ID, board.ID, "二.pdf", second); !errors.Is(err, ErrQuota) {
		t.Fatalf("err = %v, want ErrQuota", err)
	}

	if n := f.Count("resources"); n != 1 {
		t.Errorf("resources 行数 = %d, want 1", n)
	}
	// 超配额那份的临时文件必须删掉，否则每次被拒都漏一份。
	if files := storageFiles(t, svc.dir); len(files) != 1 {
		t.Errorf("应当只剩第一份文件，got %v", files)
	}

	// 另一个用户不受影响：配额是按人算的，不是全站总量。
	other := f.User("other")
	if _, err := uploadOne(svc, other.ID, board.ID, "三.pdf", append(pdfBytes(1000), 'C')); err != nil {
		t.Errorf("另一个用户应当还能传: %v", err)
	}
}

func TestUploadTitleFallsBackToFilename(t *testing.T) {
	svc, f := newService(t, 1<<20, 0)
	ctx := context.Background()
	u := f.User("uploader")
	board, err := svc.CreateBoard(ctx, u.ID, "软件安全", "")
	if err != nil {
		t.Fatalf("建板块失败: %v", err)
	}

	view, err := uploadOne(svc, u.ID, board.ID, "第3章 实验报告.pdf", pdfBytes(32))
	if err != nil {
		t.Fatalf("上传失败: %v", err)
	}
	if view.Title != "第3章 实验报告" {
		t.Errorf("title = %q, want 第3章 实验报告", view.Title)
	}
	// 原始文件名要原样保留：下载时的文件名是它，不是哈希。
	if view.Filename != "第3章 实验报告.pdf" {
		t.Errorf("filename = %q", view.Filename)
	}

	// 标题超长要挡掉，而不是悄悄截断：截断会让用户看到的名字和自己写的不一样。
	if _, err := svc.Upload(ctx, UploadInput{
		UserID:   u.ID,
		BoardID:  board.ID,
		Title:    strings.Repeat("标", maxTitleRunes+1),
		Filename: "a.pdf",
		Content:  bytes.NewReader(pdfBytes(16)),
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("标题超长 err = %v, want domain.ErrInvalidInput", err)
	}
}

func TestUploadRequiresExistingBoard(t *testing.T) {
	svc, f := newService(t, 1<<20, 0)
	u := f.User("uploader")

	if _, err := uploadOne(svc, u.ID, 9999, "a.pdf", pdfBytes(16)); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("err = %v, want domain.ErrNotFound", err)
	}
}

func TestDeletePermissionMatrix(t *testing.T) {
	svc, f := newService(t, 1<<20, 0)
	ctx := context.Background()
	owner := f.User("board-owner")
	uploader := f.User("uploader")
	stranger := f.User("stranger")

	board, err := svc.CreateBoard(ctx, owner.ID, "软件安全", "")
	if err != nil {
		t.Fatalf("建板块失败: %v", err)
	}

	mk := func(t *testing.T) uint {
		t.Helper()
		view, err := uploadOne(svc, uploader.ID, board.ID, "资料.pdf", append(pdfBytes(64), []byte(t.Name())...))
		if err != nil {
			t.Fatalf("上传失败: %v", err)
		}
		return view.ID
	}

	t.Run("陌生人不能删", func(t *testing.T) {
		id := mk(t)
		if err := svc.Delete(ctx, stranger.ID, id, false); !errors.Is(err, ErrForbidden) {
			t.Fatalf("err = %v, want ErrForbidden", err)
		}
	})

	t.Run("上传者能删", func(t *testing.T) {
		id := mk(t)
		if err := svc.Delete(ctx, uploader.ID, id, false); err != nil {
			t.Fatalf("上传者删自己的资料应当成功: %v", err)
		}
		var n int64
		if err := f.DB().Model(&model.Resource{}).Where("id = ?", id).Count(&n).Error; err != nil {
			t.Fatalf("查库失败: %v", err)
		}
		if n != 0 {
			t.Errorf("删除后仍能查到这条资料")
		}
	})

	t.Run("板块创建者也不能删别人传的", func(t *testing.T) {
		id := mk(t)
		// 建板块只是开了个话题，不等于拥有里面的每一份内容。
		if err := svc.Delete(ctx, owner.ID, id, false); !errors.Is(err, ErrForbidden) {
			t.Fatalf("err = %v, want ErrForbidden", err)
		}
	})

	t.Run("管理员能删任何一条", func(t *testing.T) {
		id := mk(t)
		if err := svc.Delete(ctx, stranger.ID, id, true); err != nil {
			t.Fatalf("管理员应当能删: %v", err)
		}
	})

	t.Run("删不存在的返回 NotFound", func(t *testing.T) {
		if err := svc.Delete(ctx, owner.ID, 987654, true); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("err = %v, want domain.ErrNotFound", err)
		}
	})
}

func TestFileRejectsPathTraversal(t *testing.T) {
	svc, f := newService(t, 1<<20, 0)
	ctx := context.Background()
	u := f.User("uploader")
	board, err := svc.CreateBoard(ctx, u.ID, "软件安全", "")
	if err != nil {
		t.Fatalf("建板块失败: %v", err)
	}
	view, err := uploadOne(svc, u.ID, board.ID, "a.pdf", pdfBytes(16))
	if err != nil {
		t.Fatalf("上传失败: %v", err)
	}

	// 直接改库里的 storage_path，模拟「这一行被手工改过」或将来某处代码写错。
	// File 必须自己再验一次前缀，不能信任数据库里的值。
	if err := f.DB().Model(&model.Resource{}).Where("id = ?", view.ID).
		Update("storage_path", "../涂抹.txt").Error; err != nil {
		t.Fatalf("改库失败: %v", err)
	}
	if _, _, err := svc.File(ctx, view.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("err = %v, want domain.ErrNotFound", err)
	}
}

func TestListResourcesSearchEscapesLikeWildcards(t *testing.T) {
	svc, f := newService(t, 1<<20, 0)
	ctx := context.Background()
	u := f.User("uploader")
	board, err := svc.CreateBoard(ctx, u.ID, "软件安全", "")
	if err != nil {
		t.Fatalf("建板块失败: %v", err)
	}

	for i, title := range []string{"100%通过率报告", "普通课件", "第_章"} {
		content := append(pdfBytes(8), byte('a'+i))
		if _, err := svc.Upload(ctx, UploadInput{
			UserID:   u.ID,
			BoardID:  board.ID,
			Title:    title,
			Filename: "x.pdf",
			Content:  bytes.NewReader(content),
		}); err != nil {
			t.Fatalf("上传 %q 失败: %v", title, err)
		}
	}

	q := paging.Query{Page: 1, PageSize: 10}

	// 不转义的话 "％" 会变成 LIKE 的通配符，把三条全命中，
	// 看起来像「搜索根本没生效」。这里必须只命中带字面 % 的那条。
	got, total, err := svc.ListResources(ctx, board.ID, "%", q)
	if err != nil {
		t.Fatalf("搜索失败: %v", err)
	}
	if total != 1 || len(got) != 1 || got[0].Title != "100%通过率报告" {
		t.Errorf("搜 %% 命中 %d 条: %+v, want 只有 100%%通过率报告", total, got)
	}

	// 下划线同样是通配符（匹配任意一个字符）。不转义时 "第_章" 会去匹配 "第1章"。
	if got, _, err := svc.ListResources(ctx, board.ID, "第_章", q); err != nil {
		t.Fatalf("搜索失败: %v", err)
	} else if len(got) != 1 || got[0].Title != "第_章" {
		t.Errorf("搜 第_章 命中 %+v, want 只有字面那一条", got)
	}

	// 空关键词表示不过滤。
	if _, total, err := svc.ListResources(ctx, board.ID, "   ", q); err != nil {
		t.Fatalf("空搜索失败: %v", err)
	} else if total != 3 {
		t.Errorf("空关键词 total = %d, want 3", total)
	}
}

// TestSearchResourcesAcrossBoards 全站搜索要同时满足四件事：
// 跨板块命中、结果带板块名、通配符按字面处理、空关键词等于最新资料。
func TestSearchResourcesAcrossBoards(t *testing.T) {
	svc, f := newService(t, 1<<20, 0)
	ctx := context.Background()
	u := f.User("uploader")

	security, err := svc.CreateBoard(ctx, u.ID, "软件安全", "")
	if err != nil {
		t.Fatalf("建板块失败: %v", err)
	}
	math, err := svc.CreateBoard(ctx, u.ID, "高等数学", "")
	if err != nil {
		t.Fatalf("建板块失败: %v", err)
	}

	seed := []struct {
		board uint
		title string
		tag   byte
	}{
		{security.ID, "第1讲 注入", 'a'},
		{security.ID, "第2讲 注入进阶", 'b'},
		{math.ID, "第1讲 极限", 'c'},
		{math.ID, "100%通过率", 'd'},
	}
	for _, s := range seed {
		if _, err := svc.Upload(ctx, UploadInput{
			UserID:   u.ID,
			BoardID:  s.board,
			Title:    s.title,
			Filename: s.title + ".pdf",
			Content:  bytes.NewReader(append(pdfBytes(8), s.tag)),
		}); err != nil {
			t.Fatalf("上传 %q 失败: %v", s.title, err)
		}
	}

	q := paging.Query{Page: 1, PageSize: 10}

	// 命中两个板块里的「第1讲」，且每条都带得出自己的板块名。
	got, total, err := svc.SearchResources(ctx, "第1讲", q)
	if err != nil {
		t.Fatalf("全站搜索失败: %v", err)
	}
	if total != 2 || len(got) != 2 {
		t.Fatalf("命中 %d 条: %+v, want 2", total, got)
	}
	names := map[string]string{}
	for _, v := range got {
		names[v.Title] = v.BoardName
	}
	if names["第1讲 注入"] != "软件安全" || names["第1讲 极限"] != "高等数学" {
		t.Errorf("板块名 = %+v, want 各自板块", names)
	}

	// % 必须当字面量：不转义会把四条全命中。
	if got, total, err := svc.SearchResources(ctx, "%", q); err != nil {
		t.Fatalf("搜索失败: %v", err)
	} else if total != 1 || len(got) != 1 || got[0].Title != "100%通过率" {
		t.Errorf("搜 %% 命中 %+v, want 只有 100%%通过率", got)
	}

	// 空关键词不过滤，按新到旧分页。
	page1, total, err := svc.SearchResources(ctx, "  ", paging.Query{Page: 1, PageSize: 3})
	if err != nil {
		t.Fatalf("空关键词失败: %v", err)
	}
	if total != 4 || len(page1) != 3 {
		t.Fatalf("空关键词 total=%d len=%d, want 4/3", total, len(page1))
	}
	// 最新上传的是 100%通过率，第一页第一条应该是它。
	if page1[0].Title != "100%通过率" {
		t.Errorf("第一页首条 = %q, want 100%%通过率", page1[0].Title)
	}
	page2, _, err := svc.SearchResources(ctx, "", paging.Query{Page: 2, PageSize: 3})
	if err != nil {
		t.Fatalf("第二页失败: %v", err)
	}
	if len(page2) != 1 {
		t.Errorf("第二页 = %d 条, want 1", len(page2))
	}
}

func TestListBoardsOrderCountAndDetail(t *testing.T) {
	svc, f := newService(t, 1<<20, 0)
	ctx := context.Background()
	u := f.User("owner")

	first, err := svc.CreateBoard(ctx, u.ID, "先建的", "")
	if err != nil {
		t.Fatalf("建板块失败: %v", err)
	}
	second, err := svc.CreateBoard(ctx, u.ID, "后建的", "说明")
	if err != nil {
		t.Fatalf("建板块失败: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := uploadOne(svc, u.ID, first.ID, "a.pdf", append(pdfBytes(8), byte('a'+i))); err != nil {
			t.Fatalf("上传失败: %v", err)
		}
	}

	boards, err := svc.ListBoards(ctx)
	if err != nil {
		t.Fatalf("列板块失败: %v", err)
	}
	if len(boards) != 2 {
		t.Fatalf("板块数 = %d, want 2", len(boards))
	}
	// 新的在前：刚建的板块应该出现在第一屏，而不是让人往下翻。
	if boards[0].ID != second.ID {
		t.Errorf("第一个板块 = %d, want %d（后建的在前）", boards[0].ID, second.ID)
	}
	if boards[1].ResourceCount != 2 {
		t.Errorf("resource_count = %d, want 2", boards[1].ResourceCount)
	}

	detail, err := svc.BoardDetail(ctx, first.ID)
	if err != nil {
		t.Fatalf("板块详情失败: %v", err)
	}
	if detail.Name != "先建的" {
		t.Errorf("name = %q", detail.Name)
	}

	if _, err := svc.BoardDetail(ctx, 9999); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("不存在的板块 err = %v, want domain.ErrNotFound", err)
	}
}

func TestResourceDetailNotFound(t *testing.T) {
	svc, _ := newService(t, 1<<20, 0)
	if _, err := svc.ResourceDetail(context.Background(), 424242); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("err = %v, want domain.ErrNotFound", err)
	}
}

// TestVerifyMagic 是纯函数用例，不需要数据库。
// 文件头校验是这条链路上唯一「不看扩展名、只看内容」的地方，
// 它出错的后果是「能被浏览器执行的文件混进来」，所以每种格式都点一遍。
func TestVerifyMagic(t *testing.T) {
	zipHead := []byte("PK\x03\x04rest")
	oleHead := []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1, 0x00}

	cases := []struct {
		name string
		ext  string
		head []byte
		want error
	}{
		{"pdf 正常", ".pdf", []byte("%PDF-1.7\n"), nil},
		{"pdf 不符", ".pdf", []byte("hello"), ErrBadMagic},
		{"jpg 正常", ".jpg", []byte{0xFF, 0xD8, 0xFF, 0xE0}, nil},
		{"jpeg 后缀同样按 jpg 判", ".jpeg", []byte{0xFF, 0xD8, 0xFF, 0xE1}, nil},
		{"png 正常", ".png", []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}, nil},
		{"gif87 正常", ".gif", []byte("GIF87a...."), nil},
		{"gif89 正常", ".gif", []byte("GIF89a...."), nil},
		{"gif 不符", ".gif", []byte("GIF90a...."), ErrBadMagic},
		{"webp 正常", ".webp", []byte("RIFF\x24\x00\x00\x00WEBPVP8 "), nil},
		{"webp 只有 RIFF 不够", ".webp", []byte("RIFF\x24\x00\x00\x00AVI "), ErrBadMagic},
		{"docx 是 zip", ".docx", zipHead, nil},
		{"doc 是 OLE", ".doc", oleHead, nil},
		{"docx 用了 OLE 头", ".docx", oleHead, ErrBadMagic},
		{"txt 不校验内容", ".txt", []byte("随便什么"), nil},
		{"不在白名单", ".exe", []byte("MZ"), ErrBadType},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := verifyMagic(tc.ext, tc.head)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

// TestCleanFilename 覆盖 multipart 里客户端能自己编的那部分。
// 一个 "../../etc/passwd" 会被原样编码进请求，落库前必须压成 basename。
func TestCleanFilename(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"报告.pdf", "报告.pdf"},
		{"../../etc/passwd", "passwd"},
		{`C:\Users\me\实验.docx`, "实验.docx"},
		{"a\x00b.pdf", "a_b.pdf"}, // NUL 会把 C 字符串截断，也会让日志断行
		{"换\n行.pdf", "换_行.pdf"},   // 换行能把日志与响应头拆成两段
		{"   ", "未命名文件"},
		{"", "未命名文件"},
	}
	for _, tc := range cases {
		if got := cleanFilename(tc.in); got != tc.want {
			t.Errorf("cleanFilename(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
