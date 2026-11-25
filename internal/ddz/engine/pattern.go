package engine

import (
	"encoding/json"
	"fmt"
)

// Kind 是牌型。零值是 KindInvalid，所以「没判出来」天然就是无效。
type Kind int

const (
	// KindInvalid 表示这手牌不构成合法牌型。
	KindInvalid Kind = iota
	KindSingle
	KindPair
	KindTriple
	KindTripleWithSingle
	KindTripleWithPair
	KindStraight
	KindConsecutivePairs
	KindPlane
	KindPlaneWithSingles
	KindPlaneWithPairs
	KindFourWithTwo
	KindFourWithTwoPairs
	KindBomb
	KindRocket
)

// String 返回中文名，日志、回放和前端提示都直接用这一份。
func (k Kind) String() string {
	switch k {
	case KindSingle:
		return "单张"
	case KindPair:
		return "对子"
	case KindTriple:
		return "三张"
	case KindTripleWithSingle:
		return "三带一"
	case KindTripleWithPair:
		return "三带二"
	case KindStraight:
		return "顺子"
	case KindConsecutivePairs:
		return "连对"
	case KindPlane:
		return "飞机"
	case KindPlaneWithSingles:
		return "飞机带单"
	case KindPlaneWithPairs:
		return "飞机带对"
	case KindFourWithTwo:
		return "四带二"
	case KindFourWithTwoPairs:
		return "四带两对"
	case KindBomb:
		return "炸弹"
	case KindRocket:
		return "王炸"
	}
	return "无效牌型"
}

// Code 返回给前端用的稳定英文标识。
//
// 协议里不能用中文：文案随时会改，前端也不该按中文做分支；也不能直接用
// Kind 的整数值——那等于让前端背一份「4 是三带一」的对照表，将来插一种
// 牌型就全错位。日志与报错文案仍走 String()。
func (k Kind) Code() string {
	switch k {
	case KindSingle:
		return "single"
	case KindPair:
		return "pair"
	case KindTriple:
		return "triple"
	case KindTripleWithSingle:
		return "triple_single"
	case KindTripleWithPair:
		return "triple_pair"
	case KindStraight:
		return "straight"
	case KindConsecutivePairs:
		return "consecutive_pairs"
	case KindPlane:
		return "plane"
	case KindPlaneWithSingles:
		return "plane_single"
	case KindPlaneWithPairs:
		return "plane_pair"
	case KindFourWithTwo:
		return "four_two"
	case KindFourWithTwoPairs:
		return "four_two_pair"
	case KindBomb:
		return "bomb"
	case KindRocket:
		return "rocket"
	}
	return "invalid"
}

// MarshalJSON 让 Kind 在协议里长成英文码。无效牌型也照常输出 "invalid"，
// 前端拿到就知道这手牌不合法，不用再判断字段缺不缺。
func (k Kind) MarshalJSON() ([]byte, error) {
	return json.Marshal(k.Code())
}

// UnmarshalJSON 只认英文码，认不出就报错。
//
// 对端（用例里的客户端、回放数据）拿到的是 MarshalJSON 的输出，原样送回来
// 就能解；反过来用整数值也接受的话，「4」到底是不是三带一就没人说得清了。
func (k *Kind) UnmarshalJSON(data []byte) error {
	var code string
	if err := json.Unmarshal(data, &code); err != nil {
		return err
	}
	for candidate := KindInvalid; candidate <= KindRocket; candidate++ {
		if candidate.Code() == code {
			*k = candidate
			return nil
		}
	}
	return fmt.Errorf("engine: 不认识的牌型 %q", code)
}

// Pattern 是一手牌的判定结果。
//
// Main 表示主牌有多长：顺子是张数、连对是对数、飞机是三张的组数，
// 单张/对子/三张/四带二/炸弹固定为 1。比大小时要求 Kind 与 Main 都相同，
// 所以 5 张的顺子压不了 6 张的顺子。
// High 是主牌里最大的那个 Value，同型同长时只比它。
type Pattern struct {
	// Kind 序列化成英文码，见 Kind.MarshalJSON。
	Kind Kind `json:"kind"`
	// Main 是主牌长度：顺子按张数、连对按对数、飞机按三张的组数。
	Main int `json:"main"`
	// High 是比大小用的那一项：单张/对子/三张是点数，顺子与连对是末值。
	High int `json:"high"`
	// Cards 是这手牌本身，前端照着原样画到桌上。
	Cards []Card `json:"cards"`
}

