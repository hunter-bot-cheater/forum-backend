// Command storage-gc 对账「磁盘上的上传文件」与「数据库里的引用」。
//
// 两类文件、两条判定：
//
//	storage/  资料原文件 + 转换产物，引用是 resources.storage_path 与 resources.preview_path
//	uploads/  头像，唯一引用是 users.avatar_url（去掉 /uploads/ 前缀后的相对路径）
//
// storage 根下有两类文件：按日期分片的原件（2026/12/xxx.ppt）和 derived/ 下的
// 转换产物（derived/xxx.pdf）。两者都要算进引用集，漏掉后者会让每一次 -delete
// 都把全部预览文件删光。
//
// 判定结果有三种：
//
//	orphan   磁盘上有、库里没有任何行引用 → 可回收
//	missing  库里有、磁盘上没有        → 下载会 404，必须人来看
//	temp     .upload-* 临时文件、.convert-* 临时目录且超过时效 → 上次进程被杀留下的半成品，可回收
//
// 默认只读不改，加 -delete 才真的删。删除有两道保险：
//
//  1. 只删修改时间超过 -age（默认 1 小时）的文件——刚上传、事务还没提交的
//     那几秒，不该被误判成孤儿；
//  2. 孤儿占比超过一半时拒绝删除，除非再给 -force。连错库（把生产库指成
//     forum_test）的后果是「所有文件都没人引用」，没有这道闸就会真的清空磁盘。
//
// 退出码：
//
//	0  干净（或在 -delete 之后已收敛）
//	1  发现孤儿 / 缺失 / 残留临时文件
//	2  运行失败（配置、连库、遍历出错）
//
// 与 cmd/reconcile 一样，报告 JSON 占住 stdout，日志走 stderr。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"forum-backend/internal/config"
)

func main() {
	os.Exit(run())
}

// item 是一个待回收的文件。Size 用来在报告里说清「删掉能省多少」。
type item struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// domainReport 是一类存储的账。
type domainReport struct {
	Root         string   `json:"root"`
	Files        int      `json:"files"`
	Bytes        int64    `json:"bytes"`
	Orphans      []item   `json:"orphans"`
	Missing      []string `json:"missing"`
	Temp         []item   `json:"temp"`
	Unreferenced int      `json:"unreferenced"`
}

type report struct {
	Age        string       `json:"age"`
	Deleted    bool         `json:"deleted"`
	Refused    string       `json:"refused,omitempty"`
	Resources  domainReport `json:"resources"`
	Avatars    domainReport `json:"avatars"`
	Problems   int          `json:"problems"`
	ReclaimedB int64        `json:"reclaimed_bytes"`
}

