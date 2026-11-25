package engine

// 这个文件负责「手里有哪些牌能出」。AI 决策与前端提示按钮都从这里取材：
// 给定场上待压的牌，返回一手能压住的最小牌型。
//
// 所有查找都建立在「按点数分组」之上：同一点数的牌归成一组、组内按花色排好，
// 取前几张就是同点数里最省的一手。这样不用枚举子集，也不会有重复方案。

// 连续牌型的取值上下限。3 是最小（Value 1），A 是最大（Value 12）。
// 2 与大小王的 Value 在 13 以上，规则里不能进顺子/连对/飞机，所以不设上限。
const (
	minRunValue = 1
	maxRunValue = 12
)

// group 是同一点数的牌。组内顺序沿用 sortCards，所以 cards[:n] 就是最小 n 张。
type group struct {
	value int
	cards []Card
}

// groupHand 把一手牌按点数归组，组按点数从小到大排列。
// 入参不会被改动：AI 拿到的是 Trick.Hand 的拷贝，但改坏了调用方那份一样是 bug。
func groupHand(hand []Card) []group {
	sorted := make([]Card, len(hand))
	copy(sorted, hand)
	sortCards(sorted)

	groups := make([]group, 0, len(sorted))
	for _, card := range sorted {
		if n := len(groups); n > 0 && groups[n-1].value == card.Value {
			groups[n-1].cards = append(groups[n-1].cards, card)
			continue
		}
		groups = append(groups, group{value: card.Value, cards: []Card{card}})
	}
	return groups
}

// findRun 找一段连续点数、每点至少 per 张、长度为 length、末值大于 high 的牌。
//
// per 是每个点数要几张：顺子 1、连对 2、飞机 3。永远从末值最小的那头开始试，
// 所以拿到的就是能压过 high 的最小一段；返回 nil 表示这段凑不出来。
//
// avoidBombs 为真时跳过有四张以上的组：拆炸弹去凑顺子不划算，留着更值钱。
func findRun(groups []group, per, length, high int, avoidBombs bool) []Card {
	// 先把「能提供 per 张的点数」建成索引，避免每次都线性翻一遍组。
	usable := make(map[int]int, len(groups))
	for i, g := range groups {
		if len(g.cards) < per {
			continue
		}
		if avoidBombs && len(g.cards) >= 4 {
			continue
		}
		usable[g.value] = i
	}

	for top := high + 1; top <= maxRunValue; top++ {
		start := top - length + 1
		if start < minRunValue {
			continue
		}
		cards := make([]Card, 0, per*length)
		complete := true
		for value := start; value <= top; value++ {
			index, ok := usable[value]
			if !ok {
				complete = false
				break
			}
			cards = append(cards, groups[index].cards[:per]...)
		}
		if complete {
			return cards
		}
	}
	return nil
}

// takeN 取同点数的 n 张，点数必须大于 high。
//
// 两趟：先找「正好 n 张」的组，这样不会把三张拆成一对、也不会动四张；
// 第二趟才允许从更多张的组里取，avoidBombs 为真时跳过四张以上的组。
func takeN(groups []group, n, high int, avoidBombs bool) []Card {
	for _, g := range groups {
		if g.value <= high || len(g.cards) != n {
			continue
		}
		return append([]Card(nil), g.cards[:n]...)
	}
	for _, g := range groups {
		if g.value <= high || len(g.cards) < n {
			continue
		}
		if avoidBombs && len(g.cards) >= 4 {
			continue
		}
		return append([]Card(nil), g.cards[:n]...)
	}
	return nil
}

