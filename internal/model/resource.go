package model

import (
	"time"

	"gorm.io/gorm"
)

// Resource 是一条资料，对应一块板块里的一份文件。
//
// 一条资料只挂一个文件：课件、试卷、截图本来就是一次传一个，
// 允许一条挂多个文件会立刻带来「下载哪一个」「删掉其中一个算不算删这条」的问题，
// 而这些问题对使用者没有任何价值。
type Resource struct {
	ID uint `gorm:"primaryKey" json:"id"`
	// 索引按真实查询排布，不做「每个外键来一条单列索引」的默认写法：
	//
	//   idx_res_board  (board_id, deleted_at)  → 板块内列表
	//        WHERE board_id=? AND deleted_at IS NULL ORDER BY id DESC
	//        InnoDB 的二级索引末尾隐含主键，等价于 (board_id, deleted_at, id)，
	//        倒序扫描天然有序，不用再 filesort 一次。
	//   idx_res_owner  (user_id, size) → 配额统计
	//        SELECT SUM(size) WHERE user_id=? AND deleted_at IS NULL
	//        条数少（每人几十份），deleted_at 回表判断即可；不再加第三列，
	//        因为这条索引同时被外键 fk_resources_user 依赖，改结构要先拆外键。
	//   idx_res_latest (deleted_at) → 全站最新
	//        WHERE deleted_at IS NULL ORDER BY id DESC，同样靠隐含主键排序。
	BoardID uint `gorm:"index:idx_res_board,priority:1;not null" json:"board_id"`
	UserID  uint `gorm:"index:idx_res_owner,priority:1;not null" json:"user_id"`
	// User 是上传者，查询时按需 Preload，只取展示需要的几列。
	User User `gorm:"foreignKey:UserID" json:"-"`

	Title       string `gorm:"size:120;not null" json:"title"`
	Description string `gorm:"size:500;not null;default:''" json:"description"`

	// Filename 是用户上传时的原始文件名，下载时原样还给对方。
	// 它不参与磁盘路径：路径只由内容哈希决定，避免同名覆盖与路径穿越。
	Filename string `gorm:"size:200;not null" json:"filename"`
	// Ext 是规范化后的扩展名，含点，全小写。下载时按它决定 Content-Type。
	Ext  string `gorm:"size:16;not null" json:"ext"`
	Mime string `gorm:"size:120;not null" json:"mime"`
	// Size 进 idx_res_owner 的第三列，让配额 SUM 走覆盖索引。
	Size int64 `gorm:"index:idx_res_owner,priority:3;not null" json:"size"`
	// SHA256 是完整内容哈希，用来去重与统计配额；磁盘文件名只取前 16 位。
	// 含义是「按内容反查是哪条资料」，所以要单独一条索引。
	SHA256 string `gorm:"size:64;not null;index" json:"-"`
	// StoragePath 是相对资源根目录的路径，形如 2026/12/ab12cd34.pdf。
	// 用相对路径而不是绝对路径：换一台机器、换挂载点时，库里的数据不用改。
	StoragePath string `gorm:"size:255;not null" json:"-"`

	// PreviewPath 是转换产物的相对路径，形如 derived/ab12cd34ef56.pdf。
	// 只有 .ppt / .doc 需要转换时才有值。产物和原件分开存：
	// 下载永远给原件，页内预览读这一份，原件一个字节都不动。
	PreviewPath string `gorm:"size:255;not null;default:''" json:"-"`
	// PreviewState 是转换进度，取值 pending / ready / failed，空表示不需要转换。
	// 单独一列而不是从 PreviewPath 反推：前端要区分「还在转」和「转不了」，
	// 前者会等一会儿再刷，后者直接提示下载。
	PreviewState string `gorm:"size:16;not null;default:''" json:"-"`

	DownloadCount int64 `gorm:"not null;default:0" json:"download_count"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// DeletedAt 是 idx_res_board 的第二列、idx_res_latest 的第一列。
	// 不塞进 idx_res_owner：那条索引被外键 fk_resources_user 占着，
	// 改它的列顺序要先拆外键，代价远大于收益——配额查询每人只有几十行，
	// 回表读一次 deleted_at 比维护一条三列索引便宜。
	DeletedAt gorm.DeletedAt `gorm:"index:idx_res_board,priority:2;index:idx_res_latest,priority:1" json:"-"`
}
