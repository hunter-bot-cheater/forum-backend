package engine

import (
	"fmt"
	"math/rand"
	"testing"
)

// assertCardsInHand 确认给出的每张牌都真在手里，而且没有把同一张牌用两次。
// 两副牌里同点数同花色会有两份，所以按张数逐个扣，扣不出来就算失败。
func assertCardsInHand(t *testing.T, hand, out []Card) {
	t.Helper()
	rest := make([]Card, len(hand))
	copy(rest, hand)
	for _, card := range out {
		index := -1
		for i := range rest {
			if rest[i].Rank == card.Rank && rest[i].Suit == card.Suit {
				index = i
				break
			}
		}
		if index < 0 {
			t.Fatalf("给出的 %s 不在手里（手牌 %v）", card, hand)
		}
		rest = append(rest[:index], rest[index+1:]...)
	}
}

// TestSmallestBeatCoversEveryKind 除了炸弹与王炸，每种牌型都要能找出一手
// 「合法、压得住、且真在手里」的牌。这三项是跟牌的全部硬性要求。
func TestSmallestBeatCoversEveryKind(t *testing.T) {
	cases := []struct {
		name string
		last string
		hand string
	}{
		{name: "单张", last: "9", hand: "J"},
		{name: "对子", last: "99", hand: "JJ"},
		{name: "三张", last: "999", hand: "JJJ"},
		{name: "三带一", last: "9994", hand: "JJJ5"},
		{name: "三带二", last: "99944", hand: "JJJ55"},
		{name: "顺子", last: "34567", hand: "45678"},
		{name: "连对", last: "334455", hand: "445566"},
		{name: "飞机", last: "333444", hand: "444555"},
		{name: "飞机带单", last: "33344456", hand: "44455567"},
		{name: "飞机带对", last: "3334445566", hand: "4445557788"},
		{name: "四带二", last: "333345", hand: "444456"},
		{name: "四带两对", last: "33334455", hand: "44445566"},
		// 翅膀不够整组时按需截断：三条拆两张当飞机翅膀、三条拆一对当三带二。
		{name: "飞机翅膀从三条里截", last: "33344456", hand: "444555666"},
		{name: "三带二从三条里拆对", last: "99944", hand: "JJJQQQ"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			last, ok := Parse(hand(t, c.last))
			if !ok {
				t.Fatalf("场上的 %s 本身就不是合法牌型", c.last)
			}
			cards := hand(t, c.hand)
			got := smallestBeat(groupHand(cards), last)
			if got == nil {
				t.Fatalf("手里 %s 压得住 %s，却返回了空", c.hand, c.last)
			}
			pattern, ok := Parse(got)
			if !ok {
				t.Fatalf("给出的 %v 不是合法牌型", got)
			}
			if !pattern.Beats(last) {
				t.Fatalf("给出的 %s 压不过场上的 %s", pattern.Kind, last.Kind)
			}
			assertCardsInHand(t, cards, got)
		})
	}
}

// TestSmallestBeatSkipsBombAndRocket 炸弹与王炸不归 smallestBeat 管：
// 场上是大牌时，手里只剩炸弹也要返回空，由调用方决定值不值得炸。
func TestSmallestBeatSkipsBombAndRocket(t *testing.T) {
	bomb, ok := Parse(hand(t, "3333"))
	if !ok {
		t.Fatal("3333 应当是炸弹")
	}
	rocket, ok := Parse(hand(t, "sx"))
	if !ok {
		t.Fatal("大小王应当是王炸")
	}
	if got := smallestBeat(groupHand(hand(t, "4444")), bomb); got != nil {
		t.Fatalf("炸弹只能由更大的炸弹压，却返回了 %v", got)
	}
	if got := smallestBeat(groupHand(hand(t, "sx")), rocket); got != nil {
		t.Fatalf("王炸压不了王炸，却返回了 %v", got)
	}
}

