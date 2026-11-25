package engine

import "testing"

// spade 造一张指定点数的黑桃，绝大多数用例只需要点数。
func spade(rank int) Card {
	return NewCard(rank, SuitSpade)
}

// mustTrick 用给定手牌开一局出牌，开不起来直接结束用例。
func mustTrick(t *testing.T, hands [][]Card, first int) *Trick {
	t.Helper()
	trick, err := NewTrick(hands, first)
	if err != nil {
		t.Fatalf("开始出牌失败：%v", err)
	}
	return trick
}

// TestNewTrickRejectsBadArgs 钉住构造参数：人数越界、先手越界、有人开局没牌都要报错。
func TestNewTrickRejectsBadArgs(t *testing.T) {
	cases := []struct {
		name  string
		hands [][]Card
		first int
	}{
		{name: "人太少", hands: [][]Card{{spade(3)}}, first: 0},
		{name: "人太多", hands: make([][]Card, 10), first: 0},
		{name: "先手越界", hands: [][]Card{{spade(3)}, {spade(4)}}, first: 2},
		{name: "有人没有手牌", hands: [][]Card{{spade(3)}, {}}, first: 0},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := NewTrick(c.hands, c.first); err == nil {
				t.Fatalf("%s 时应当报错", c.name)
			}
		})
	}
}

// TestTrickFreePlayAdvancesTurn 领出后轮次推进；两家都过之后回到出牌人，
// 场上那手牌作废、重新自由出牌。
func TestTrickFreePlayAdvancesTurn(t *testing.T) {
	trick := mustTrick(t, [][]Card{
		{spade(9), spade(3), spade(4)},
		{spade(10), spade(5), spade(6)},
		{spade(8), spade(11), spade(12)},
	}, 0)

	if err := trick.Play(0, []Card{spade(9)}); err != nil {
		t.Fatalf("0 号位领出 ♠9 失败：%v", err)
	}
	view := trick.Snapshot()
	if view.Current != 1 || view.Free {
		t.Fatalf("出牌后应当轮到 1 号位且场上待压，实际 current=%d free=%v", view.Current, view.Free)
	}
	if view.LastSeat != 0 || view.Last == nil {
		t.Fatalf("场上应当记着 0 号位的牌，实际 %+v", view.Last)
	}

	if err := trick.Pass(1); err != nil {
		t.Fatalf("1 号位过牌失败：%v", err)
	}
	if err := trick.Pass(2); err != nil {
		t.Fatalf("2 号位过牌失败：%v", err)
	}

	view = trick.Snapshot()
	if view.Current != 0 {
		t.Fatalf("两家都过之后应当回到 0 号位，实际 %d", view.Current)
	}
	if !view.Free || view.Last != nil || view.LastSeat != -1 {
		t.Fatalf("两家都过之后场上应当清空，实际 free=%v last=%+v lastSeat=%d", view.Free, view.Last, view.LastSeat)
	}
	if err := trick.Play(0, []Card{spade(3)}); err != nil {
		t.Fatalf("清空后 0 号位重新领出 ♠3 失败：%v", err)
	}
}

// TestTrickRejectsLowerCard 跟牌压不过就拒绝，且拒绝之后还是等同一家出。
func TestTrickRejectsLowerCard(t *testing.T) {
	trick := mustTrick(t, [][]Card{
		{spade(9), spade(3)},
		{spade(10), spade(5)},
		{spade(8), spade(11)},
	}, 0)

	if err := trick.Play(0, []Card{spade(9)}); err != nil {
		t.Fatalf("0 号位领出 ♠9 失败：%v", err)
	}
	if err := trick.Play(1, []Card{spade(5)}); err == nil {
		t.Fatal("♠5 压不过 ♠9，应当被拒绝")
	}
	if got := trick.Snapshot().Current; got != 1 {
		t.Fatalf("被拒之后仍该轮到 1 号位，实际 %d", got)
	}
	if err := trick.Play(1, []Card{spade(10)}); err != nil {
		t.Fatalf("♠10 能压 ♠9，应当允许：%v", err)
	}
}

