package engine

import "testing"

// mustPlay 出一手牌，失败直接结束用例。
func mustPlay(t *testing.T, trick *Trick, seat int, cards ...Card) {
	t.Helper()
	if err := trick.Play(seat, cards); err != nil {
		t.Fatalf("%d 号位出牌失败：%v", seat, err)
	}
}

// mustPass 过牌，失败直接结束用例。
func mustPass(t *testing.T, trick *Trick, seat int) {
	t.Helper()
	if err := trick.Pass(seat); err != nil {
		t.Fatalf("%d 号位过牌失败：%v", seat, err)
	}
}

// mustSettle 结账，失败直接结束用例。
func mustSettle(t *testing.T, trick *Trick, landlord, base int) *Settlement {
	t.Helper()
	settlement, err := Settle(trick, landlord, base)
	if err != nil {
		t.Fatalf("结算失败：%v", err)
	}
	return settlement
}

// assertChanges 逐家核对得失，并顺带检查各家加起来是 0。
// 这一步是结算的硬约束：有人赢多少就有人输多少，数额对不上说明份数算错了。
func assertChanges(t *testing.T, settlement *Settlement, want []int) {
	t.Helper()
	if len(settlement.Changes) != len(want) {
		t.Fatalf("应当有 %d 家的得失，实际 %d 家", len(want), len(settlement.Changes))
	}
	sum := 0
	for seat := range want {
		if settlement.Changes[seat] != want[seat] {
			t.Fatalf("第 %d 家应当 %d，实际 %d（全部 %v）", seat, want[seat], settlement.Changes[seat], settlement.Changes)
		}
		sum += settlement.Changes[seat]
	}
	if sum != 0 {
		t.Fatalf("各家得失必须互相抵消，实际总和 %d（%v）", sum, settlement.Changes)
	}
}

// fourOfAKind 造四张同点数的牌，当作炸弹用。
func fourOfAKind(rank int) []Card {
	return []Card{
		NewCard(rank, SuitSpade),
		NewCard(rank, SuitHeart),
		NewCard(rank, SuitClub),
		NewCard(rank, SuitDiamond),
	}
}

// TestSettleLandlordWinsNormally 地主赢，农民出过一手所以没有春天：
// 地主按两个农民收两份，农民各输一份。
func TestSettleLandlordWinsNormally(t *testing.T) {
	trick := mustTrick(t, [][]Card{
		{spade(3), spade(4), spade(9)},
		{spade(5), spade(6)},
		{spade(7), spade(8)},
	}, 0)

	mustPlay(t, trick, 0, spade(3))
	mustPlay(t, trick, 1, spade(5))
	mustPass(t, trick, 2)
	mustPlay(t, trick, 0, spade(9))
	mustPass(t, trick, 1)
	mustPass(t, trick, 2)
	mustPlay(t, trick, 0, spade(4))

	settlement := mustSettle(t, trick, 0, 3)
	if !settlement.LandlordWin {
		t.Fatal("地主出完手牌，应当判地主赢")
	}
	if settlement.Spring || settlement.AntiSpring {
		t.Fatalf("农民出过牌，不该判春天（spring=%v anti=%v）", settlement.Spring, settlement.AntiSpring)
	}
	if settlement.Multiplier != 1 || settlement.Unit != 3 {
		t.Fatalf("无炸弹无春天时倍数应当是 1、单份 3，实际 %d、%d", settlement.Multiplier, settlement.Unit)
	}
	assertChanges(t, settlement, []int{6, -3, -3})
}

// TestSettleSpring 两家农民一手都没出，地主赢就是春天，倍数翻倍。
func TestSettleSpring(t *testing.T) {
	trick := mustTrick(t, [][]Card{
		{spade(3), spade(4)},
		{spade(5), spade(6)},
		{spade(7), spade(8)},
	}, 0)

	mustPlay(t, trick, 0, spade(3))
	mustPass(t, trick, 1)
	mustPass(t, trick, 2)
	mustPlay(t, trick, 0, spade(4))

	settlement := mustSettle(t, trick, 0, 1)
	if !settlement.Spring || settlement.AntiSpring {
		t.Fatalf("两农民都没出牌，应当只判春天（spring=%v anti=%v）", settlement.Spring, settlement.AntiSpring)
	}
	if settlement.Multiplier != 2 || settlement.Unit != 2 {
		t.Fatalf("春天倍数应当是 2、单份 2，实际 %d、%d", settlement.Multiplier, settlement.Unit)
	}
	assertChanges(t, settlement, []int{4, -2, -2})
}