// TestSmallestBeatPicksLowest 跟牌要出能压住的最小一手，别一上来就把大牌打了。
func TestSmallestBeatPicksLowest(t *testing.T) {
	last, ok := Parse(hand(t, "9"))
	if !ok {
		t.Fatal("9 应当是单张")
	}
	// 手里 5、9、J、K：只有 J 和 K 压得住 9，应当挑 J。
	got := smallestBeat(groupHand(hand(t, "59JK")), last)
	if len(got) != 1 || got[0].Rank != 11 {
		t.Fatalf("应当出 J，实际出的是 %v", got)
	}
}

// TestSmallestBeatKeepsBombTogether 为了压一张单牌把炸弹拆一张出来，明显不划算。
func TestSmallestBeatKeepsBombTogether(t *testing.T) {
	last, ok := Parse(hand(t, "9"))
	if !ok {
		t.Fatal("9 应当是单张")
	}
	// 3 压不过 9，四张 J 是炸弹，不该拆一张当单牌出。
	if got := smallestBeat(groupHand(hand(t, "3JJJJ")), last); got != nil {
		t.Fatalf("不应当拆炸弹，实际返回 %v", got)
	}
}

// TestLeadAlwaysReturnsPlayable 领出方必须出牌，任何手牌都要给出一手合法牌。
func TestLeadAlwaysReturnsPlayable(t *testing.T) {
	specs := []string{
		"3",
		"33",
		"333",
		"3333",
		"sx",
		"3sx",
		"34567",
		"334455",
		"333444",
		"3456789TJQKA",
		"3333444455556666",
		"3456789TJQKA2sx",
	}
	for _, spec := range specs {
		t.Run(spec, func(t *testing.T) {
			cards := hand(t, spec)
			decision := Decide(Situation{Hand: cards, Seat: 0, Landlord: 0, LastSeat: -1})
			if decision.Pass || len(decision.Cards) == 0 {
				t.Fatalf("领出方不该过牌，手牌是 %s", spec)
			}
			if _, ok := Parse(decision.Cards); !ok {
				t.Fatalf("领出 %v 不是合法牌型", decision.Cards)
			}
			assertCardsInHand(t, cards, decision.Cards)
		})
	}
}

// TestLeadKeepsRocketTogether 手里有王炸时先甩别的散牌，不把王炸拆开。
func TestLeadKeepsRocketTogether(t *testing.T) {
	decision := Decide(Situation{Hand: hand(t, "3sx"), Seat: 0, Landlord: 0, LastSeat: -1})
	if len(decision.Cards) != 1 || decision.Cards[0].Rank != 3 {
		t.Fatalf("应当先出散牌 3，实际出的是 %v", decision.Cards)
	}
}

// TestFollowYieldsToTeammate 农民之间不互相压：队友出的牌放过去，除非自己
// 这一手就能走完。同一条局势换成地主上家，就该正常压。
func TestFollowYieldsToTeammate(t *testing.T) {
	last, ok := Parse(hand(t, "9"))
	if !ok {
		t.Fatal("9 应当是单张")
	}
	// 1 号位是农民，2 号位也是农民（队友）；自己手里 J 和 3，整手不是牌型，走不完。
	base := Situation{
		Hand:     hand(t, "J3"),
		Last:     &last,
		LastSeat: 2,
		Seat:     1,
		Landlord: 0,
		Counts:   []int{9, 2, 8},
	}
	if decision := Decide(base); !decision.Pass {
		t.Fatalf("队友出的牌应当让过，实际出了 %v", decision.Cards)
	}

	// 上家换成地主，就该压回去。
	enemy := base
	enemy.LastSeat = 0
	decision := Decide(enemy)
	if decision.Pass {
		t.Fatal("地主出牌时应当压过去")
	}
	if len(decision.Cards) != 1 || decision.Cards[0].Rank != 11 {
		t.Fatalf("应当出 J 压 9，实际出的是 %v", decision.Cards)
	}
}

