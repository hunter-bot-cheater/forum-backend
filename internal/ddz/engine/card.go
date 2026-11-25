package engine

import (
	"fmt"
	"sort"
)

// Suit 花色。斗地主不比花色，四张同点数的牌只在显示上有区别。
type Suit int

const (
	SuitSpade Suit = iota
	SuitHeart
	SuitClub
	SuitDiamond
	// SuitJoker 大小王没有花色。
	SuitJoker
)

// Card 一张牌。
//
// Rank 是牌面点数：1=A、2~10 按面值、11=J、12=Q、13=K、14=小王、15=大王。
// Value 是比较用的值：3 最小（1），4~10 依次加一，J=9、Q=10、K=11、A=12、
// 2=13、小王=14、大王=15。两个字段都留着是因为前端要按 Rank 画牌面、
// 后端只按 Value 比大小，换算放在一处比各算一套安全。
type Card struct {
	Rank  int  `json:"rank"`
	Value int  `json:"value"`
	Suit  Suit `json:"suit"`
}

// NewCard 造一张牌，Value 由 Rank 推出来，避免调用方各自算错。
func NewCard(rank int, suit Suit) Card {
	return Card{Rank: rank, Value: valueOf(rank), Suit: suit}
}

// valueOf 把点数换成大小：A 只比 K 大、比 2 小，大小王最大。
func valueOf(rank int) int {
	if rank == 1 {
		return 12
	}
	if rank == 2 {
		return 13
	}
	if rank > 13 {
		return rank
	}
	return rank - 2
}

// RankName 返回显示用的点数文字。
func RankName(rank int) string {
	switch rank {
	case 1:
		return "A"
	case 11:
		return "J"
	case 12:
		return "Q"
	case 13:
		return "K"
	case 14:
		return "小王"
	case 15:
		return "大王"
	}
	if rank >= 2 && rank <= 10 {
		return fmt.Sprintf("%d", rank)
	}
	return "?"
}

// suitSymbol 返回花色符号，大小王没有花色时返回空串。
func suitSymbol(suit Suit) string {
	switch suit {
	case SuitSpade:
		return "♠"
	case SuitHeart:
		return "♥"
	case SuitClub:
		return "♣"
	case SuitDiamond:
		return "♦"
	}
	return ""
}

// String 用于日志与用例失败时的输出，例如 "♠A"、"大王"。
func (c Card) String() string {
	return suitSymbol(c.Suit) + RankName(c.Rank)
}

// Deck 生成 decks 副牌（含大小王），顺序固定，洗牌由调用方负责。
func Deck(decks int) []Card {
	cards := make([]Card, 0, 54*decks)
	for i := 0; i < decks; i++ {
		for rank := 1; rank <= 13; rank++ {
			for suit := SuitSpade; suit <= SuitDiamond; suit++ {
				cards = append(cards, NewCard(rank, suit))
			}
		}
		cards = append(cards, NewCard(14, SuitJoker), NewCard(15, SuitJoker))
	}
	return cards
}

// sortCards 按大小升序排，同点数再按花色排，保证同样的牌每次排出来顺序一致。
// 前端手牌直接照这个顺序画，玩家看到的牌总是从小到大。
func sortCards(cards []Card) {
	sort.SliceStable(cards, func(i, j int) bool {
		if cards[i].Value != cards[j].Value {
			return cards[i].Value < cards[j].Value
		}
		return cards[i].Suit < cards[j].Suit
	})
}
