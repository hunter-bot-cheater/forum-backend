package engine

import (
	"fmt"
	"math/rand"
)

// 人数上下限：两人是最小的单挑局，九人是这套公式的上限
// （三副牌，再多人会分到 5 张以下，没有可玩性）。
const (
	MinPlayers = 2
	MaxPlayers = 9
)

// 两人局的发牌参数。一副 54 张：双方各 17 张、底牌 3 张，其余 17 张作废。
//
// 这三个数不是从公式推出来的，是二人斗地主的通行发法（一副牌、各 17、底 3），
// 所以单独列出来，改的时候一眼能看到「17 张废牌」是怎么来的：54-17×2-3。
const (
	// TwoPlayerSeats 是单挑的座位数。
	TwoPlayerSeats = 2
	// TwoPlayerHand 是单挑时每人起手几张。
	TwoPlayerHand = 17
	// TwoPlayerBottom 是单挑时的底牌张数。
	TwoPlayerBottom = 3
)

// Distribute 按人数发牌，返回每人的手牌（按大小升序）与底牌。
//
// 两人局是标准的一副牌单挑：双方各 17 张、底牌 3 张，剩下 17 张作废——
// 一副 54 张发不出 2×17+3 之外的东西，多出来的牌谁也不看，直接封存。
//
// 三人及以上沿用 ratel-online 的公式（见 NOTICE）：
//
//	总数能被人数整除 → 底牌 = 人数 × 副牌数
//	否则             → 底牌 = 人数 + 余数
//
// 于是 3 人 17+3、4 人 25+8、5 人 20+8、6 人 16+12。
// 底牌给地主之后只比农民多两三张，先手优势就靠这一点点牌数抵消。
//
// rng 必须由调用方传入：线上用带种子的实例便于复盘，用例用固定种子可复现。
func Distribute(players int, rng *rand.Rand) ([][]Card, []Card, error) {
	if players < MinPlayers || players > MaxPlayers {
		return nil, nil, fmt.Errorf("engine: 人数必须在 %d~%d 之间，收到 %d", MinPlayers, MaxPlayers, players)
	}
	if rng == nil {
		return nil, nil, fmt.Errorf("engine: 发牌必须传随机源")
	}

	// (players+2)/3 就是 ceil(players/3)，避免引 math 只为一次向上取整。
	decks := (players + 2) / 3
	cards := Deck(decks)
	rng.Shuffle(len(cards), func(i, j int) {
		cards[i], cards[j] = cards[j], cards[i]
	})

	// 两人局单独走一条：公式算出来的是 26+26+2，那是「补 AI 凑三人」时代的参数，
	// 真单挑要的是各 17 张、底牌 3 张、余下作废。
	if players == TwoPlayerSeats {
		hands := make([][]Card, 0, players)
		for i := 0; i < players; i++ {
			hand := make([]Card, TwoPlayerHand)
			copy(hand, cards[i*TwoPlayerHand:(i+1)*TwoPlayerHand])
			sortCards(hand)
			hands = append(hands, hand)
		}
		bottom := make([]Card, TwoPlayerBottom)
		copy(bottom, cards[players*TwoPlayerHand:players*TwoPlayerHand+TwoPlayerBottom])
		sortCards(bottom)
		return hands, bottom, nil
	}

	// 底牌先按公式算出来，剩下的才均分。分开算的原因：底牌张数在两种人数下
	// 差得很远（3 人 3 张、6 人 12 张），不能简单留一个固定尾数。
	total := len(cards)
	reserve := 0
	if total%players == 0 {
		reserve = players * decks
	} else {
		reserve = players + total%players
	}
	perHand := (total - reserve) / players

	hands := make([][]Card, 0, players)
	for i := 0; i < players; i++ {
		hand := make([]Card, perHand)
		copy(hand, cards[i*perHand:(i+1)*perHand])
		sortCards(hand)
		hands = append(hands, hand)
	}

	bottom := make([]Card, reserve)
	copy(bottom, cards[total-reserve:])
	sortCards(bottom)
	return hands, bottom, nil
}