// TestFollowBombsOnlyWhenEnemyIsClose 炸弹会把倍数做大，只在敌方快走完时动。
func TestFollowBombsOnlyWhenEnemyIsClose(t *testing.T) {
	last, ok := Parse(hand(t, "9"))
	if !ok {
		t.Fatal("9 应当是单张")
	}
	// 手里 3333 + 5，5 压不过 9，只能用炸弹。
	situation := Situation{
		Hand:     hand(t, "33335"),
		Last:     &last,
		LastSeat: 1,
		Seat:     0,
		Landlord: 0,
	}

	// 两个农民都还有不少牌，先留着炸弹。
	situation.Counts = []int{5, 7, 6}
	if decision := Decide(situation); !decision.Pass {
		t.Fatalf("敌方还剩七张牌时不应当动炸弹，实际出了 %v", decision.Cards)
	}

	// 有农民只剩两张，再让他出一手就结束了，这时候炸。
	situation.Counts = []int{5, 2, 6}
	decision := Decide(situation)
	if decision.Pass || len(decision.Cards) != 4 {
		t.Fatalf("敌方只剩两张时应当出炸弹，实际 %v", decision.Cards)
	}
	if pattern, ok := Parse(decision.Cards); !ok || pattern.Kind != KindBomb {
		t.Fatalf("应当出炸弹，实际是 %v", decision.Cards)
	}
}

// TestFollowFinishesWithBomb 打完就赢的时候不用省炸弹。
func TestFollowFinishesWithBomb(t *testing.T) {
	last, ok := Parse(hand(t, "9"))
	if !ok {
		t.Fatal("9 应当是单张")
	}
	decision := Decide(Situation{
		Hand:     hand(t, "3333"),
		Last:     &last,
		LastSeat: 1,
		Seat:     0,
		Landlord: 0,
		Counts:   []int{4, 9, 9},
	})
	if decision.Pass || len(decision.Cards) != 4 {
		t.Fatalf("出完这手就赢，应当直接炸，实际 %v", decision.Cards)
	}
}

// TestFollowNeverBreaksRocket 手里有王炸时，不为压一张单牌把王拆开。
func TestFollowNeverBreaksRocket(t *testing.T) {
	last, ok := Parse(hand(t, "K"))
	if !ok {
		t.Fatal("K 应当是单张")
	}
	// 小王能压 K，但拆了王炸；又没有更大的同型牌，应当过。
	decision := Decide(Situation{
		Hand:     hand(t, "sx34"),
		Last:     &last,
		LastSeat: 1,
		Seat:     0,
		Landlord: 0,
		Counts:   []int{4, 9, 9},
	})
	if !decision.Pass {
		t.Fatalf("不应当拆王炸，实际出了 %v", decision.Cards)
	}
}

// TestSmallestBeatReturnsNilWhenShort 主牌够但翅膀凑不齐时要老实返回空，
// 不能拿一手残缺的牌去糊弄上层。
func TestSmallestBeatReturnsNilWhenShort(t *testing.T) {
	cases := []struct {
		name string
		last string
		hand string
	}{
		{name: "三带一没有三张", last: "9994", hand: "JJ"},
		{name: "三带二没有对子", last: "99944", hand: "JJJ3"},
		{name: "顺子差一张", last: "34567", hand: "4567"},
		{name: "连对只有一对半", last: "334455", hand: "4455"},
		{name: "飞机主牌都凑不齐", last: "33344456", hand: "JJ"},
		{name: "飞机带单没有翅膀", last: "33344456", hand: "444555"},
		{name: "飞机带对翅膀不够", last: "3334445566", hand: "44455577"},
		{name: "四带二连四张都没有", last: "333345", hand: "JJ"},
		{name: "四带二没有翅膀", last: "333345", hand: "4444"},
		{name: "四带两对只有一对", last: "33334455", hand: "444455"}}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			last, ok := Parse(hand(t, c.last))
			if !ok {
				t.Fatalf("场上的 %s 本身就不是合法牌型", c.last)
			}
			if got := smallestBeat(groupHand(hand(t, c.hand)), last); got != nil {
				t.Fatalf("手里 %s 压不住 %s，却返回了 %v", c.hand, c.last, got)
			}
		})
	}
}

// TestDecideWithoutHand 手牌为空时不可能是出牌方，只能给一个「不要」。
func TestDecideWithoutHand(t *testing.T) {
	if decision := Decide(Situation{Seat: 0, Landlord: 0, LastSeat: -1}); !decision.Pass {
		t.Fatalf("没有手牌却给出了 %v", decision.Cards)
	}
}