func run() int {
	deleteFiles := flag.Bool("delete", false, "真正删除判定为孤儿的文件。默认只报告")
	force := flag.Bool("force", false, "孤儿占比过高时仍然删除（只在你确认库没连错时用）")
	age := flag.Duration("age", time.Hour, "只处理修改时间早于此时长的文件，避免误删正在写入的上传")
	pretty := flag.Bool("pretty", false, "输出带缩进的 JSON")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		slog.Error("加载配置失败", "error", err)
		return 2
	}
	db, err := config.InitDB(&cfg.MySQL)
	if err != nil {
		slog.Error("连接数据库失败", "error", err)
		return 2
	}
	sqlDB, err := db.DB()
	if err == nil {
		defer sqlDB.Close()
	}
	// 连的是哪个库、扫的是哪个目录，必须先说不来：删错东西之后再看日志就晚了。
	slog.Info("开始对账", "db", cfg.MySQL.DBName, "resources", cfg.Resource.Dir, "avatars", cfg.Upload.Dir)

	// 引用集一次读全：几千条资料、几万个用户也就几百 KB 内存，
	// 比在遍历每个文件时回库查一次快几个数量级。
	resourceRefs := map[string]struct{}{}
	var paths []string
	if err := db.Raw("SELECT storage_path FROM resources WHERE deleted_at IS NULL").Scan(&paths).Error; err != nil {
		slog.Error("读取资料引用失败", "error", err)
		return 2
	}
	for _, p := range paths {
		resourceRefs[filepath.ToSlash(p)] = struct{}{}
	}

	// 转换产物（老格式转出来的 PDF）同样在 storage 根下，也必须进引用集。
	// 漏掉这一段的后果很具体：每跑一次 -delete，所有预览文件都被当孤儿删光。
	var previewPaths []string
	if err := db.Raw("SELECT preview_path FROM resources WHERE deleted_at IS NULL AND preview_path <> ''").Scan(&previewPaths).Error; err != nil {
		slog.Error("读取转换产物引用失败", "error", err)
		return 2
	}
	for _, p := range previewPaths {
		resourceRefs[filepath.ToSlash(p)] = struct{}{}
	}

	avatarRefs := map[string]struct{}{}
	var urls []string
	if err := db.Raw("SELECT avatar_url FROM users WHERE avatar_url <> ''").Scan(&urls).Error; err != nil {
		slog.Error("读取头像引用失败", "error", err)
		return 2
	}
	prefix := strings.TrimSuffix(cfg.Upload.URLPrefix, "/") + "/"
	for _, u := range urls {
		// 只认真实落在本机上传目录里的地址：换过域名或走过 CDN 的老地址
		// 不该被当成「磁盘上应该有这个文件」的依据。
		if rel, ok := strings.CutPrefix(u, prefix); ok {
			avatarRefs[filepath.ToSlash(rel)] = struct{}{}
		}
	}

	rep := report{Age: age.String(), Deleted: *deleteFiles}
	rep.Resources = scan(cfg.Resource.Dir, resourceRefs, *age, false)
	rep.Avatars = scan(cfg.Upload.Dir, avatarRefs, *age, false)
	rep.Problems = countProblems(rep)
	// 先记下「删掉能省多少」，删除后重扫的账里就没有这部分了。
	rep.ReclaimedB = reclaimable(rep.Resources) + reclaimable(rep.Avatars)

	if *deleteFiles {
		ratio := orphanRatio(rep)
		if ratio > 0.5 && !*force {
			rep.Refused = fmt.Sprintf("孤儿占比 %.0f%%，超过一半，已拒绝删除；确认库与目录配对无误后加 -force", ratio*100)
			slog.Warn("拒绝删除", "reason", rep.Refused)
		} else {
			rep.Resources = scan(cfg.Resource.Dir, resourceRefs, *age, true)
			rep.Avatars = scan(cfg.Upload.Dir, avatarRefs, *age, true)
			// 删完再扫一遍：剩下的问题只可能是 missing（文件本来就不在，删不掉）。
			rep.Resources = scan(cfg.Resource.Dir, resourceRefs, *age, false)
			rep.Avatars = scan(cfg.Upload.Dir, avatarRefs, *age, false)
			rep.Problems = len(rep.Resources.Missing) + len(rep.Avatars.Missing)
		}
	}

	out, err := marshal(rep, *pretty)
	if err != nil {
		slog.Error("序列化报告失败", "error", err)
		return 2
	}
	fmt.Println(string(out))

	if rep.Problems > 0 || rep.Refused != "" {
		return 1
	}
	return 0
}

