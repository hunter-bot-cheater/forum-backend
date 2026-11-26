package engine

import (
	"math/rand"
	"testing"
)

// mustBidding 建一个叫地主状态机，建失败直接结束用例。
// 参数校验本身另有用例覆盖，这里只是省掉每处 if err。
func mustBidding(t *testing.T, seats, first int) *Bidding {
	t.Helper()
	b, err := NewBidding(seats, first)
	if err != nil {
		t.Fatalf("建叫地主状态机失败：%v", err)
	}
	return b
}

// TestNewBiddingRejectsBadArgs 钉住构造参数：人数超出 2~9、起始座位越界都要报错。
func TestNewBiddingRejectsBadArgs(t *testing.T) {
	cases := []struct {
		name  string
		seats int
		first int
	}{
		{name: "人太少", seats: 1, first: 0},
		{name: "人太多", seats: 10, first: 0},
		{name: "座位是负数", seats: 3, first: -1},
		{name: "座位超出人数", seats: 3, first: 3},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := NewBidding(c.seats, c.first); err == nil {
				t.Fatalf("%d 人、起始座位 %d 应当报错", c.seats, c.first)
			}
		})
	}
}

// TestBiddingThreePlayers 走一遍常规三人局：1 分、2 分、不叫，
// 最高分者坐庄，底分等于他叫的分。
func TestBiddingThreePlayers(t *testing.T) {
	b := mustBidding(t, 3, 0)

	if err := b.Bid(0, 1); err != nil {
		t.Fatalf("0 号位叫 1 分失败：%v", err)
	}
	if err := b.Bid(1, 2); err != nil {
		t.Fatalf("1 号位叫 2 分失败：%v", err)
	}
	// 第三人还没叫，此时不该结束。
	if b.Over() {
		t.Fatal("第三个人还没叫，阶段不该结束")
	}
	if err := b.Bid(2, 0); err != nil {
		t.Fatalf("2 号位不叫失败：%v", err)
	}

	if !b.Over() {
		t.Fatal("三人各叫一次后应当结束")
	}
	if b.Redeal() {
		t.Fatal("有人叫过分，不该流局")
	}
	seat, base, ok := b.Landlord()
	if !ok {
		t.Fatal("应当定出地主")
	}
	if seat != 1 || base != 2 {
		t.Fatalf("地主应当是 1 号位、底分 2，实际 %d 号位、底分 %d", seat, base)
	}

	view := b.Snapshot()
	want := []int{1, 2, 0}
	for i := range want {
		if view.Bids[i] != want[i] {
			t.Fatalf("叫分快照应当是 %v，实际 %v", want, view.Bids)
		}
	}
}

// TestBiddingMaxBidEndsImmediately 叫到顶分立刻坐庄，后面的人没机会，
// 他们的叫分保持 -1（前端据此显示「未叫」而不是「不叫」）。
func TestBiddingMaxBidEndsImmediately(t *testing.T) {
	b := mustBidding(t, 3, 1)

	if err := b.Bid(1, MaxBid); err != nil {
		t.Fatalf("1 号位叫 3 分失败：%v", err)
	}
	if !b.Over() {
		t.Fatal("叫到 3 分应当立刻结束")
	}
	seat, base, ok := b.Landlord()
	if !ok || seat != 1 || base != MaxBid {
		t.Fatalf("地主应当是 1 号位、底分 3，实际 %d 号位、底分 %d、ok=%v", seat, base, ok)
	}
	view := b.Snapshot()
	if view.Bids[0] != -1 || view.Bids[2] != -1 {
		t.Fatalf("没轮到的人应当是 -1，实际 %v", view.Bids)
	}
}

