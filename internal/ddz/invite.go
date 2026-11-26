package ddz

import "forum-backend/internal/gamekit"

// 邀请登记表与台球共用 gamekit 那一份实现。
//
// 两边的规则完全一样：一个人同时只能挂一条待接受邀请、互相邀请要拦下来、
// 一分钟过期、过期后点开只会看到「已失效」。没有理由各写一遍，所以这里
// 只留类型别名与状态常量——调用点读起来仍然是 ddz.Invite。
type Invite = gamekit.Invite
type Invites = gamekit.Invites

// 邀请的四种状态。
const (
	InvitePending  = gamekit.InvitePending
	InviteAccepted = gamekit.InviteAccepted
	InviteDeclined = gamekit.InviteDeclined
	InviteExpired  = gamekit.InviteExpired

	// InviteTTL 是邀请的有效期。
	InviteTTL = gamekit.InviteTTL
)

// 邀请相关的业务错误。
var (
	ErrInviteBusy   = gamekit.ErrInviteBusy
	ErrInviteMutual = gamekit.ErrInviteMutual
	ErrInviteGone   = gamekit.ErrInviteGone
)

// NewInvites 由装配层调用。
func NewInvites() *Invites {
	return gamekit.NewInvites()
}