// TestSettleBombAndSpringStack 王炸算一个炸弹，再叠春天就是 4 倍。
func TestSettleBombAndSpringStack(t *testing.T) {
	smallJoker := NewCard(14, SuitJoker)
	bigJoker := NewCard(15, SuitJoker)
	trick := mustTrick(t, [][]Card{
		{smallJoker, bigJoker, spade(3)},
		{spade(4), spade(5)},
		{spade(6), spade(7)},
	}, 0)

	mustPlay(t, trick, 0, smallJoker, bigJoker)
	mustPass(t, trick, 1)
	mustPass(t, trick, 2)
	mustPlay(t, trick, 0, spade(3))

	settlement := mustSettle(t, trick, 0, 2)
	if settlement.Bombs != 1 {
		t.Fatalf("王炸应当记一个炸弹，实际 %d", settlement.Bombs)
	}
	if settlement.Multiplier != 4 || settlement.Unit != 8 {
		t.Fatalf("一个炸弹叠春天应当是 4 倍、单份 8，实际 %d、%d", settlement.Multiplier, settlement.Unit)
	}
	assertChanges(t, settlement, []int{16, -8, -8})
}

// TestSettleBombWithoutSpring 出了炸弹但农民也出过牌，只有炸弹那一份倍数。
func TestSettleBombWithoutSpring(t *testing.T) {
	bomb := fourOfAKind(4)
	landlordHand := append([]Card{}, bomb...)
	landlordHand = append(landlordHand, spade(3), spade(13))
	trick := mustTrick(t, [][]Card{
		landlordHand,
		{spade(5), spade(6)},
		{spade(7), spade(8)},
	}, 0)

	// 先出单张把农民拉进来，再甩炸弹，最后收尾，这样才不是春天。
	mustPlay(t, trick, 0, spade(3))
	mustPlay(t, trick, 1, spade(5))
	mustPass(t, trick, 2)
	mustPlay(t, trick, 0, bomb...)
	mustPass(t, trick, 1)
	mustPass(t, trick, 2)
	mustPlay(t, trick, 0, spade(13))

	settlement := mustSettle(t, trick, 0, 1)
	if settlement.Bombs != 1 || settlement.Spring {
		t.Fatalf("应当只有 1 个炸弹且没有春天，实际炸弹 %d、春天 %v", settlement.Bombs, settlement.Spring)
	}
	if settlement.Multiplier != 2 || settlement.Unit != 2 {
		t.Fatalf("一个炸弹应当是 2 倍、单份 2，实际 %d、%d", settlement.Multiplier, settlement.Unit)
	}
	assertChanges(t, settlement, []int{4, -2, -2})
}

// TestSettleFarmerWinsNormally 农民赢，地主出过两手所以没有反春天：
// 地主按两个农民赔两份，农民各赢一份。
func TestSettleFarmerWinsNormally(t *testing.T) {
	trick := mustTrick(t, [][]Card{
		{spade(3), spade(9), spade(7)},
		{spade(4), spade(10)},
		{spade(5), spade(11)},
	}, 0)

	// 地主领出一手，两家都过，地主再领一手，被农民 1 压住。
	mustPlay(t, trick, 0, spade(3))
	mustPass(t, trick, 1)
	mustPass(t, trick, 2)
	mustPlay(t, trick, 0, spade(9))
	mustPlay(t, trick, 1, spade(10))
	mustPass(t, trick, 2)
	mustPass(t, trick, 0)
	// 回到农民 1 领出，出完最后一张。
	mustPlay(t, trick, 1, spade(4))

	settlement := mustSettle(t, trick, 0, 2)
	if settlement.LandlordWin {
		t.Fatal("农民先出完，应当判农民赢")
	}
	if settlement.Spring || settlement.AntiSpring {
		t.Fatalf("地主出过两手，不该判反春天（spring=%v anti=%v）", settlement.Spring, settlement.AntiSpring)
	}
	if settlement.Multiplier != 1 || settlement.Unit != 2 {
		t.Fatalf("无炸弹无春天时倍数应当是 1、单份 2，实际 %d、%d", settlement.Multiplier, settlement.Unit)
	}
	assertChanges(t, settlement, []int{-4, 2, 2})
}

// TestSettleAntiSpring 农民赢且地主只出了开局那一手，判反春天。
func TestSettleAntiSpring(t *testing.T) {
	trick := mustTrick(t, [][]Card{
		{spade(3), spade(5), spade(7)},
		{spade(9), spade(10)},
		{spade(6), spade(8)},
	}, 0)

	mustPlay(t, trick, 0, spade(3))
	mustPlay(t, trick, 1, spade(9))
	mustPass(t, trick, 2)
	mustPass(t, trick, 0)
	mustPlay(t, trick, 1, spade(10))

	settlement := mustSettle(t, trick, 0, 3)
	if settlement.LandlordWin {
		t.Fatal("农民先出完，应当判农民赢")
	}
	if !settlement.AntiSpring || settlement.Spring {
		t.Fatalf("地主只出了一手，应当只判反春天（spring=%v anti=%v）", settlement.Spring, settlement.AntiSpring)
	}
	if settlement.Multiplier != 2 || settlement.Unit != 6 {
		t.Fatalf("反春天倍数应当是 2、单份 6，实际 %d、%d", settlement.Multiplier, settlement.Unit)
	}
	assertChanges(t, settlement, []int{-12, 6, 6})
}

