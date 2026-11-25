package engine

import "fmt"

// Trick 是一局里「谁出牌、压没压住」的状态机，从地主先手开始，直到有人出完手牌。
//
// 它自己持有各家手牌：出牌时直接从手里扣，扣空了就是这局结束。这样上层不用
// 各自实现一遍「这张牌到底在不在他手里」，回放也能拿同一份快照对上。
// 时钟、超时、AI 都不在这里，那些属于对局调度，和「这一手能不能出」无关。
type Trick struct {
	seats    int
	hands    [][]Card
	plays    []int
	current  int
	lastSeat int
	last     Pattern
	passes   int
	bombs    int
	over     bool
	winner   int
}

// TrickView 是给前端与回放用的快照。Counts 是每家剩几张，前端照着画牌背。
type TrickView struct {
	// Current 是现在该谁出牌。
	Current int `json:"current"`
	// Free 表示场上没有待压的牌，当前这家可以随便出。
	Free bool `json:"free"`
	// LastSeat 是场上这手牌的出牌人，-1 表示空场。
	LastSeat int `json:"last_seat"`
	// Last 是场上要压的那手牌，空场时为 nil。
	Last *Pattern `json:"last,omitempty"`
	// Passes 是这手牌之后连续过牌的人数。
	Passes int `json:"passes"`
	// Counts 是每家剩余手牌张数。
	Counts []int `json:"counts"`
	// Plays 是每家出过几手牌（过牌不算），结算时判春天用。
	Plays []int `json:"plays"`
	// Bombs 是这一局出过的炸弹数，王炸也算一个。
	Bombs int `json:"bombs"`
	// Over 表示这局已经有人出完。
	Over bool `json:"over"`
	// Winner 是赢家座位，未结束时为 -1。
	Winner int `json:"winner"`
}

// NewTrick 开始出牌阶段。hands 是各家手牌（地主已经并过底牌），first 是第一个
// 出牌的人，按规则是地主。
//
// 内部自己拷一份手牌：调用方那份还要留着（算牌、回放、断线重连都对不上号），
// 不能被逐张扣掉。
func NewTrick(hands [][]Card, first int) (*Trick, error) {
	seats := len(hands)
	if seats < MinPlayers || seats > MaxPlayers {
		return nil, fmt.Errorf("engine: 出牌人数必须在 %d~%d 之间，收到 %d", MinPlayers, MaxPlayers, seats)
	}
	if first < 0 || first >= seats {
		return nil, fmt.Errorf("engine: 先手座位 %d 越界（共 %d 人）", first, seats)
	}
	for seat := 0; seat < seats; seat++ {
		if len(hands[seat]) == 0 {
			return nil, fmt.Errorf("engine: %d 号位开局没有手牌", seat)
		}
	}

	copied := make([][]Card, seats)
	for seat := 0; seat < seats; seat++ {
		hand := make([]Card, len(hands[seat]))
		copy(hand, hands[seat])
		sortCards(hand)
		copied[seat] = hand
	}
	return &Trick{
		seats:    seats,
		hands:    copied,
		plays:    make([]int, seats),
		current:  first,
		lastSeat: -1,
		winner:   -1,
	}, nil
}

// Play 让 seat 出 cards。
//
// 校验顺序是：这局还没结束 → 轮到他 → 牌都在手里 → 牌型合法 → 能压过场上的牌。
// 任何一步不过都原样返回错误、不改状态，客户端可以改完重试，不会把轮次弄乱。
func (t *Trick) Play(seat int, cards []Card) error {
	if t.over {
		return fmt.Errorf("%w：%d 号位不能再出牌", ErrHandOver, seat)
	}
	if seat != t.current {
		return fmt.Errorf("%w：现在轮到 %d 号位出牌，%d 号位不能出", ErrNotYourTurn, t.current, seat)
	}
	if len(cards) == 0 {
		return fmt.Errorf("%w：不想出请过牌", ErrEmptyPlay)
	}

	rest, err := removeCards(t.hands[seat], cards)
	if err != nil {
		return err
	}
	pattern, ok := Parse(cards)
	if !ok {
		return fmt.Errorf("%w：这 %d 张牌不成牌型", ErrBadPattern, len(cards))
	}
	// 空场时随便出什么合法牌型，有牌就得压过去。
	if t.lastSeat >= 0 {
		if !pattern.Beats(t.last) {
			return fmt.Errorf("%w：%s 压不过场上的%s", ErrTooSmall, pattern.Kind, t.last.Kind)
		}
	}

	t.hands[seat] = rest
	t.plays[seat]++
	// 炸弹与王炸都算一手翻倍，这里只累计个数，倍数留给结算算。
	if pattern.Kind == KindBomb || pattern.Kind == KindRocket {
		t.bombs++
	}
	t.last = pattern
	t.lastSeat = seat
	t.passes = 0

	if len(rest) == 0 {
		t.over = true
		t.winner = seat
		return nil
	}
	t.current = (seat + 1) % t.seats
	return nil
}

