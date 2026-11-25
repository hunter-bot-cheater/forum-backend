package pool

import "forum-backend/internal/gamekit"

// 邀请登记表与房号生成搬到了 internal/gamekit（斗地主也要用同一份）。
//
// 这里只留类型别名与薄包装：pool 里几十处调用点（rest.go 的接受/拒绝/撤回、
// room.go 的建房、ws.go 的推送）都不用跟着改名，行为也完全一致。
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

// NewRoomCode 生成 6 位数字房号。
func NewRoomCode() (string, error) {
	return gamekit.NewRoomCode()
}