// TestDecideTreatsSelfAsNotTeammate 场上出牌人是自己时不算队友，不做让牌。
// 正常对局走不到这一步，但 teammateAt 是对外的一层判断，得钉住它的边界。
func TestDecideTreatsSelfAsNotTeammate(t *testing.T) {
	last, ok := Parse(hand(t, "9"))
	if !ok {
		t.Fatal("9 应当是单张")
	}
	decision := Decide(Situation{
		Hand:     hand(t, "J3"),
		Last:     &last,
		LastSeat: 1,
		Seat:     1,
		Landlord: 0,
		Counts:   []int{9, 2, 8},
	})
	if decision.Pass {
		t.Fatal("出牌人是自己时不该当成队友让牌")
	}
}

// TestFollowKeepsBombWithoutCounts 拿不到各家剩几张时按「不知道」处理，
// 不要因为数据缺失就动炸弹。
func TestFollowKeepsBombWithoutCounts(t *testing.T) {
	last, ok := Parse(hand(t, "9"))
	if !ok {
		t.Fatal("9 应当是单张")
	}
	decision := Decide(Situation{
		Hand:     hand(t, "33335"),
		Last:     &last,
		LastSeat: 1,
		Seat:     0,
		Landlord: 0,
		Counts:   []int{5},
	})
	if !decision.Pass {
		t.Fatalf("没有敌方信息时不应当动炸弹，实际出了 %v", decision.Cards)
	}
}

// TestHintGivesSmallestLegalPlay 提示按钮只回答「规则上最小能出哪几张」，
// 不套队友让牌，也不替玩家省炸弹。
func TestHintGivesSmallestLegalPlay(t *testing.T) {
	// 空场：给一个领出建议，必须合法并且在手里。
	cards := hand(t, "34567")
	hint := Hint(cards, nil)
	if len(hint) == 0 {
		t.Fatal("空场时应当给出领出建议")
	}
	if _, ok := Parse(hint); !ok {
		t.Fatalf("领出建议 %v 不是合法牌型", hint)
	}
	assertCardsInHand(t, cards, hint)

	// 跟单张：给能压住的最小一张。
	single, ok := Parse(hand(t, "9"))
	if !ok {
		t.Fatal("9 应当是单张")
	}
	hint = Hint(hand(t, "59JK"), &single)
	if len(hint) != 1 || hint[0].Rank != 11 {
		t.Fatalf("应当提示 J，实际提示 %v", hint)
	}

	// 整手能走完时先给整手，哪怕拆开也能压。
	bomb, ok := Parse(hand(t, "3333"))
	if !ok {
		t.Fatal("3333 应当是炸弹")
	}
	hint = Hint(hand(t, "3333"), &single)
	if len(hint) != 4 {
		t.Fatalf("整手炸弹能压单张，应当提示整手，实际 %v", hint)
	}

	// 炸弹场上：给更大的炸弹；没有就给王炸；都没有就返回 nil。
	hint = Hint(hand(t, "4444sx"), &bomb)
	if hint == nil {
		t.Fatal("手里有更大的炸弹，应当提示出来")
	}
	if pattern, ok := Parse(hint); !ok || pattern.Kind != KindBomb || pattern.High != valueOf(4) {
		t.Fatalf("应当提示 4444，实际 %v", hint)
	}
	if hint = Hint(hand(t, "sx3"), &bomb); len(hint) != 2 {
		t.Fatalf("只剩王炸能压时应当提示王炸，实际 %v", hint)
	}
	if hint = Hint(hand(t, "33"), &bomb); hint != nil {
		t.Fatalf("压不住炸弹时应当返回空，实际 %v", hint)
	}

	// 同型压不住但手里有炸弹：提示给炸弹，让玩家自己决定炸不炸。
	hint = Hint(hand(t, "33335"), &single)
	if len(hint) != 4 {
		t.Fatalf("同型压不住时应当提示炸弹，实际 %v", hint)
	}

	// 手里有王炸时不拆：单张王压不过的牌，宁可提示王炸。
	big, ok := Parse(hand(t, "K"))
	if !ok {
		t.Fatal("K 应当是单张")
	}
	hint = Hint(hand(t, "sx34"), &big)
	if len(hint) != 2 {
		t.Fatalf("应当提示王炸而不是拆一张王，实际 %v", hint)
	}

	// 场上就是王炸时无解，只能返回空。
	rocket, ok := Parse(hand(t, "sx"))
	if !ok {
		t.Fatal("大小王应当是王炸")
	}
	if hint = Hint(hand(t, "33334s"), &rocket); hint != nil {
		t.Fatalf("王炸压不住王炸，应当返回空，实际 %v", hint)
	}
}