// TestBiddingAllPassRedeals 三家都不叫就是流局，Landlord 给不出人。
func TestBiddingAllPassRedeals(t *testing.T) {
	b := mustBidding(t, 3, 2)

	for _, seat := range []int{2, 0, 1} {
		if err := b.Bid(seat, 0); err != nil {
			t.Fatalf("%d 号位不叫失败：%v", seat, err)
		}
	}
	if !b.Over() {
		t.Fatal("三家都不叫应当结束")
	}
	if !b.Redeal() {
		t.Fatal("三家都不叫应当流局")
	}
	if _, _, ok := b.Landlord(); ok {
		t.Fatal("流局时不该有地主")
	}
}

// TestBiddingTwoPlayersAllPassFallsBack 两人局都不叫时不流局：第一家被算成地主。
//
// 单挑只有两个人，重发一轮大概率还是没人叫，会一直空转；通行的二人斗地主
// 规则就是「都不叫则由第一家做地主」。
func TestBiddingTwoPlayersAllPassFallsBack(t *testing.T) {
	b := mustBidding(t, 2, 1)

	for _, seat := range []int{1, 0} {
		if err := b.Bid(seat, 0); err != nil {
			t.Fatalf("%d 号位不叫失败：%v", seat, err)
		}
	}
	if !b.Over() {
		t.Fatal("两家都不叫也应当结束")
	}
	if b.Redeal() {
		t.Fatal("两人局不该流局")
	}
	seat, base, ok := b.Landlord()
	if !ok {
		t.Fatal("两人局都要有人坐庄")
	}
	if seat != 1 {
		t.Fatalf("应当由第一家（1 号位）坐庄，实际 %d 号位", seat)
	}
	if base != 1 {
		t.Fatalf("保底底分应当是 1，实际 %d", base)
	}
	// 快照也要自洽：第一家的叫分记成 1，否则界面上会出现「没人叫分却有地主」。
	if got := b.Snapshot().Bids[1]; got != 1 {
		t.Fatalf("坐庄那家的叫分应当记成 1，实际 %d", got)
	}
}

// TestBiddingRejectsInvalidBids 分值范围与「必须加价」：等分、降分、超出上限、
// 负数都要拒绝，且拒绝之后状态机还在原座位等人叫。
func TestBiddingRejectsInvalidBids(t *testing.T) {
	cases := []struct {
		name  string
		score int
	}{
		{name: "等分", score: 2},
		{name: "降分", score: 1},
		{name: "超过上限", score: MaxBid + 1},
		{name: "负数", score: -1},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// 每个子用例各建一个状态机：共用的话，前一个子用例万一没被拒，
			// 会顺手把轮次推到下一个人，后面的断言就变成在测另一件事。
			b := mustBidding(t, 3, 0)
			if err := b.Bid(0, 2); err != nil {
				t.Fatalf("0 号位叫 2 分失败：%v", err)
			}

			if err := b.Bid(1, c.score); err == nil {
				t.Fatalf("叫 %d 分应当被拒绝", c.score)
			}
			// 非法调用不能把轮次推走，1 号位还得原地等着。
			if got := b.Snapshot().Current; got != 1 {
				t.Fatalf("非法叫分后仍该轮到 1 号位，实际 %d", got)
			}
		})
	}
}

// TestBiddingRejectsOutOfTurnAndAfterOver 没轮到的人不能叫；阶段结束后谁也不能叫。
func TestBiddingRejectsOutOfTurnAndAfterOver(t *testing.T) {
	b := mustBidding(t, 3, 0)
	if err := b.Bid(2, 1); err == nil {
		t.Fatal("0 号位先叫的时候 2 号位不能叫")
	}

	if err := b.Bid(0, MaxBid); err != nil {
		t.Fatalf("0 号位叫 3 分失败：%v", err)
	}
	if err := b.Bid(1, 1); err == nil {
		t.Fatal("叫地主结束后不该还能叫")
	}
}

