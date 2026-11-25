package engine

import "errors"

// 规则层的哨兵错误。
//
// 上层（服务端 handler、前端错误码）需要分清「没轮到你」和「牌型不对」，
// 再决定提示什么；只比字符串的话，改一句文案就会把所有分支打断。
// 具体错误仍然带上现场信息（谁轮到谁、几号位手里没这张牌），
// 用 %w 包一层，日志里能直接看到。
var (
	// ErrNotYourTurn 表示还没轮到这个人。
	ErrNotYourTurn = errors.New("engine: 还没轮到你")
	// ErrHandOver 表示这一局已经结束。
	ErrHandOver = errors.New("engine: 这局已经结束")
	// ErrEmptyPlay 表示出牌为空。
	ErrEmptyPlay = errors.New("engine: 没有选牌")
	// ErrNotInHand 表示选的牌不在手里。
	ErrNotInHand = errors.New("engine: 牌不在手里")
	// ErrBadPattern 表示这几张牌不构成合法牌型。
	ErrBadPattern = errors.New("engine: 牌型不合法")
	// ErrTooSmall 表示压不过场上那手牌。
	ErrTooSmall = errors.New("engine: 压不过场上的牌")
	// ErrCannotPass 表示该他领出，不能过牌。
	ErrCannotPass = errors.New("engine: 领出不能过牌")
	// ErrBiddingOver 表示叫地主已经结束。
	ErrBiddingOver = errors.New("engine: 叫地主已结束")
	// ErrBadBid 表示叫分不在 0~3 之间。
	ErrBadBid = errors.New("engine: 叫分超出范围")
	// ErrBidTooLow 表示叫分不高于当前最高分。
	ErrBidTooLow = errors.New("engine: 叫分不够高")
)