// TestTrickLeaderCannotPass 空场时不能过，否则这一局就卡住了。
func TestTrickLeaderCannotPass(t *testing.T) {
	trick := mustTrick(t, [][]Card{{spade(9)}, {spade(3)}}, 0)
	if err := trick.Pass(0); err == nil {
		t.Fatal("领出方过牌应当被拒绝")
	}
	if _, ok := trick.Winner(); ok {
		t.Fatal("还没结束时不该有赢家")
	}
}

// TestTrickRejectsPassOutOfTurnAndAfterOver 没轮到的人不能过；这局结束后谁也不能过。
func TestTrickRejectsPassOutOfTurnAndAfterOver(t *testing.T) {
	trick := mustTrick(t, [][]Card{
		{spade(9), spade(3)},
		{spade(10), spade(5)},
		{spade(7), spade(8)},
	}, 0)

	if err := trick.Play(0, []Card{spade(9)}); err != nil {
		t.Fatalf("0 号位领出 ♠9 失败：%v", err)
	}
	// 轮到 1 号位，2 号位不能抢先过。
	if err := trick.Pass(2); err == nil {
		t.Fatal("没轮到的人过牌应当被拒绝")
	}

	// 把这一局打完：1 号位过、2 号位过、0 号位出最后一张。
	if err := trick.Pass(1); err != nil {
		t.Fatalf("1 号位过牌失败：%v", err)
	}
	if err := trick.Pass(2); err != nil {
		t.Fatalf("2 号位过牌失败：%v", err)
	}
	if err := trick.Play(0, []Card{spade(3)}); err != nil {
		t.Fatalf("0 号位出最后一张失败：%v", err)
	}
	if err := trick.Pass(1); err == nil {
		t.Fatal("结束后不该还能过牌")
	}
}

// TestTrickRejectsOutOfTurnAndUnknownCard 没轮到的人不能出；手里没有的牌不能出。
func TestTrickRejectsOutOfTurnAndUnknownCard(t *testing.T) {
	trick := mustTrick(t, [][]Card{
		{spade(9), spade(3)},
		{spade(10), spade(5)},
	}, 0)

	if err := trick.Play(1, []Card{spade(10)}); err == nil {
		t.Fatal("0 号位领出时 1 号位不能抢出")
	}
	if err := trick.Play(0, []Card{NewCard(13, SuitHeart)}); err == nil {
		t.Fatal("手里没有 ♥K，应当被拒绝")
	}
}

// TestTrickRejectsEmptyPlay 出一个空数组是客户端的常见误发，要直接拒绝，
// 不能当成「过牌」混过去（过牌是另一条语义，领出方根本没这个选项）。
func TestTrickRejectsEmptyPlay(t *testing.T) {
	trick := mustTrick(t, [][]Card{
		{spade(9), spade(3)},
		{spade(10), spade(5)},
	}, 0)

	if err := trick.Play(0, nil); err == nil {
		t.Fatal("出空牌应当被拒绝")
	}
	if err := trick.Play(0, []Card{}); err == nil {
		t.Fatal("出空切片应当被拒绝")
	}
	if got := trick.Snapshot().Current; got != 0 {
		t.Fatalf("被拒之后仍该轮到 0 号位，实际 %d", got)
	}
}

// TestTrickRejectsInvalidPattern 两张不同点数的单牌不成牌型，要拒绝。
func TestTrickRejectsInvalidPattern(t *testing.T) {
	trick := mustTrick(t, [][]Card{
		{spade(9), spade(3)},
		{spade(10), spade(5)},
	}, 0)

	if err := trick.Play(0, []Card{spade(3), spade(9)}); err == nil {
		t.Fatal("♠3+♠9 不成牌型，应当被拒绝")
	}
}

