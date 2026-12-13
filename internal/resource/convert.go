package resource

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"forum-backend/internal/model"
)

// 老格式（.ppt / .doc）转 PDF 的实现。
//
// 为什么要在服务端转：
//   - .ppt 是 MS-PPT 二进制复合文档、.doc 是 MS-DOC 二进制格式，浏览器零支持，
//     JS 生态里也没有完整解析器（读都读不全，更谈不上渲染）；
//   - 用户手里的课件有不少仍是 2003 版，点进去只有一句「下载后查看」，
//     而这类文件恰恰是「扫一眼是不是这份」的高频场景。
//
// 为什么只转 PDF 不转 pptx / docx：
//   - 转 PDF 是 LibreOffice 的强项，版式还原度最高；转 pptx 会二次损失版式，
//     而用户手上的原件本身就能在 PowerPoint / WPS 里正常打开，转一份更差的给他没有意义；
//   - 下载永远给原件，转出来的 PDF 只用来在页面里看，原件一个字节都不动。
//
// 为什么串行、为什么限制大小：这台 ECS 是 2 核 1.7G，实测三个点：
//
//	582 KB 的 ppt  → 2.0 秒 / 峰值 216 MB
//	7.1 MB 的 pptx → 7.7 秒 / 峰值 341 MB
//	17.6 MB 的 pptx → 3 分 02 秒 / 峰值 497 MB
//
// 两个转换同时跑就是 1 GB，会把 MySQL 和 API 一起拖进 swap。
// 所以队列只有一个 worker，且超过 convertMaxBytes 的文件直接不转。

const (
	// derivedDir 是转换产物的子目录，与按日期分片的原文件分开。
	// 对账脚本要能一眼分清「用户传的」和「我们生成的」，
	// 混在 2026/12/ 里会把派生 PDF 当成孤儿文件删掉。
	derivedDir = "derived"

	// defaultConvertMaxBytes 是允许转换的单文件上限。
	// 10 MB 覆盖绝大多数课件，对应峰值约 400 MB、耗时十几秒，
	// 是这台 1.7G 机器还能留出余量的位置。
	defaultConvertMaxBytes = 10 << 20

	// defaultConvertTimeout 是单个文件的转换上限。
	// 超时直接杀进程组：卡住的 soffice 会一直占着几百 MB，比转不出来更糟。
	defaultConvertTimeout = 180 * time.Second

	// convertQueueLen 是排队上限。
	// 队列里只放任务描述（几十字节），真正吃内存的是正在转换的那一个，
	// 所以可以给得宽一些，让批量上传 20 个老文件时不用频繁落 failed。
	convertQueueLen = 64

	// memFloorKB 是开始转换前要求的最低可用内存（/proc/meminfo 的 MemAvailable）。
	// 低于这个值就跳过：宁可这一份预览不出来，也不要把在跑的 MySQL 挤进 swap。
	memFloorKB = 300 * 1024
)

// 转换状态。空字符串表示这份资料不需要转换（新格式或图片）。
const (
	previewPending = "pending"
	previewReady   = "ready"
	previewFailed  = "failed"
)

// convertJob 是一次待转换的任务。
type convertJob struct {
	id   uint
	src  string // 源文件绝对路径
	hash string // 源文件完整内容哈希，产物按前 16 位命名，天然与原件一一对应
	size int64
}

// convertExts 是会被转换的扩展名。
// 只收 .ppt 与 .doc：.xls 的表格渲染成 PDF 后既不好看也不好转，先不做。
var convertExts = map[string]bool{
	".ppt": true,
	".doc": true,
}

// needsConvert 判断这种扩展名是否走服务端转换。
func needsConvert(ext string) bool {
	return convertExts[ext]
}

// startConverter 起一个后台 worker，串行消费转换队列。
//
// 只在配置了 soffice 路径时启动：本机开发环境（Windows）多半没装 LibreOffice，
// 那时上传老格式文件只是没有预览，不影响上传本身。
func (s *Service) startConverter() {
	if s.convertBin == "" {
		return
	}
	if _, err := os.Stat(s.convertBin); err != nil {
		// 配置里写了路径但文件不存在，说明镜像少了依赖。
		// 记一条日志让部署的人看见，然后按「不转换」继续跑，不让服务起不来。
		log.Printf("resource: convert bin %s 不可用，老格式将不转换: %v", s.convertBin, err)
		s.convertBin = ""
		return
	}
	go s.runConverter()
}

