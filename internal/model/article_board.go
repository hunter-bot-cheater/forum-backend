package model

import "time"

// ArticleBoard 记录「这篇文章引用了哪个资料板块」。
//
// 复合主键挡住重复引用（同一篇里把同一个板块选两次只留一行），
// 不需要额外的唯一索引。InnoDB 的主键前缀就是 article_id 的索引，
// 按文章查引用是天然覆盖的；board_id 上单独建索引，是为了将来能反查
// 「哪些文章引用了这个板块」（比如删板块前提示「有 3 篇文章在引用它」）。
//
// 不做外键：文章与板块都是软删，外键在这种删除语义下只会挡住清理任务。
// 引用是否还有效由查询时判断（boards.deleted_at IS NULL），
// 失效的引用在详情里直接不显示，而不是让整篇文章 500。
type ArticleBoard struct {
	ArticleID uint      `gorm:"primaryKey" json:"-"`
	BoardID   uint      `gorm:"primaryKey;index" json:"-"`
	CreatedAt time.Time `json:"-"`
}

// TableName 固定表名，与 testutil 的 testTables、迁移脚本里的名字对齐。
func (ArticleBoard) TableName() string {
	return "article_boards"
}

// BoardRef 是文章详情里的一条板块引用。
//
// 定义在 model 而不是 article 包，是因为它要随文章一起 marshal 进详情缓存
// （见 article.queryDetail）：缓存那一层只认识 model.Article。
// 同时 resource 包不需要为了「给文章提供板块信息」反过来 import article。
//
// 只带渲染一张卡片需要的三个字段：板块名、资料数、跳转用的 id。
// 板块说明与创建者在这里没有用，多带一份只会让缓存值变大。
type BoardRef struct {
	ID            uint   `json:"id"`
	Name          string `json:"name"`
	ResourceCount int64  `json:"resource_count"`
}