// Beats 判断 p 能不能压过场上已有的 last。
//
// 没人出过牌时由上家领出（自由出牌），那种情况不要调这个方法：
// 零值 Pattern 的 Kind 是 KindInvalid，这里一律返回 false。
func (p Pattern) Beats(last Pattern) bool {
	if p.Kind == KindInvalid || last.Kind == KindInvalid {
		return false
	}
	// 王炸最大，压得住任何牌，也没有东西压得住它。
	if p.Kind == KindRocket {
		return true
	}
	if last.Kind == KindRocket {
		return false
	}
	// 炸弹能压一切非炸弹；炸弹之间比点数（同为炸弹时 Main 都是 1）。
	if p.Kind == KindBomb && last.Kind != KindBomb {
		return true
	}
	if last.Kind == KindBomb && p.Kind != KindBomb {
		return false
	}
	// 其余牌型必须同型同长，再比点数。
	if p.Kind != last.Kind {
		return false
	}
	if p.Main != last.Main {
		return false
	}
	return p.High > last.High
}

// Parse 判定一手牌是什么牌型。ok=false 表示这手牌不合法，调用方应当拒绝出牌。
//
// cards 的顺序无所谓：内部会复制一份再排，不会改动调用方的切片
// （传进来的多半是玩家手牌，改了就乱了）。
func Parse(cards []Card) (Pattern, bool) {
	if len(cards) == 0 {
		return Pattern{}, false
	}

	// 先排序并校验点数范围，后面所有判断都假设输入是「从小到大、点数合法」。
	sorted := make([]Card, len(cards))
	copy(sorted, cards)
	sortCards(sorted)
	for i := range sorted {
		if sorted[i].Rank < 1 || sorted[i].Rank > 15 {
			return Pattern{}, false
		}
	}
	order, counts := countValues(sorted)
	total := len(sorted)

	// 王炸要最先判：它两张点数不同，任何「同点数」分支都会把它拒掉。
	if total == 2 && counts[14] == 1 && counts[15] == 1 {
		return Pattern{Kind: KindRocket, Main: 1, High: 15, Cards: sorted}, true
	}
	// 炸弹必须排在四带二之前：四张牌只可能是炸弹。
	if total == 4 && len(order) == 1 {
		return Pattern{Kind: KindBomb, Main: 1, High: order[0], Cards: sorted}, true
	}
	if total == 1 {
		return Pattern{Kind: KindSingle, Main: 1, High: order[0], Cards: sorted}, true
	}
	if total == 2 && len(order) == 1 {
		return Pattern{Kind: KindPair, Main: 1, High: order[0], Cards: sorted}, true
	}
	if total == 3 && len(order) == 1 {
		return Pattern{Kind: KindTriple, Main: 1, High: order[0], Cards: sorted}, true
	}

	// 下面这几支按「先具体后一般」排列，顺序不能随意调换。
	// 三带一 / 三带二：只有两种点数。
	if len(order) == 2 {
		if pattern, ok := parseTripleWith(order, counts); ok {
			pattern.Cards = sorted
			return pattern, true
		}
	}
	// 顺子 / 连对 / 飞机（不带翅膀）：所有点数出现次数相同且连续。
	if pattern, ok := parseUniformRun(order, counts, total); ok {
		pattern.Cards = sorted
		return pattern, true
	}
	// 四带二 / 四带两对。
	if pattern, ok := parseFourWith(order, counts, total); ok {
		pattern.Cards = sorted
		return pattern, true
	}
	// 飞机带翅膀：主牌是连续的三张，剩下的牌按组数配齐。
	if pattern, ok := parsePlaneWithWings(order, counts, total); ok {
		pattern.Cards = sorted
		return pattern, true
	}
	return Pattern{}, false
}

// countValues 统计每个点数出现几次，同时返回升序的点数列表。
//
// 点数列表单独返回是因为 map 的遍历顺序随机，后面判断连续段必须按顺序看。
func countValues(cards []Card) ([]int, map[int]int) {
	counts := make(map[int]int, len(cards))
	order := make([]int, 0, len(cards))
	for _, card := range cards {
		if counts[card.Value] == 0 {
			order = append(order, card.Value)
		}
		counts[card.Value]++
	}
	return order, counts
}

// parseTripleWith 判三带一与三带二。调用前已经确认只有两种点数。
func parseTripleWith(order []int, counts map[int]int) (Pattern, bool) {
	triple := 0
	rest := 0
	for _, value := range order {
		if counts[value] == 3 {
			triple = value
			continue
		}
		rest = value
	}
	// 两种点数都是三张（333444）时 rest 仍是 0，交给飞机去判。
	if triple == 0 || rest == 0 {
		return Pattern{}, false
	}
	switch counts[rest] {
	case 1:
		return Pattern{Kind: KindTripleWithSingle, Main: 1, High: triple}, true
	case 2:
		return Pattern{Kind: KindTripleWithPair, Main: 1, High: triple}, true
	}
	return Pattern{}, false
}