// TestBotFinishesFullGames 让 AI 坐满各家把整局打完。
//
// 这条用例盯的是「不会卡死、不会出非法牌」：每一步都校验牌在手里、牌型合法、
// 压得过场上，跑完再确认赢家手牌为空。人数覆盖 2/3/4，因为发牌公式与地主份数
// 都随人数变，只在三人局里跑会漏掉另外两种。
func TestBotFinishesFullGames(t *testing.T) {
	cases := []struct {
		seats int
		games int
	}{
		{seats: 2, games: 40},
		{seats: 3, games: 120},
		{seats: 4, games: 40},
	}

	for _, c := range cases {
		t.Run(fmt.Sprintf("%d人局", c.seats), func(t *testing.T) {
			totalPlays := 0
			for game := 0; game < c.games; game++ {
				seed := int64(c.seats*1000 + game)
				plays := runBotGame(t, c.seats, seed)
				if plays == 0 {
					t.Fatalf("第 %d 局（seed %d）一手都没出", game, seed)
				}
				totalPlays += plays
			}
			// 一局至少要点出几张牌，全为 1 说明 AI 在互相过牌混完的。
			if avg := totalPlays / c.games; avg < c.seats {
				t.Fatalf("%d 人局平均每局只出了 %d 手，AI 可能只是互相过牌", c.seats, avg)
			}
		})
	}
}

// runBotGame 用固定种子发牌、指定地主、让 AI 打完全局，返回出牌手数。
// 任何一步违规都直接结束用例：这些约束是规则层的底线，不该被 AI 绕过。
func runBotGame(t *testing.T, seats int, seed int64) int {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	hands, bottom, err := Distribute(seats, rng)
	if err != nil {
		t.Fatalf("发牌失败：%v", err)
	}

	landlord := int(seed % int64(seats))
	hands[landlord] = TakeBottom(hands[landlord], bottom)

	game, err := NewTrick(hands, landlord)
	if err != nil {
		t.Fatalf("开始出牌失败：%v", err)
	}

	// 总牌数除以最少出牌张数，再给过牌留一倍余量。
	limit := seats * 120
	plays := 0
	for step := 0; step < limit; step++ {
		if game.Over() {
			winner, ok := game.Winner()
			if !ok {
				t.Fatal("结束了却拿不到赢家")
			}
			if left := game.Hand(winner); len(left) != 0 {
				t.Fatalf("赢家 %d 号位还剩 %v", winner, left)
			}
			return plays
		}

		view := game.Snapshot()
		seat := view.Current
		decision := Decide(SituationOf(game, seat, landlord))

		if decision.Pass {
			if view.Free {
				t.Fatalf("空场时 %d 号位选择了过牌，这局会卡死", seat)
			}
			if err := game.Pass(seat); err != nil {
				t.Fatalf("%d 号位过牌被拒：%v", seat, err)
			}
			continue
		}

		if len(decision.Cards) == 0 {
			t.Fatalf("%d 号位既没过牌也没出牌", seat)
		}
		assertCardsInHand(t, game.Hand(seat), decision.Cards)
		pattern, ok := Parse(decision.Cards)
		if !ok {
			t.Fatalf("%d 号位出了非法牌型 %v", seat, decision.Cards)
		}
		if !view.Free && !pattern.Beats(*view.Last) {
			t.Fatalf("%d 号位的 %s 压不过场上的 %s", seat, pattern.Kind, view.Last.Kind)
		}
		if err := game.Play(seat, decision.Cards); err != nil {
			t.Fatalf("%d 号位出牌被拒：%v", seat, err)
		}
		plays++
	}
	t.Fatalf("走了 %d 步还没结束，AI 可能卡住了", limit)
	return 0
}