// pickSingles 挑 n 张单牌当翅膀（三带一、飞机带单、四带二都要用）。
//
// 三轮取牌，代价从小到大：先拿只有一张的散牌，再整对拿，最后才从三张里拆。
// 四张以上的组一律不碰：留一颗炸弹比多带一个翅膀值钱。
// skip 是已经当主牌用掉的点数，同一个点数不能既算主牌又算翅膀。
func pickSingles(groups []group, n int, skip map[int]bool) []Card {
	picked := make([]Card, 0, n)
	for _, per := range []int{1, 2, 3} {
		if len(picked) >= n {
			break
		}
		for _, g := range groups {
			if len(picked) >= n {
				break
			}
			if skip[g.value] || len(g.cards) >= 4 || len(g.cards) != per {
				continue
			}
			// 需要的张数可能比这一组少（比如凑最后一个翅膀），按需截断。
			take := len(g.cards)
			if rest := n - len(picked); take > rest {
				take = rest
			}
			picked = append(picked, g.cards[:take]...)
		}
	}
	if len(picked) < n {
		return nil
	}
	return picked
}

// pickPairs 挑 n 对翅膀（三带二、飞机带对、四带两对要用）。
//
// 先拿正好两张的组，再从三张里拆一对；四张以上不碰，理由同 pickSingles。
func pickPairs(groups []group, n int, skip map[int]bool) []Card {
	picked := make([]Card, 0, 2*n)
	for _, per := range []int{2, 3} {
		for _, g := range groups {
			if len(picked) >= 2*n {
				return picked
			}
			if skip[g.value] || len(g.cards) != per {
				continue
			}
			picked = append(picked, g.cards[:2]...)
		}
	}
	if len(picked) < 2*n {
		return nil
	}
	return picked
}

// smallestBeat 返回能压过 last 的最小一手同型牌，压不住返回 nil。
//
// 这里只做「同型同长」的压制，不产生炸弹与王炸：它们是独立的牌型，
// 用不用由调用方按局势决定（炸弹留着通常比压一手普通牌值钱）。
func smallestBeat(groups []group, last Pattern) []Card {
	switch last.Kind {
	case KindSingle:
		return takeN(groups, 1, last.High, true)
	case KindPair:
		return takeN(groups, 2, last.High, true)
	case KindTriple:
		return takeN(groups, 3, last.High, true)
	case KindTripleWithSingle:
		return tripleWithWings(groups, last, false)
	case KindTripleWithPair:
		return tripleWithWings(groups, last, true)
	case KindStraight:
		return findRun(groups, 1, last.Main, last.High, true)
	case KindConsecutivePairs:
		return findRun(groups, 2, last.Main, last.High, true)
	case KindPlane:
		return findRun(groups, 3, last.Main, last.High, true)
	case KindPlaneWithSingles:
		return planeWithWings(groups, last, false)
	case KindPlaneWithPairs:
		return planeWithWings(groups, last, true)
	case KindFourWithTwo:
		return fourWithWings(groups, last, false)
	case KindFourWithTwoPairs:
		return fourWithWings(groups, last, true)
	}
	// 炸弹与王炸压不住同样大小的炸弹之外没有别的同型可找，交回调用方。
	return nil
}

// tripleWithWings 拼三带一 / 三带二：先找能压过 last 的最小三张，再配翅膀。
func tripleWithWings(groups []group, last Pattern, pairs bool) []Card {
	core := takeN(groups, 3, last.High, true)
	if core == nil {
		return nil
	}
	skip := map[int]bool{core[0].Value: true}
	var wings []Card
	if pairs {
		wings = pickPairs(groups, 1, skip)
	} else {
		wings = pickSingles(groups, 1, skip)
	}
	if wings == nil {
		return nil
	}
	return append(core, wings...)
}

// planeWithWings 拼飞机带单 / 飞机带对。主牌组数必须与 last 相同。
func planeWithWings(groups []group, last Pattern, pairs bool) []Card {
	core := findRun(groups, 3, last.Main, last.High, true)
	if core == nil {
		return nil
	}
	skip := make(map[int]bool, last.Main)
	for _, card := range core {
		skip[card.Value] = true
	}

	var wings []Card
	if pairs {
		wings = pickPairs(groups, last.Main, skip)
	} else {
		wings = pickSingles(groups, last.Main, skip)
	}
	if wings == nil {
		return nil
	}
	return append(core, wings...)
}