// TestSettleTwoPlayers 两人局地主只收一份，不是两份。
func TestSettleTwoPlayers(t *testing.T) {
	trick := mustTrick(t, [][]Card{
		{spade(3), spade(4)},
		{spade(5), spade(6)},
	}, 0)

	mustPlay(t, trick, 0, spade(3))
	mustPass(t, trick, 1)
	mustPlay(t, trick, 0, spade(4))

	settlement := mustSettle(t, trick, 0, 1)
	// 农民一手没出，是春天；两人局地主按 1 个农民收份。
	if !settlement.Spring {
		t.Fatal("两人局农民没出牌，应当判春天")
	}
	assertChanges(t, settlement, []int{2, -2})
}

// TestSettleFourPlayers 四人局地主按三个农民收份，农民各输一份。
func TestSettleFourPlayers(t *testing.T) {
	trick := mustTrick(t, [][]Card{
		{spade(3), spade(4)},
		{spade(5)},
		{spade(6)},
		{spade(7)},
	}, 0)

	mustPlay(t, trick, 0, spade(3))
	mustPass(t, trick, 1)
	mustPass(t, trick, 2)
	mustPass(t, trick, 3)
	mustPlay(t, trick, 0, spade(4))

	settlement := mustSettle(t, trick, 0, 1)
	assertChanges(t, settlement, []int{6, -2, -2, -2})
}

// TestTrickCountsPlaysAndBombs 出牌手数与炸弹数都要记准：
// 过牌不算手数，炸弹与王炸各算一个，这两项决定结算倍数。
func TestTrickCountsPlaysAndBombs(t *testing.T) {
	smallJoker := NewCard(14, SuitJoker)
	bigJoker := NewCard(15, SuitJoker)
	bomb := fourOfAKind(5)
	trick := mustTrick(t, [][]Card{
		{smallJoker, bigJoker, spade(3), spade(4)},
		append(append([]Card{}, bomb...), spade(6)),
		{spade(7), spade(8)},
	}, 0)

	mustPlay(t, trick, 0, smallJoker, bigJoker)
	mustPass(t, trick, 1)
	mustPass(t, trick, 2)
	mustPlay(t, trick, 0, spade(3))
	mustPlay(t, trick, 1, bomb...)
	mustPass(t, trick, 2)
	mustPass(t, trick, 0)
	mustPlay(t, trick, 1, spade(6))

	if got := trick.Bombs(); got != 2 {
		t.Fatalf("王炸与四张炸弹应当记 2 个，实际 %d", got)
	}
	wantPlays := []int{2, 2, 0}
	for seat := 0; seat < 3; seat++ {
		if got := trick.Plays(seat); got != wantPlays[seat] {
			t.Fatalf("%d 号位应当出过 %d 手，实际 %d", seat, wantPlays[seat], got)
		}
	}
	// 农民的队友一手没出不影响结果，地主出过两手所以不是反春天。
	settlement := mustSettle(t, trick, 0, 1)
	if settlement.Multiplier != 4 || settlement.AntiSpring {
		t.Fatalf("两个炸弹应当是 4 倍且无反春天，实际倍数 %d、反春天 %v", settlement.Multiplier, settlement.AntiSpring)
	}
}

// TestSettleRejectsBadArgs 局没结束时不能结算；地主座位越界、底分不是正数都要拒绝。
func TestSettleRejectsBadArgs(t *testing.T) {
	live := mustTrick(t, [][]Card{
		{spade(3), spade(4)},
		{spade(5), spade(6)},
		{spade(7), spade(8)},
	}, 0)
	if _, err := Settle(live, 0, 1); err == nil {
		t.Fatal("这局还没结束，结算应当被拒绝")
	}

	done := mustTrick(t, [][]Card{
		{spade(3)},
		{spade(5), spade(6)},
		{spade(7), spade(8)},
	}, 0)
	mustPlay(t, done, 0, spade(3))

	if _, err := Settle(done, 3, 1); err == nil {
		t.Fatal("地主座位越界应当被拒绝")
	}
	if _, err := Settle(done, 0, 0); err == nil {
		t.Fatal("底分 0 应当被拒绝")
	}
}
