package engine

// 这个文件是规则 AI：给它自己的手牌和场上局势，回一手牌或者过。
//
// 它只用公开信息——自己的手牌、场上待压的牌、各家剩几张、谁是地主——
// 不偷看别人的牌，所以和真人坐在同一张桌子上也成立。
//
// 定位是「不卡死、不送分、像个人」：托管、2 人房补位、提示按钮都用它。
// 要打得更精，得换 DouZero 那类模型，那是另一套服务，不在这里。

// Situation 是 AI 决策需要的全部信息。
type Situation struct {
	// Hand 是自己的手牌。
	Hand []Card `json:"hand"`
	// Last 是场上待压的牌，nil 表示自由出牌（自己领出）。
	Last *Pattern `json:"last,omitempty"`
	// LastSeat 是场上这手牌是谁出的，-1 表示空场。
	LastSeat int `json:"last_seat"`
	// Seat 是自己坐几号位。
	Seat int `json:"seat"`
	// Landlord 是地主座位，用来判断谁是队友。
	Landlord int `json:"landlord"`
	// Counts 是各家剩余手牌张数，按座位排。
	Counts []int `json:"counts"`
}

// Decision 是 AI 的决定。Pass 为真时 Cards 为空。
type Decision struct {
	Cards []Card `json:"cards,omitempty"`
	Pass  bool   `json:"pass"`
}

// pass 是一个「不要」的决定。
func pass() Decision {
	return Decision{Pass: true}
}

// play 是一个「出这些牌」的决定。
func play(cards []Card) Decision {
	return Decision{Cards: cards}
}

// SituationOf 从对局状态里取一份 seat 视角的决策输入。
// 只读公开信息：自己的手牌、场上的牌、各家剩几张。
func SituationOf(t *Trick, seat, landlord int) Situation {
	view := t.Snapshot()
	return Situation{
		Hand:     t.Hand(seat),
		Last:     view.Last,
		LastSeat: view.LastSeat,
		Seat:     seat,
		Landlord: landlord,
		Counts:   view.Counts,
	}
}

// Decide 按规则给出一手牌。返回的牌一定在手里，且一定压得过场上的牌；
// 场上为空时一定返回非空（领出方必须出牌）。
func Decide(s Situation) Decision {
	groups := groupHand(s.Hand)
	if len(groups) == 0 {
		return pass()
	}
	if s.Last == nil || s.Last.Kind == KindInvalid {
		return lead(groups, s)
	}
	return follow(groups, s)
}

// lead 决定领出什么牌。
//
// 顺序是「先把散牌甩掉，再动成体系的牌」：整手能出完就出完，否则依次找
// 散牌单张、顺子、连对、飞机、对子、三张，最后才拆牌或动炸弹。
// 顺子排在单张之后、对子之前：散牌先走一张不亏，而五张一起走比先甩一对快。
func lead(groups []group, s Situation) Decision {
	if cards := wholeHand(s.Hand); cards != nil {
		return play(cards)
	}
	// 同时拿着大小王时别把王炸拆成两张单牌；手牌只剩这两张时另说。
	keepRocket := len(s.Hand) > 2 && rocketCards(groups) != nil

	// 1. 散牌单张：最不值钱的一手，先甩掉。
	for _, g := range groups {
		if len(g.cards) != 1 {
			continue
		}
		if keepRocket && (g.value == 14 || g.value == 15) {
			continue
		}
		return play([]Card{g.cards[0]})
	}
	// 2. 顺子、连对、飞机：一次走得多，先走掉。
	if cards := findRun(groups, 1, 5, 0, true); cards != nil {
		return play(cards)
	}
	if cards := findRun(groups, 2, 3, 0, true); cards != nil {
		return play(cards)
	}
	if cards := findRun(groups, 3, 2, 0, true); cards != nil {
		return play(cards)
	}
	// 3. 对子与三张。三张不带翅膀：先把三条走出去，翅膀留给后面的对子。
	for _, g := range groups {
		if len(g.cards) == 2 {
			return play(append([]Card(nil), g.cards...))
		}
	}
	for _, g := range groups {
		if len(g.cards) == 3 {
			return play(append([]Card(nil), g.cards...))
		}
	}
	// 4. 只剩炸弹这类牌：出最小的一颗，留着也不会更值钱。
	// 王炸不会走到这里：两张一张牌时 wholeHand 已经出完，单张王算散牌。
	if cards := smallestBomb(groups, 0); cards != nil {
		return play(cards)
	}
	// 5. 兜底：出最小的那张牌。
	//
	// 上面的分支已经把「有散牌 / 有成对 / 有三条 / 有炸弹」都覆盖了，只剩
	// 「小王和大王各一张、且手牌不止这两张」这一种——那时整局已经出完，
	// 走的是 wholeHand。这里的 return 是为了让函数有确定的返回路径。
	return play([]Card{groups[0].cards[0]})
}