// scan 遍历一个存储根目录，把文件分成「有人引用」「没人引用」「残留临时文件」。
//
// remove 为 true 时顺手删除孤儿与过期临时文件。
func scan(root string, refs map[string]struct{}, age time.Duration, remove bool) domainReport {
	rep := domainReport{Root: root, Orphans: []item{}, Missing: []string{}, Temp: []item{}}
	if strings.TrimSpace(root) == "" {
		return rep
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		rep.Missing = append(rep.Missing, "根目录无法解析: "+root)
		return rep
	}
	info, err := os.Stat(absRoot)
	if err != nil || !info.IsDir() {
		// 目录还不存在是正常状态（新部署、还没人上传过），不算问题。
		return rep
	}

	cutoff := time.Now().Add(-age)
	_ = filepath.WalkDir(absRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			// 单个文件读不到就跳过，不中断整次对账。
			slog.Warn("跳过不可读条目", "path", p, "error", walkErr)
			return nil
		}
		rel, err := filepath.Rel(absRoot, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)

		if d.IsDir() {
			// 转换过程的临时工作目录（.convert-xxx，里面有 LibreOffice 的
			// 用户配置和半成品 PDF）。正常路径由 defer RemoveAll 清掉，
			// 只有进程被强杀时才会留下，所以按修改时间整棵子树回收。
			if strings.HasPrefix(d.Name(), ".convert-") {
				if info, err := d.Info(); err == nil && info.ModTime().Before(cutoff) {
					rep.Temp = append(rep.Temp, item{Path: rel + "/", Size: dirSize(p)})
					if remove {
						if err := os.RemoveAll(p); err != nil {
							slog.Warn("删除转换临时目录失败", "path", rel, "error", err)
						}
					}
				}
				// 子树已经整体处理过，不再往里走，
				// 否则里面每个文件都会被单独报一次「孤儿」。
				return fs.SkipDir
			}
			return nil
		}
		// 符号链接不跟：它可能指向根目录之外，删它等于删别处的文件。
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		rep.Files++
		rep.Bytes += fi.Size()

		// 半成品：写入过程中被 kill 留下的 .upload-xxxx，内容不完整，永远用不到。
		if strings.HasPrefix(filepath.Base(rel), ".upload-") {
			if fi.ModTime().Before(cutoff) {
				rep.Temp = append(rep.Temp, item{Path: rel, Size: fi.Size()})
				if remove {
					if err := os.Remove(p); err != nil {
						slog.Warn("删除临时文件失败", "path", rel, "error", err)
					}
				}
			}
			return nil
		}

		if _, ok := refs[rel]; ok {
			return nil
		}
		rep.Unreferenced++
		// 没有行引用它。刚传上来的文件可能还没提交事务，按修改时间留一段观察期。
		if !fi.ModTime().Before(cutoff) {
			return nil
		}
		rep.Orphans = append(rep.Orphans, item{Path: rel, Size: fi.Size()})
		if remove {
			if err := os.Remove(p); err != nil {
				slog.Warn("删除孤儿文件失败", "path", rel, "error", err)
			}
		}
		return nil
	})

	// 反向：库里有、磁盘上没有。只对「本次扫描的根」负责，
	// 调用方传进来的 refs 已经属于这个域。
	for rel := range refs {
		if _, err := os.Stat(filepath.Join(absRoot, filepath.FromSlash(rel))); err != nil {
			rep.Missing = append(rep.Missing, rel)
		}
	}
	sort.Strings(rep.Missing)
	sort.Slice(rep.Orphans, func(i, j int) bool { return rep.Orphans[i].Path < rep.Orphans[j].Path })
	return rep
}

// dirSize 算一棵子树的总字节数，只用于报告里「删掉能省多少」。
// 读不到的条目按 0 计，不中断统计。
func dirSize(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func countProblems(r report) int {
	return len(r.Resources.Orphans) + len(r.Resources.Missing) + len(r.Resources.Temp) +
		len(r.Avatars.Orphans) + len(r.Avatars.Missing) + len(r.Avatars.Temp)
}

// reclaimable 是这一域里「删了能省多少字节」：孤儿 + 过期临时文件。
func reclaimable(d domainReport) int64 {
	var n int64
	for _, it := range d.Orphans {
		n += it.Size
	}
	for _, it := range d.Temp {
		n += it.Size
	}
	return n
}

// orphanRatio 是「没引用的文件 / 扫到的文件」。
// 它只用来做删除前的安全检查：正常运营时这个比例接近 0，
// 突然接近 100% 基本只有一个原因——连错库了。
func orphanRatio(r report) float64 {
	files := r.Resources.Files + r.Avatars.Files
	if files == 0 {
		return 0
	}
	orphans := len(r.Resources.Orphans) + len(r.Avatars.Orphans)
	return float64(orphans) / float64(files)
}

func marshal(r report, pretty bool) ([]byte, error) {
	if pretty {
		return json.MarshalIndent(r, "", "  ")
	}
	return json.Marshal(r)
}
