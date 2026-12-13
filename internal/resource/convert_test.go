package resource

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"forum-backend/internal/model"
	"forum-backend/internal/testutil"
	"forum-backend/internal/user"
)

// TestPreviewOf 钉住「按转换状态给出预览类型」这条规则。
//
// 三种状态对应三种界面：ready 走 iframe 看 PDF，pending 显示进度并轮询，
// 其余（空或 failed）给下载按钮。写错任何一个，用户看到的是
// 一片空白、永远转圈、或者明明转好了却还是让他下载。
func TestPreviewOf(t *testing.T) {
	cases := []struct {
		name string
		row  model.Resource
		want string
	}{
		{
			name: "老格式转好了给 pdf",
			row:  model.Resource{Ext: ".ppt", PreviewState: previewReady, PreviewPath: "derived/abc.pdf"},
			want: "pdf",
		},
		{
			name: "老格式排队中给 pending",
			row:  model.Resource{Ext: ".doc", PreviewState: previewPending},
			want: "pending",
		},
		{
			name: "老格式转换失败给 none",
			row:  model.Resource{Ext: ".ppt", PreviewState: previewFailed},
			want: "none",
		},
		{
			name: "老格式还没排上队给 none",
			row:  model.Resource{Ext: ".doc"},
			want: "none",
		},
		{
			name: "新格式不看转换状态",
			row:  model.Resource{Ext: ".pptx", PreviewState: previewFailed},
			want: "office",
		},
		{
			name: "PDF 与转换无关",
			row:  model.Resource{Ext: ".pdf"},
			want: "pdf",
		},
		{
			name: "图片走 img",
			row:  model.Resource{Ext: ".png"},
			want: "image",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := previewOf(c.row); got != c.want {
				t.Fatalf("previewOf(%s, %q) = %q，期望 %q", c.row.Ext, c.row.PreviewState, got, c.want)
			}
		})
	}
}

// TestNeedsConvert 确认只有 .ppt 与 .doc 走服务端转换。
//
// 多收一个扩展名就多一份内存风险：这台机器单次转换峰值能到 400 MB，
// 而 .xls 转成的 PDF 既不保真也不好转，放在这份名单里只有坏处。
func TestNeedsConvert(t *testing.T) {
	yes := []string{".ppt", ".doc"}
	no := []string{".pptx", ".docx", ".xls", ".xlsx", ".pdf", ".png", ".txt", ".zip", ""}
	for _, ext := range yes {
		if !needsConvert(ext) {
			t.Fatalf("%s 应该走转换", ext)
		}
	}
	for _, ext := range no {
		if needsConvert(ext) {
			t.Fatalf("%s 不该走转换", ext)
		}
	}
}

// TestEnqueueConvertGuardsForbidden 验证三种「不投递」的情况。
//
// 都不投递，但原因不同：没配 soffice 是不做这件事，
// 超上限与队列满是这次做不了。调用方据此决定标 failed 还是保持原样。
func TestEnqueueConvertGuardsForbidden(t *testing.T) {
	// 队列容量 1，第二次投递必然满，用来看队满的分支。
	svc := &Service{
		dir:             t.TempDir(),
		convertBin:      "/usr/bin/soffice",
		convertMaxBytes: 10,
		convertQueue:    make(chan convertJob, 1),
	}
	small := model.Resource{ID: 1, Ext: ".ppt", Size: 5, SHA256: "aaaa", StoragePath: "2026/12/aaaa.ppt"}

	if !svc.enqueueConvert(small) {
		t.Fatal("第一次投递应该成功")
	}
	if svc.enqueueConvert(small) {
		t.Fatal("队列已满，第二次投递应该失败")
	}

	big := model.Resource{ID: 2, Ext: ".ppt", Size: 11, SHA256: "bbbb", StoragePath: "2026/12/bbbb.ppt"}
	if svc.enqueueConvert(big) {
		t.Fatal("超过 convertMaxBytes 的文件不该投递")
	}

	// 没配 soffice：任何文件都不投，且这不是错误状态。
	svc.convertBin = ""
	if svc.enqueueConvert(small) {
		t.Fatal("没配转换器时不该投递")
	}
}

