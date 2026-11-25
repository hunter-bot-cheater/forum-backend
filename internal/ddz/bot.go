package ddz

import (
	"strconv"

	"forum-backend/internal/ddz/engine"
)

// bot.go 是「机器人坐在座位上」的那部分：怎么叫分、轮到它的时候怎么动。
// 打牌的决策本身在 engine.Decide，这里只负责把手牌与场面翻译成一次调用。

// botName 给补位的机器人起个能区分的名字。
func botName(seat int) string {
	return "机器人" + strconv.Itoa(seat+1)
}

// botBid 按手牌强度叫分。
//
// 只看大牌张数的启发式，不算概率也不看得牌分布：王、2、A、炸弹各算几分，
// 够线就叫。这样行为稳定、一局跑得快；要打得像人得接 DouZero 那类模型服务，
// 为一个补位 AI 单独养一个 Python 进程不划算。
func botBid(hand []engine.Card) int {
	counts := make(map[int]int, len(hand))
	points := 0
	for _, card := range hand {
		counts[card.Value]++
		switch card.Value {
		case 15: // 大王
			points += 4
		case 14: // 小王
			points += 3
		case 13: // 2
			points += 2
		case 12: // A
			points++
		}
	}
	// 四张同点数用 Value 当键数；两副牌里炸弹更多，这段自然会多算几颗。
	for _, n := range counts {
		if n >= 4 {
			points += 4
		}
	}

	switch {
	case points >= 10:
		return 3
	case points >= 7:
		return 2
	case points >= 4:
		return 1
	}
	return 0
}

// botBidLocked 让机器人叫分。压不过当前最高分就当不叫：
// 规则要求严格加价，叫同分会被拒。
func (t *Table) botBidLocked(seat int) {
	score := botBid(t.hands[seat])
	if score <= t.bidding.Snapshot().Highest {
		score = 0
	}
	_ = t.bidLocked(Seat(seat), score)
}

// botPlayLocked 让机器人出牌。决策只看公开信息：自己的手牌、场上那手牌、
// 各家剩几张，不偷看别人的牌。
func (t *Table) botPlayLocked(seat int) {
	decision := engine.Decide(engine.SituationOf(t.trick, seat, t.landlord))
	if decision.Pass {
		_ = t.passLocked(Seat(seat))
		return
	}
	_ = t.playLocked(Seat(seat), decision.Cards)
}