// Pass 让 seat 过牌。
//
// 领出的人不能过：场上没牌的时候「过」等于什么都不做，这局会卡死。
func (t *Trick) Pass(seat int) error {
	if t.over {
		return fmt.Errorf("%w：%d 号位不能过牌", ErrHandOver, seat)
	}
	if seat != t.current {
		return fmt.Errorf("%w：现在轮到 %d 号位，%d 号位不能过", ErrNotYourTurn, t.current, seat)
	}
	if t.lastSeat < 0 {
		return fmt.Errorf("%w：场上还是空的", ErrCannotPass)
	}

	t.passes++
	// 除出牌人之外都过了，这手牌作废，回到出牌人重新领出。
	if t.passes >= t.seats-1 {
		t.current = t.lastSeat
		t.lastSeat = -1
		t.last = Pattern{}
		t.passes = 0
		return nil
	}
	t.current = (seat + 1) % t.seats
	return nil
}

// Hand 返回 seat 的手牌拷贝。AI 算牌与断线重连都要读，但谁也改不到内部那份。
func (t *Trick) Hand(seat int) []Card {
	hand := make([]Card, len(t.hands[seat]))
	copy(hand, t.hands[seat])
	return hand
}

// Plays 返回 seat 出过几手牌，过牌不算。结算判春天与反春天靠它。
func (t *Trick) Plays(seat int) int {
	return t.plays[seat]
}

// Bombs 返回这一局出过的炸弹数，王炸也算一个。
func (t *Trick) Bombs() int {
	return t.bombs
}

// Over 表示已经有人出完手牌。
func (t *Trick) Over() bool {
	return t.over
}

// Winner 返回赢家座位。没结束时 ok 为 false。
func (t *Trick) Winner() (seat int, ok bool) {
	if !t.over {
		return -1, false
	}
	return t.winner, true
}

// Snapshot 返回一份可安全外发的快照。Last 与 Counts 都是新切片，
// 调用方拿去改不会动到状态机内部。
func (t *Trick) Snapshot() TrickView {
	counts := make([]int, t.seats)
	plays := make([]int, t.seats)
	for seat := 0; seat < t.seats; seat++ {
		counts[seat] = len(t.hands[seat])
		plays[seat] = t.plays[seat]
	}
	view := TrickView{
		Current:  t.current,
		Free:     t.lastSeat < 0,
		LastSeat: t.lastSeat,
		Passes:   t.passes,
		Counts:   counts,
		Plays:    plays,
		Bombs:    t.bombs,
		Over:     t.over,
		Winner:   t.winner,
	}
	if t.lastSeat >= 0 {
		last := t.last
		last.Cards = make([]Card, len(t.last.Cards))
		copy(last.Cards, t.last.Cards)
		view.Last = &last
	}
	return view
}

// removeCards 从 hand 里扣掉 cards，返回扣完的新切片。
//
// 按点数 + 花色逐张匹配：两副牌时同一张牌可能出现两次，只按点数找会扣错那张。
func removeCards(hand []Card, cards []Card) ([]Card, error) {
	rest := make([]Card, len(hand))
	copy(rest, hand)
	for _, play := range cards {
		idx := -1
		for i := range rest {
			if rest[i].Rank == play.Rank && rest[i].Suit == play.Suit {
				idx = i
				break
			}
		}
		if idx < 0 {
			return nil, fmt.Errorf("%w：手里没有 %s 这张牌", ErrNotInHand, play)
		}
		rest = append(rest[:idx], rest[idx+1:]...)
	}
	return rest, nil
}
