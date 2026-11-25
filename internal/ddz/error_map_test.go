package ddz

import (
	"errors"
	"testing"

	"forum-backend/internal/ddz/engine"
	"forum-backend/internal/gamekit"
)

// TestErrorMapping 把每一类失败钉到它该给前端的码与文案。
//
// 这张表就是前端的分支清单：码变了前端要跟着改，文案变了只是提示不同，
// 所以两者都断言，免得改了文案却把「该重试」变成「该换牌」。
func TestErrorMapping(t *testing.T) {
	cases := []struct {
		err     error
		code    string
		message string
	}{
		{ErrNotSeated, CodeNotSeated, "你不在这一桌"},
		{ErrChatTooFast, CodeChatFast, "说话太快了，歇一下"},
		{ErrTableClosed, CodeTableGone, "牌桌已关闭"},
		{ErrNotWaiting, CodeWrongPhase, "现在不是准备阶段"},
		{ErrNotBidding, CodeWrongPhase, "现在不是叫地主阶段"},
		{ErrNotPlaying, CodeWrongPhase, "现在不是出牌阶段"},
		{ErrNotSettled, CodeWrongPhase, "这一局还没打完"},
		{ErrAlreadyStarted, CodeWrongPhase, "这局已经开始了"},
		{ErrTableFull, CodeWrongPhase, "这桌人满了"},
		{ErrSpectatorFull, CodeSpectatorFull, "观战的人也满了"},
		{engine.ErrNotYourTurn, CodeNotYourTurn, "还没轮到你"},
		{engine.ErrBadPattern, CodeBadCards, "这几张牌不成牌型"},
		{engine.ErrNotInHand, CodeBadCards, "这些牌不在你手里"},
		{engine.ErrEmptyPlay, CodeBadCards, "先选几张牌"},
		{engine.ErrTooSmall, CodeTooSmall, "压不过场上的牌"},
		{engine.ErrCannotPass, CodeCannotPass, "该你领出，不能过牌"},
		{engine.ErrBadBid, CodeBadBid, "只能叫 0 到 3 分"},
		{engine.ErrBidTooLow, CodeBadBid, "叫分要比现在的最高分大"},
		{engine.ErrHandOver, CodeWrongPhase, "操作没成功，再试一次"},
		{engine.ErrBiddingOver, CodeWrongPhase, "操作没成功，再试一次"},
		{errors.New("别的什么错"), gamekit.CodeInternal, "操作没成功，再试一次"},
	}

	for _, c := range cases {
		if got := codeOf(c.err); got != c.code {
			t.Fatalf("%v 应当映射成 %s，实际 %s", c.err, c.code, got)
		}
		if got := messageOf(c.err); got != c.message {
			t.Fatalf("%v 的文案应当是 %q，实际 %q", c.err, c.message, got)
		}
	}
}

// TestErrorMappingWrapped 包了一层的错误也要能认出来：
// 牌桌会把引擎错误原样往上带，中间可能再加一层上下文。
func TestErrorMappingWrapped(t *testing.T) {
	wrapped := errors.Join(ErrNotPlaying, errors.New("上下文"))
	if got := codeOf(wrapped); got != CodeWrongPhase {
		t.Fatalf("包了一层的错误应当仍能认出阶段错，实际 %s", got)
	}
}