// runConverter 是唯一的转换循环。
func (s *Service) runConverter() {
	for job := range s.convertQueue {
		s.convertAndRecord(job)
	}
}

// convertAndRecord 转一份文件并把结果写回数据库。
// 任何失败都只把状态标成 failed，让前端回到「下载后查看」，
// 不往上抛错：转换是增强功能，不该让上传失败。
func (s *Service) convertAndRecord(job convertJob) {
	rel, err := s.convertOne(job)
	if err != nil {
		log.Printf("resource: 转换资料 %d 失败: %v", job.id, err)
		s.markPreview(job.id, previewFailed, "")
		return
	}
	s.markPreview(job.id, previewReady, rel)
}

// convertOne 调 soffice 把一份老格式文件转成 PDF，返回产物的相对路径。
func (s *Service) convertOne(job convertJob) (string, error) {
	if !hasEnoughMemory() {
		return "", errors.New("可用内存不足，跳过转换")
	}

	// 每次转换用独立的临时目录，产物先落在这里，成功了再 rename 到最终位置。
	// 直接写目标路径的话，转到一半被超时杀掉会留下一个半截 PDF，
	// 前端拿到它会显示成「文件损坏」。
	work, err := os.MkdirTemp(s.dir, ".convert-*")
	if err != nil {
		return "", fmt.Errorf("create work dir: %w", err)
	}
	defer os.RemoveAll(work)

	out := filepath.Join(work, "out")
	profile := filepath.Join(work, "profile")
	if err := os.MkdirAll(out, 0o755); err != nil {
		return "", fmt.Errorf("create out dir: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), s.convertTimeout)
	defer cancel()

	// -env:UserInstallation 指定独立的用户配置目录。
	// soffice 默认锁 ~/.config/libreoffice，同一个 profile 被两个进程同时用会直接启动失败；
	// 容器里的 HOME 也未必可写。串行本来不会撞，独立目录顺带解决了权限问题。
	//
	// URI 必须用 url.URL 拼，不能手写 "file://" + 路径：
	// 相对路径会得到 file://storage/...（主机名=storage、路径为空），
	// soffice 会卡在那里不动，实测进程活着但 CPU 时间为 0。
	// url.URL 还会补上第三个斜杠并转义空格，正好是 LibreOffice 要的形式。
	profileURI := (&url.URL{Scheme: "file", Path: filepath.ToSlash(profile)}).String()
	cmd := exec.CommandContext(ctx, s.convertBin,
		"--headless",
		"--norestore",
		"-env:UserInstallation="+profileURI,
		"--convert-to", "pdf",
		"--outdir", out,
		job.src,
	)
	// 单独建进程组：soffice 是个外壳脚本，真正的 soffice.bin 是它的子进程。
	// 只杀父进程会留下一个继续吃几百 MB 的孤儿，必须整组杀。
	setProcessGroup(cmd)
	cmd.Cancel = func() error { return killProcessGroup(cmd) }
	// 等进程真正退出再往下走，避免 rename 时文件还被写着。
	cmd.WaitDelay = 10 * time.Second

	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return "", fmt.Errorf("soffice: %w (%s)", err, msg)
		}
		return "", fmt.Errorf("soffice: %w", err)
	}

	// soffice 有时退出码是 0 但什么都没产出（例如源文件损坏）。
	// 按目录里实际出现的 .pdf 判断，比相信退出码可靠。
	produced, err := findPDF(out)
	if err != nil {
		return "", err
	}

	// 校验文件头再往下走：确实见过 soffice 输出一个只有几字节的占位文件。
	head := make([]byte, 5)
	f, err := os.Open(produced)
	if err != nil {
		return "", fmt.Errorf("open produced: %w", err)
	}
	n, err := f.Read(head)
	f.Close()
	if err != nil && n < 5 {
		return "", fmt.Errorf("read produced: %w", err)
	}
	if string(head[:n]) != "%PDF-" {
		return "", errors.New("产物不是 PDF")
	}

	rel := path.Join(derivedDir, job.hash[:16]+".pdf")
	final := filepath.Join(s.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return "", fmt.Errorf("create derived dir: %w", err)
	}
	// 临时文件默认 0600，Nginx 用另一个用户读，必须放宽到 0644。
	if err := os.Chmod(produced, 0o644); err != nil {
		return "", fmt.Errorf("chmod produced: %w", err)
	}
	// 同一份内容重复上传时，这里会覆盖上一次的产物。
	// 覆盖是幂等的，因为源文件相同、转换参数相同。
	if err := os.Rename(produced, final); err != nil {
		return "", fmt.Errorf("rename produced: %w", err)
	}
	return rel, nil
}