// fourWithWings 拼四带二 / 四带两对：四张主牌加两单或两对。
func fourWithWings(groups []group, last Pattern, pairs bool) []Card {
	core := takeN(groups, 4, last.High, false)
	if core == nil {
		return nil
	}
	skip := map[int]bool{core[0].Value: true}
	var wings []Card
	if pairs {
		wings = pickPairs(groups, 2, skip)
	} else {
		wings = pickSingles(groups, 2, skip)
	}
	if wings == nil {
		return nil
	}
	return append(core, wings...)
}

// smallestBomb 返回点数大于 high 的最小炸弹，没有则 nil。
// 两副牌里同点数可能有八张，取四张照样是炸弹，还剩四张。
func smallestBomb(groups []group, high int) []Card {
	for _, g := range groups {
		if g.value <= high || len(g.cards) < 4 {
			continue
		}
		return append([]Card(nil), g.cards[:4]...)
	}
	return nil
}

// rocketCards 返回王炸，缺一张或都没缺就返回 nil。
func rocketCards(groups []group) []Card {
	var small, big bool
	for _, g := range groups {
		if g.value == 14 {
			small = true
		}
		if g.value == 15 {
			big = true
		}
	}
	if !small || !big {
		return nil
	}
	// 大小王各一张，直接按 Value 从手里取，保证返回的牌真在手里。
	cards := make([]Card, 0, 2)
	for _, g := range groups {
		if g.value == 14 || g.value == 15 {
			cards = append(cards, g.cards[0])
		}
	}
	return cards
}

// groupsWithoutJokers 去掉大小王。跟牌时先用它找方案，压不住才回头考虑王炸：
// 王炸整出能压任何牌，拆成两张单牌就只是一对普通的大牌。
func groupsWithoutJokers(groups []group) []group {
	out := make([]group, 0, len(groups))
	for _, g := range groups {
		if g.value == 14 || g.value == 15 {
			continue
		}
		out = append(out, g)
	}
	return out
}

// wholeHand 判断整手牌是不是一个合法牌型：是就返回拷贝，能一把走完。
func wholeHand(hand []Card) []Card {
	if _, ok := Parse(hand); !ok {
		return nil
	}
	out := make([]Card, len(hand))
	copy(out, hand)
	return out
}

// Hint 返回能压过 last 的最小一手牌，给前端「提示」按钮用。last 为 nil 时
// 给一个领出建议。压不住时返回 nil，前端据此显示「要不起」。
//
// 与 Decide 的区别：这里不套队友让牌，也不替玩家省炸弹——它只回答
// 「规则上最小能出哪几张」，出不出由玩家自己决定。
func Hint(hand []Card, last *Pattern) []Card {
	if last == nil || last.Kind == KindInvalid {
		return lead(groupHand(hand), Situation{Hand: hand}).Cards
	}

	// 整手能一次走完就先给整手，这是最有用的提示。
	if cards := wholeHand(hand); cards != nil {
		if pattern, ok := Parse(cards); ok && pattern.Beats(*last) {
			return cards
		}
	}

	groups := groupHand(hand)
	if last.Kind == KindRocket {
		return nil
	}
	// 炸弹只能被更大的炸弹或王炸压，这一段 smallestBeat 不管。
	if last.Kind == KindBomb {
		if cards := smallestBomb(groups, last.High); cards != nil {
			return cards
		}
		return rocketCards(groups)
	}

	// 王炸不拆：先在不用王的牌里找最小的一手。
	beatGroups := groups
	if rocketCards(groups) != nil {
		beatGroups = groupsWithoutJokers(groups)
	}
	if cards := smallestBeat(beatGroups, *last); cards != nil {
		return cards
	}
	// 同型压不住时，炸弹与王炸是手里唯一能出的东西，直接提示出来。
	if cards := smallestBomb(groups, 0); cards != nil {
		return cards
	}
	return rocketCards(groups)
}