// TestBiddingTwoPlayers 两人局（线上是 AI 补位前的形态）也要能走完一轮，
// 起始座位不是 0 时轮转要绕回开头。
func TestBiddingTwoPlayers(t *testing.T) {
	b := mustBidding(t, 2, 1)

	if err := b.Bid(1, 1); err != nil {
		t.Fatalf("1 号位叫 1 分失败：%v", err)
	}
	if got := b.Snapshot().Current; got != 0 {
		t.Fatalf("两人局叫完 1 号位应当绕回 0 号位，实际 %d", got)
	}
	if err := b.Bid(0, 2); err != nil {
		t.Fatalf("0 号位叫 2 分失败：%v", err)
	}
	seat, base, ok := b.Landlord()
	if !ok || seat != 0 || base != 2 {
		t.Fatalf("地主应当是 0 号位、底分 2，实际 %d 号位、底分 %d、ok=%v", seat, base, ok)
	}
}

// TestBiddingSnapshotIsCopy 快照里的 Bids 必须是拷贝：
// 上层广播完还要继续用自己那份，不能因为外部改数组而串味。
func TestBiddingSnapshotIsCopy(t *testing.T) {
	b := mustBidding(t, 3, 0)
	if err := b.Bid(0, 1); err != nil {
		t.Fatalf("0 号位叫 1 分失败：%v", err)
	}

	view := b.Snapshot()
	view.Bids[0] = 99
	if got := b.Snapshot().Bids[0]; got != 1 {
		t.Fatalf("改快照不该影响状态机，实际叫分变成 %d", got)
	}
}

// TestTakeBottomMergesIntoSortedHand 底牌并进地主手里，整手牌仍是升序。
// 用固定牌面而不是随机发牌，断言才能写死。
func TestTakeBottomMergesIntoSortedHand(t *testing.T) {
	hand := []Card{
		NewCard(3, SuitSpade),
		NewCard(13, SuitHeart),
		NewCard(15, SuitJoker),
	}
	bottom := []Card{
		NewCard(1, SuitClub),
		NewCard(7, SuitDiamond),
	}

	merged := TakeBottom(hand, bottom)
	if len(merged) != 5 {
		t.Fatalf("并完底牌应当 5 张，实际 %d 张", len(merged))
	}
	// 升序：3(Value 1) < 7(5) < K(11) < A(12) < 大王(15)。
	want := []int{3, 7, 13, 1, 15}
	for i, rank := range want {
		if merged[i].Rank != rank {
			t.Fatalf("第 %d 张应当是 %s，实际 %s", i, RankName(rank), RankName(merged[i].Rank))
		}
	}
	// 原手牌不能被改：调用方还要拿它算「发牌后」的快照。
	if len(hand) != 3 {
		t.Fatalf("原手牌不该被追加，实际 %d 张", len(hand))
	}
}

// TestBiddingCoversDealtHands 把发牌与叫地主串起来跑一遍：
// 三人局任意叫法都要么定出地主、要么流局，不会卡在中间。
func TestBiddingCoversDealtHands(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	hands, bottom, err := Distribute(3, rng)
	if err != nil {
		t.Fatalf("发牌失败：%v", err)
	}

	b := mustBidding(t, 3, 0)
	// 0 号位叫 1，1 号位不叫，2 号位叫 2 —— 转一圈必然结束。
	if err := b.Bid(0, 1); err != nil {
		t.Fatalf("0 号位叫 1 分失败：%v", err)
	}
	if err := b.Bid(1, 0); err != nil {
		t.Fatalf("1 号位不叫失败：%v", err)
	}
	if err := b.Bid(2, 2); err != nil {
		t.Fatalf("2 号位叫 2 分失败：%v", err)
	}

	seat, _, ok := b.Landlord()
	if !ok || seat != 2 {
		t.Fatalf("地主应当是 2 号位，实际 %d、ok=%v", seat, ok)
	}
	// 地主 17 张 + 底牌 3 张 = 20 张。
	got := TakeBottom(hands[seat], bottom)
	if len(got) != 20 {
		t.Fatalf("地主并完底牌应当 20 张，实际 %d 张", len(got))
	}
}