// parseUniformRun 判顺子、连对、飞机（不带翅膀）。
//
// 三者共同点是「每个点数出现次数相同」，差别只在次数与最短长度：
// 一次是顺子（至少 5 张）、两次是连对（至少 3 对）、三次是飞机（至少 2 组）。
func parseUniformRun(order []int, counts map[int]int, total int) (Pattern, bool) {
	per := counts[order[0]]
	for _, value := range order {
		if counts[value] != per {
			return Pattern{}, false
		}
	}
	// 顺子/连对/飞机的主牌不能带 2 和大小王：它们的 Value 是 13 以上，
	// 而这一段的合法上限是 A（12）。真实规则里 2 不能接在 A 后面。
	if order[len(order)-1] > 12 {
		return Pattern{}, false
	}
	if !consecutive(order) {
		return Pattern{}, false
	}

	high := order[len(order)-1]
	switch per {
	case 1:
		if total < 5 {
			return Pattern{}, false
		}
		return Pattern{Kind: KindStraight, Main: total, High: high}, true
	case 2:
		if len(order) < 3 {
			return Pattern{}, false
		}
		return Pattern{Kind: KindConsecutivePairs, Main: len(order), High: high}, true
	case 3:
		if len(order) < 2 {
			return Pattern{}, false
		}
		return Pattern{Kind: KindPlane, Main: len(order), High: high}, true
	}
	return Pattern{}, false
}

// parseFourWith 判四带二与四带两对。
//
// 带的两张允许是一对（多数规则都放行），但「四张 + 四张」不算：
// 44445555 既不是炸弹也不是四带二，直接判非法。
func parseFourWith(order []int, counts map[int]int, total int) (Pattern, bool) {
	quad := 0
	for _, value := range order {
		if counts[value] != 4 {
			continue
		}
		if quad != 0 {
			return Pattern{}, false
		}
		quad = value
	}
	if quad == 0 {
		return Pattern{}, false
	}

	rest := total - 4
	if rest == 2 {
		return Pattern{Kind: KindFourWithTwo, Main: 1, High: quad}, true
	}
	if rest != 4 {
		return Pattern{}, false
	}
	// 带两对：炸弹之外必须正好两种点数、各两张。
	pairs := 0
	for _, value := range order {
		if value == quad {
			continue
		}
		if counts[value] != 2 {
			return Pattern{}, false
		}
		pairs++
	}
	if pairs != 2 {
		return Pattern{}, false
	}
	return Pattern{Kind: KindFourWithTwoPairs, Main: 1, High: quad}, true
}

// parsePlaneWithWings 判飞机带单与飞机带对。
//
// 主牌只认「恰好三张」的点数：四张不拆，否则 33334444 也能算两连飞机，
// 与炸弹的边界就糊了。翅膀张数必须与组数对上——n 组配 n 张单，或者 n 组配 n 对。
//
// 长度对上之后还要确认点数连续，所以从长到短、从大往小试：
// 333444555 666 这种四组连着的，应该判成「飞机四组」而不是「三组 + 三张翅膀」。
func parsePlaneWithWings(order []int, counts map[int]int, total int) (Pattern, bool) {
	triples := make([]int, 0, len(order))
	for _, value := range order {
		if counts[value] == 3 {
			triples = append(triples, value)
		}
	}
	if len(triples) < 2 {
		return Pattern{}, false
	}

	for length := len(triples); length >= 2; length-- {
		for start := len(triples) - length; start >= 0; start-- {
			run := triples[start : start+length]
			if !consecutive(run) {
				continue
			}
			// 与顺子同一条限制：飞机的主牌不能带 2 和大小王。
			if run[len(run)-1] > 12 {
				continue
			}
			wings := total - 3*length
			if wings == length {
				return Pattern{Kind: KindPlaneWithSingles, Main: length, High: run[len(run)-1]}, true
			}
			if wings == 2*length && wingsArePairs(order, counts, run) {
				return Pattern{Kind: KindPlaneWithPairs, Main: length, High: run[len(run)-1]}, true
			}
		}
	}
	return Pattern{}, false
}

// wingsArePairs 检查翅膀是否正好是若干对：除了主牌用掉的三张之外，每个点数都恰好两张。
func wingsArePairs(order []int, counts map[int]int, run []int) bool {
	inRun := make(map[int]bool, len(run))
	for _, value := range run {
		inRun[value] = true
	}
	for _, value := range order {
		if inRun[value] {
			continue
		}
		if counts[value] != 2 {
			return false
		}
	}
	return true
}

// consecutive 判断升序点数序列是否首尾连续。
func consecutive(values []int) bool {
	for i := 1; i < len(values); i++ {
		if values[i] != values[i-1]+1 {
			return false
		}
	}
	return true
}
