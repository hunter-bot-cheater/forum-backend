package engine

import (
	"fmt"
	"math/rand"
	"testing"
)

// TestDistributeCounts 钉住每种人数下的手牌与底牌张数。
// 三人及以上来自 ratel-online 的发牌公式（见 NOTICE），改公式会让它们全红；
// 两人局是单挑的另一套发法（见 Distribute 的注释）。
func TestDistributeCounts(t *testing.T) {
	cases := []struct {
		players int
		perHand int
		bottom  int
		// dealt 是实际会发出去的张数：两人局有 17 张废牌，所以不是整副。
		dealt int
	}{
		{players: 2, perHand: 17, bottom: 3, dealt: 37},
		{players: 3, perHand: 17, bottom: 3, dealt: 54},
		{players: 4, perHand: 25, bottom: 8, dealt: 108},
		{players: 5, perHand: 20, bottom: 8, dealt: 108},
		{players: 6, perHand: 16, bottom: 12, dealt: 108},
	}

	for _, c := range cases {
		rng := rand.New(rand.NewSource(1))
		hands, bottom, err := Distribute(c.players, rng)
		if err != nil {
			t.Fatalf("%d 人发牌失败：%v", c.players, err)
		}
		if len(hands) != c.players {
			t.Fatalf("%d 人应当发 %d 手牌，实际 %d", c.players, c.players, len(hands))
		}
		for seat, hand := range hands {
			if len(hand) != c.perHand {
				t.Fatalf("%d 人局第 %d 家应当 %d 张，实际 %d", c.players, seat, c.perHand, len(hand))
			}
		}
		if len(bottom) != c.bottom {
			t.Fatalf("%d 人局底牌应当 %d 张，实际 %d", c.players, c.bottom, len(bottom))
		}

		dealt := len(bottom)
		for _, hand := range hands {
			dealt += len(hand)
		}
		if dealt != c.dealt {
			t.Fatalf("%d 人局应当发出 %d 张，实际 %d", c.players, c.dealt, dealt)
		}
	}
}

// TestDistributeTwoPlayersWaste 确认两人局多出来的 17 张真的一张都没发出去。
//
// 一副牌 54 张，2×17+3 只用到 37 张。如果按旧公式算，双方会各拿 26 张，
// 那就变成「没有任何废牌的单挑」，牌型密度完全不同。
func TestDistributeTwoPlayersWaste(t *testing.T) {
	hands, bottom, err := Distribute(2, rand.New(rand.NewSource(11)))
	if err != nil {
		t.Fatalf("两人局发牌失败：%v", err)
	}
	if len(hands) != 2 {
		t.Fatalf("两人局应当两户，实际 %d", len(hands))
	}
	if len(hands[0]) != 17 || len(hands[1]) != 17 {
		t.Fatalf("两家应当各 17 张，实际 %d / %d", len(hands[0]), len(hands[1]))
	}
	if len(bottom) != 3 {
		t.Fatalf("底牌应当 3 张，实际 %d", len(bottom))
	}

	// 发出去的 37 张必须各不相同：一副牌里同一张牌不会有第二张。
	deck := Deck(1)
	used := make(map[Card]int, len(deck))
	for _, hand := range hands {
		for _, card := range hand {
			used[card]++
		}
	}
	for _, card := range bottom {
		used[card]++
	}
	for card, count := range used {
		if count > 1 {
			t.Fatalf("%s 发了 %d 次", card, count)
		}
	}
	if len(used) != 37 {
		t.Fatalf("同一副牌里应当出现 37 张不同的牌，实际 %d", len(used))
	}
	// 剩下的 17 张就是废牌，谁手里都没有。
	waste := 0
	for _, card := range deck {
		if used[card] == 0 {
			waste++
		}
	}
	if waste != 17 {
		t.Fatalf("废牌应当 17 张，实际 %d", waste)
	}
}

// TestDistributeNoPhantomCard 确认发出去的每张牌都在牌堆里。
// 两副牌时同一张牌可以出现两次，但不会出现三次。
func TestDistributeNoPhantomCard(t *testing.T) {
	for _, players := range []int{2, 3, 4, 6} {
		rng := rand.New(rand.NewSource(int64(players)))
		hands, bottom, err := Distribute(players, rng)
		if err != nil {
			t.Fatalf("%d 人发牌失败：%v", players, err)
		}

		decks := (players + 2) / 3
		seen := make(map[[2]int]int, 54*decks)
		all := make([]Card, 0, 54*decks)
		for _, hand := range hands {
			all = append(all, hand...)
		}
		all = append(all, bottom...)
		for _, card := range all {
			key := [2]int{card.Rank, int(card.Suit)}
			seen[key]++
			if seen[key] > decks {
				t.Fatalf("%d 人局出现了 %d 张 %s（副牌只有 %d 张）", players, seen[key], card, decks)
			}
			if card.Value != valueOf(card.Rank) {
				t.Fatalf("%s 的 Value 与点数对不上：%d", card, card.Value)
			}
		}
	}
}

// TestDistributeHandSorted 确认每手牌都按从大到小的顺序给出。
// 前端直接照这个顺序画，牌序乱了玩家第一眼就会觉得「发牌不对」。
func TestDistributeHandSorted(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	hands, bottom, err := Distribute(3, rng)
	if err != nil {
		t.Fatalf("发牌失败：%v", err)
	}

	check := func(name string, cards []Card) {
		for i := 1; i < len(cards); i++ {
			if cards[i-1].Value > cards[i].Value {
				t.Fatalf("%s 没排序：第 %d 张 %s 比第 %d 张 %s 大", name, i-1, cards[i-1], i, cards[i])
			}
		}
	}
	for seat, hand := range hands {
		check(fmt.Sprintf("第 %d 家", seat), hand)
	}
	check("底牌", bottom)
}

// TestDistributeShuffleIsReproducible 确认同种子发同样的牌。
// 线上靠这一点把「牌局 id + 种子」写进日志，出问题能整局重放。
func TestDistributeShuffleIsReproducible(t *testing.T) {
	first, firstBottom, err := Distribute(3, rand.New(rand.NewSource(20261125)))
	if err != nil {
		t.Fatalf("发牌失败：%v", err)
	}
	second, secondBottom, err := Distribute(3, rand.New(rand.NewSource(20261125)))
	if err != nil {
		t.Fatalf("发牌失败：%v", err)
	}

	for seat := range first {
		for i := range first[seat] {
			if first[seat][i] != second[seat][i] {
				t.Fatalf("同种子两次发牌不一致：第 %d 家第 %d 张", seat, i)
			}
		}
	}
	for i := range firstBottom {
		if firstBottom[i] != secondBottom[i] {
			t.Fatalf("同种子两次底牌不一致：第 %d 张", i)
		}
	}
}

// TestDistributeRejects 确认人数越界与缺随机源都返回错误，而不是 panic 或发一副烂牌。
func TestDistributeRejects(t *testing.T) {
	for _, players := range []int{0, 1, 10, -3} {
		if _, _, err := Distribute(players, rand.New(rand.NewSource(1))); err == nil {
			t.Fatalf("%d 人应当报错", players)
		}
	}
	if _, _, err := Distribute(3, nil); err == nil {
		t.Fatalf("不传随机源应当报错")
	}
}
