// Package model 定义 GORM 数据模型。
package model

import "time"

// Announcement 是站内公告。整张表只有一行（id = 1）。
//
// 做成「单行表」而不是「公告列表」：这里要的不是可翻的历史，
// 而是「现在挂出来的那份说明」。多行之后每次读都得挑最新一条，
// 还得处理「两条都标了 published」这种非法状态。
//
// Published 单独一列而不是靠删除表达下线：
// 管理员写了一半想先存着，过两天再发，中间这段时间内容必须留在库里，
// 但不该出现在游客面前。删掉再重写会让「草稿」变成一次丢失。
type Announcement struct {
	ID uint `gorm:"primaryKey" json:"id"`
	// Title 是弹窗标题，也用作顶栏图标上的悬停提示。
	Title string `gorm:"size:120;not null" json:"title"`
	// Content 是纯文本正文，前端 pre-wrap 保留换行。
	// 不做富文本：公告由管理员写，但富文本要配一套消毒规则，
	// 而这里真正需要的只是分行与缩进。
	Content string `gorm:"type:text;not null" json:"content"`
	// Published 为 true 时游客与登录用户都能看到。
	Published bool `gorm:"not null;default:false" json:"published"`
	// UpdatedBy 记录最后一次保存的人，出问题时能对上是谁改的。
	// 不建外键：管理员账号被删之后公告还得留着。
	UpdatedBy uint      `gorm:"not null;default:0" json:"-"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName 固定表名，避免 GORM 复数化成 announcements 之外的东西，
// 也让 testutil 的 testTables 与迁移脚本里的名字一一对应。
func (Announcement) TableName() string {
	return "announcements"
}