// findPDF 在输出目录里找那个唯一的 PDF。
func findPDF(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("read out dir: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.EqualFold(filepath.Ext(e.Name()), ".pdf") {
			return filepath.Join(dir, e.Name()), nil
		}
	}
	return "", errors.New("soffice 没有产出 PDF")
}

// enqueueConvert 尝试把一份资料投进转换队列，返回是否投递成功。
//
// 队列满时直接返回 false，由调用方决定怎么标记状态：
// 上传路径会标 failed（用户看到「下载后查看」），回填路径会保持原样（下次启动再试）。
func (s *Service) enqueueConvert(row model.Resource) bool {
	if s.convertBin == "" || !needsConvert(row.Ext) {
		return false
	}
	// 超过大小上限的不转：17 MB 的课件实测要 3 分钟、近 500 MB 内存，
	// 转一次的风险远大于「这份课件要下载才能看」的不便。
	if row.Size > s.convertMaxBytes {
		return false
	}
	job := convertJob{
		id:   row.ID,
		src:  filepath.Join(s.dir, filepath.FromSlash(row.StoragePath)),
		hash: row.SHA256,
		size: row.Size,
	}
	select {
	case s.convertQueue <- job:
		return true
	default:
		return false
	}
}

// markPreview 回写转换状态。失败只记日志：
// 状态写不进去的后果是这份资料一直显示「下载后查看」，不影响文件本身。
func (s *Service) markPreview(id uint, state string, rel string) {
	err := s.db.Model(&model.Resource{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"preview_state": state,
			"preview_path":  rel,
		}).Error
	if err != nil {
		log.Printf("resource: 回写转换状态 %d 失败: %v", id, err)
	}
}

// backfillConversions 在启动后把历史资料里还没转的老格式补转一遍。
//
// 延迟十几秒再跑：让 API 先把监听、健康检查和第一批请求处理完，
// 避免服务刚起来就有一个几百 MB 的 soffice 抢内存。
func (s *Service) backfillConversions() {
	if s.convertBin == "" {
		return
	}
	time.Sleep(15 * time.Second)

	var rows []model.Resource
	// 条件是「还没转成」。把 pending 也算进来是有意的：
	// 进程在转换途中被杀（或者上一次因为路径 bug 卡住）会留下永远 pending 的行，
	// 只有重启时把它们重新捞出来，这些资料才不会一直停在「正在转换」。
	// 代价是每次重启都会重试一遍失败的文件，重试本身只花一次转换的时间，可以接受。
	err := s.db.
		Select("id", "ext", "size", "sha256", "storage_path", "preview_state").
		Where("deleted_at IS NULL").
		Where("ext IN ?", []string{".ppt", ".doc"}).
		Where("preview_state <> ?", previewReady).
		Find(&rows).Error
	if err != nil {
		log.Printf("resource: 补转查询失败: %v", err)
		return
	}
	for i := range rows {
		// 先落 pending 再入队：反过来的话，worker 可能在状态写进去之前就转完，
		// 随后又被覆盖成 pending，界面会一直转圈。
		s.markPreview(rows[i].ID, previewPending, "")
		if !s.enqueueConvert(rows[i]) {
			// 队列满了或文件超限。超限的标 failed，别让它一直挂在 pending。
			if rows[i].Size > s.convertMaxBytes {
				s.markPreview(rows[i].ID, previewFailed, "")
			}
			continue
		}
		// 每条之间留一点间隔，让 API 的请求有机会插进来。
		time.Sleep(500 * time.Millisecond)
	}
}

// hasEnoughMemory 读 /proc/meminfo 判断当前是否适合启动一次转换。
//
// 读不到就返回 true：这不是安全边界，只是一个避免把 MySQL 挤进 swap 的
// 软性阀门，判断不了的时候按「可以转」处理，由超时与进程组回收兜底。
func hasEnoughMemory() bool {
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return true
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(line, "MemAvailable:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return true
		}
		kb, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return true
		}
		return kb >= memFloorKB
	}
	return true
}