// follow 决定跟牌还是过。
func follow(groups []group, s Situation) Decision {
	last := *s.Last

	// 队友出的牌先让：农民互相压只会把自己的牌拆散。能一手走完时例外。
	if s.teammateAt(s.LastSeat) && !canFinishNow(s, last) {
		return pass()
	}

	// 王炸留着整出：先看不用王能不能压住，压不住再交给炸弹那段权衡。
	beatGroups := groups
	if len(s.Hand) > 2 && rocketCards(groups) != nil {
		beatGroups = groupsWithoutJokers(groups)
	}
	if cards := smallestBeat(beatGroups, last); cards != nil {
		return play(cards)
	}
	if cards := bombToKeepControl(groups, s, last); cards != nil {
		return play(cards)
	}
	return pass()
}

// canFinishNow 判断整手牌能不能一次压过 last，也就是这一手就赢。
func canFinishNow(s Situation, last Pattern) bool {
	pattern, ok := Parse(s.Hand)
	if !ok {
		return false
	}
	return pattern.Beats(last)
}

// bombToKeepControl 决定要不要动炸弹与王炸。
//
// 只在两种情况下用：这一手打完就赢，或者敌对一方最少只剩两张牌。
// 其它时候宁可过：炸弹会把倍数翻上去，替对手把分做大不划算。
func bombToKeepControl(groups []group, s Situation, last Pattern) []Card {
	// 王炸压不住任何牌，场上就是王炸时只能过。
	if last.Kind == KindRocket {
		return nil
	}
	high := 0
	if last.Kind == KindBomb {
		high = last.High
	}
	bomb := smallestBomb(groups, high)
	rocket := rocketCards(groups)

	// 打完就赢，挑最小的那颗下手。
	if bomb != nil && len(bomb) == len(s.Hand) {
		return bomb
	}
	if rocket != nil && len(rocket) == len(s.Hand) {
		return rocket
	}
	if s.enemyMinCount() > 2 {
		return nil
	}
	if bomb != nil {
		return bomb
	}
	return rocket
}

// isEnemy 判断 seat 是不是对手：地主与所有农民互为对手，农民之间是队友。
// 传自己的座位或 -1 时返回 false。
func (s Situation) isEnemy(seat int) bool {
	if seat < 0 || seat == s.Seat {
		return false
	}
	return (s.Seat == s.Landlord) != (seat == s.Landlord)
}

// teammateAt 判断 seat 是不是队友。
func (s Situation) teammateAt(seat int) bool {
	if seat < 0 || seat == s.Seat {
		return false
	}
	return !s.isEnemy(seat)
}

// enemyMinCount 返回敌对一方最少的剩余张数。
// 拿不到座位信息时返回一个大数，调用方据此不会误用炸弹。
func (s Situation) enemyMinCount() int {
	smallest := -1
	for seat, count := range s.Counts {
		if !s.isEnemy(seat) {
			continue
		}
		if smallest < 0 || count < smallest {
			smallest = count
		}
	}
	if smallest < 0 {
		return 99
	}
	return smallest
}