// TestFindPDF 覆盖「soffice 退出码 0 但没产物」这一种真实见过的失败。
func TestFindPDF(t *testing.T) {
	dir := t.TempDir()
	if _, err := findPDF(dir); err == nil {
		t.Fatal("空目录里应该报错")
	}

	// 大小写混着写也要认：LibreOffice 在某些过滤器下会输出 .PDF。
	if err := os.WriteFile(filepath.Join(dir, "deck.PDF"), []byte("%PDF-1.7"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := findPDF(dir)
	if err != nil {
		t.Fatalf("应该能找到 PDF: %v", err)
	}
	if filepath.Base(got) != "deck.PDF" {
		t.Fatalf("找到的是 %s", got)
	}
}

// TestNewServiceMakesDirAbsolute 钉住「根目录必须是绝对路径」这一条。
//
// 起因是一次真实的线上故障：配置里写的是 storage，落盘正常，
// 但转换时拼出的 -env:UserInstallation=file://storage/... 被 LibreOffice
// 当成「主机名 storage、路径为空」，soffice 卡住不动，CPU 时间为 0，
// 上传的那份资料永远停在 pending。
func TestNewServiceMakesDirAbsolute(t *testing.T) {
	f := testutil.NewFixture(t)
	svc, err := NewService(f.DB(), user.NewUserService(f.DB()), Config{Dir: "storage"})
	if err != nil {
		t.Fatalf("建 service 失败: %v", err)
	}
	if !filepath.IsAbs(svc.dir) {
		t.Fatalf("dir 必须是绝对路径，实际 %q", svc.dir)
	}
	// 顺手确认转换命令里的 profile 会拼成合法 URI。
	// 手写 "file://" + 路径有两个坑：相对路径会变成「主机名=storage、路径为空」；
	// Windows 的反斜杠会被转义成 %5C。两者都会让 soffice 直接起不来。
	profile := filepath.Join(svc.dir, ".convert-x", "profile")
	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(profile)}).String()
	if !strings.HasPrefix(uri, "file:") {
		t.Fatalf("UserInstallation URI 不合法: %s", uri)
	}
	if strings.Contains(uri, "%5C") {
		t.Fatalf("URI 里不该出现反斜杠: %s", uri)
	}
	// 生产在 Linux，路径以 / 开头，必然是三斜杠形式。本机跑测试时路径是 D:\，
	// url.URL 在 Windows 上的输出形式不同，这一条只在非 Windows 上断言。
	if runtime.GOOS != "windows" && !strings.HasPrefix(uri, "file:///") {
		t.Fatalf("UserInstallation URI 不合法: %s", uri)
	}
}

// TestPreviewFilePicksDerivedPDF 验证「预览读哪份文件」这条分叉。
//
// 没转好时必须回原件，否则详情页会拿到一个不存在的派生路径而 404；
// 转好之后必须读派生 PDF 并把 mime 换成 application/pdf，
// 沿用原件的 mime 会让 iframe 把它当附件触发下载。
func TestPreviewFilePicksDerivedPDF(t *testing.T) {
	svc, f := newService(t, 1<<20, 0)
	ctx := context.Background()
	u := f.User("ppt-uploader")
	board, err := svc.CreateBoard(ctx, u.ID, "课件", "")
	if err != nil {
		t.Fatalf("建板块失败: %v", err)
	}

	// 造一个带 OLE 复合文档头的 .ppt，过得了 upload 的魔数校验。
	ole := append([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1},
		bytes.Repeat([]byte{0x41}, 512)...)
	view, err := uploadOne(svc, u.ID, board.ID, "第 1 章 绪论.ppt", ole)
	if err != nil {
		t.Fatalf("上传失败: %v", err)
	}
	// 没配 soffice，所以状态为空，previewOf 给 none，预览只能回原件。
	if view.Preview != "none" {
		t.Fatalf("preview = %q, want none", view.Preview)
	}
	target, err := svc.PreviewFile(ctx, view.ID)
	if err != nil {
		t.Fatalf("取预览目标失败: %v", err)
	}
	if target.Mime != "application/vnd.ms-powerpoint" {
		t.Fatalf("没有派生文件时应回原件，mime = %q", target.Mime)
	}
	if filepath.Ext(target.Rel) != ".ppt" {
		t.Fatalf("没有派生文件时 Rel = %q", target.Rel)
	}

	// 模拟后台转换完成：写一份派生 PDF 并把路径记到行上。
	derived := filepath.Join(svc.dir, "derived")
	if err := os.MkdirAll(derived, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(derived, "abcdef.pdf"), pdfBytes(128), 0o644); err != nil {
		t.Fatal(err)
	}
	err = svc.db.Model(&model.Resource{}).Where("id = ?", view.ID).Updates(map[string]any{
		"preview_path":  "derived/abcdef.pdf",
		"preview_state": previewReady,
	}).Error
	if err != nil {
		t.Fatalf("写回派生路径失败: %v", err)
	}

	target, err = svc.PreviewFile(ctx, view.ID)
	if err != nil {
		t.Fatalf("取预览目标失败: %v", err)
	}
	if target.Rel != "derived/abcdef.pdf" {
		t.Fatalf("Rel = %q，期望派生 PDF", target.Rel)
	}
	if target.Mime != "application/pdf" {
		t.Fatalf("派生文件的 mime 必须是 application/pdf，实际 %q", target.Mime)
	}

	// 详情接口要把状态翻成 pdf，前端才会走 iframe 那条分支。
	fresh, err := svc.ResourceDetail(ctx, view.ID)
	if err != nil {
		t.Fatalf("取详情失败: %v", err)
	}
	if fresh.Preview != "pdf" {
		t.Fatalf("转好之后 preview = %q，want pdf", fresh.Preview)
	}
}
