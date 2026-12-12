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
	ID      uint `gorm:"primaryKey" json:"id"`
	BoardID uint `gorm:"index;not null" json:"board_id"`
	UserID  uint `gorm:"index;not null" json:"user_id"`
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
	Size int64  `gorm:"not null" json:"size"`
	// SHA256 是完整内容哈希，用来去重与统计配额；磁盘文件名只取前 16 位。
	SHA256 string `gorm:"size:64;not null;index" json:"-"`
	// StoragePath 是相对资源根目录的路径，形如 2026/12/ab12cd34.pdf。
	// 用相对路径而不是绝对路径：换一台机器、换挂载点时，库里的数据不用改。
	StoragePath string `gorm:"size:255;not null" json:"-"`

	DownloadCount int64 `gorm:"not null;default:0" json:"download_count"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}
