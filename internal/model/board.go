package model

import (
	"time"

	"gorm.io/gorm"
)

// Board 是一个资料板块，比如「软件安全」「算法竞赛」。
//
// 板块本身只回答三件事：叫什么、谁开的、里面有多少条资料。
// 谁能看、谁能传由业务层统一规定（当前规则是所有人可看、登录后可传），
// 所以这里没有权限字段：一个还没做成员体系的系统留一个谁都读不懂的
// visibility 列，只会在每次查库时多一个「这个值到底影响什么」的疑问。
type Board struct {
	ID     uint `gorm:"primaryKey" json:"id"`
	UserID uint `gorm:"index;not null" json:"user_id"`
	// User 只在需要展示创建者时通过 Preload 填进来，平时是零值。
	User User `gorm:"foreignKey:UserID" json:"-"`

	Name string `gorm:"size:64;not null" json:"name"`
	// Description 是一句话说明，列表里最多展示两行。
	Description string `gorm:"size:300;not null;default:''" json:"description"`

	// ResourceCount 不落列，列表查询时用相关子查询算出来。
	// gorm:"->" 让 GORM 跳过写入与建列，语义与 Article.Excerpt 一致。
	ResourceCount int64 `gorm:"->" json:"resource_count"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}