// TestTrickBombAndRocket 炸弹压普通牌型、王炸压炸弹；王炸之后没有能压的东西。
func TestTrickBombAndRocket(t *testing.T) {
	bomb := []Card{
		NewCard(4, SuitSpade),
		NewCard(4, SuitHeart),
		NewCard(4, SuitClub),
		NewCard(4, SuitDiamond),
	}
	trick := mustTrick(t, [][]Card{
		{spade(3), spade(6)},
		append(append([]Card{}, bomb...), spade(13)),
		{NewCard(14, SuitJoker), NewCard(15, SuitJoker), spade(7)},
	}, 0)

	if err := trick.Play(0, []Card{spade(3)}); err != nil {
		t.Fatalf("0 号位领出 ♠3 失败：%v", err)
	}
	if err := trick.Play(1, bomb); err != nil {
		t.Fatalf("炸弹应当能压单张：%v", err)
	}
	if err := trick.Play(2, []Card{NewCard(14, SuitJoker), NewCard(15, SuitJoker)}); err != nil {
		t.Fatalf("王炸应当能压炸弹：%v", err)
	}
	if err := trick.Play(0, []Card{spade(6)}); err == nil {
		t.Fatal("王炸之后没有牌能压，应当被拒绝")
	}
	if trick.Over() {
		t.Fatal("还没人出完，不该结束")
	}
}

// TestTrickEndsWhenHandEmpty 出完最后一张就结束，赢家是出牌的人，轮次不再推进。
func TestTrickEndsWhenHandEmpty(t *testing.T) {
	trick := mustTrick(t, [][]Card{
		{spade(9), spade(3)},
		{spade(5), spade(6)},
		{spade(7), spade(8)},
	}, 0)

	if err := trick.Play(0, []Card{spade(9)}); err != nil {
		t.Fatalf("0 号位领出 ♠9 失败：%v", err)
	}
	if err := trick.Pass(1); err != nil {
		t.Fatalf("1 号位过牌失败：%v", err)
	}
	if err := trick.Pass(2); err != nil {
		t.Fatalf("2 号位过牌失败：%v", err)
	}
	if err := trick.Play(0, []Card{spade(3)}); err != nil {
		t.Fatalf("0 号位出最后一张失败：%v", err)
	}

	if !trick.Over() {
		t.Fatal("出完手牌应当结束")
	}
	seat, ok := trick.Winner()
	if !ok || seat != 0 {
		t.Fatalf("赢家应当是 0 号位，实际 %d、ok=%v", seat, ok)
	}
	if err := trick.Play(1, []Card{spade(5)}); err == nil {
		t.Fatal("结束后不该还能出牌")
	}
}

// TestTrickSnapshotIsCopy 快照里的 Counts 与 Last.Cards 都是拷贝，
// 上层广播完继续用自己的数据，不能因为外面改数组而串味。
func TestTrickSnapshotIsCopy(t *testing.T) {
	trick := mustTrick(t, [][]Card{
		{spade(9), spade(3)},
		{spade(10), spade(5)},
	}, 0)
	if err := trick.Play(0, []Card{spade(9)}); err != nil {
		t.Fatalf("0 号位领出 ♠9 失败：%v", err)
	}

	view := trick.Snapshot()
	view.Counts[0] = 99
	view.Last.Cards[0] = spade(15)

	again := trick.Snapshot()
	if again.Counts[0] != 1 {
		t.Fatalf("改快照不该影响剩余张数，实际 %d", again.Counts[0])
	}
	if again.Last.Cards[0].Rank != 9 {
		t.Fatalf("改快照不该影响场上那手牌，实际 %s", again.Last.Cards[0])
	}
}

// TestTrickRemovesOneCopyWithTwoDecks 两副牌时同一张牌有两份，出牌只能扣一张。
func TestTrickRemovesOneCopyWithTwoDecks(t *testing.T) {
	trick := mustTrick(t, [][]Card{
		{spade(3), spade(3), spade(4)},
		{spade(5), spade(6)},
		{spade(7), spade(8)},
		{spade(9), spade(10)},
	}, 0)

	if err := trick.Play(0, []Card{spade(3)}); err != nil {
		t.Fatalf("0 号位出 ♠3 失败：%v", err)
	}
	hand := trick.Hand(0)
	if len(hand) != 2 {
		t.Fatalf("出掉一张应当剩 2 张，实际 %d 张", len(hand))
	}
	// 剩的两张里必须还有一张 ♠3，另一张是 ♠4。
	threes := 0
	for _, c := range hand {
		if c.Rank == 3 {
			threes++
		}
	}
	if threes != 1 {
		t.Fatalf("应当还剩一张 ♠3，实际 %d 张", threes)
	}
}
