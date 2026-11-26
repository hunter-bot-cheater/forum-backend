package engine

import "fmt"

// MaxBid 是最高叫分。叫到它就等于直接坐庄，不用再问后面的人。
const MaxBid = 3

// Bidding 是一局开始前的叫地主状态机。
//
// 取最通用的叫分制：按座位顺序每人一次机会，叫的分必须比当前最高分高，
// 也可以不叫（叫 0）。叫到 MaxBid 立刻定地主；一轮走完由最高分者坐庄；
// 一个都不叫就流局，由上层重新洗牌发牌。
//
// 抢地主、加倍这些东西不在这里做：它们改的是倍数，不是「谁是地主」。
// 状态机本身不认时钟也不认随机数，上层拿 Snapshot 广播给三家，
// 谁掉线重连都能照快照接上。
type Bidding struct {
	seats   int
	first   int
	current int
	highest int
	best    int
	bids    []int
	called  int
	over    bool
	redeal  bool
}

// BiddingView 是给前端与回放用的快照，字段都带 json tag，可直接塞进推送帧。
type BiddingView struct {
	// Current 是现在该谁叫。已结束时停在最后叫的那个人身上。
	Current int `json:"current"`
	// Bids 是每人的叫分：-1 还没轮到，0 不叫，1~3 是叫的分。
	Bids []int `json:"bids"`
	// Highest 是当前最高分，0 表示还没人叫。
	Highest int `json:"highest"`
	// Best 是当前最高分的人，-1 表示还没人叫。
	Best int `json:"best"`
	// Over 表示叫地主阶段已结束。
	Over bool `json:"over"`
	// Redeal 表示流局，需要重新洗牌发牌。
	Redeal bool `json:"redeal"`
}

// NewBidding 开叫。first 是第一个叫的人，通常取上一局的赢家，整局还没赢家
// 就随机一个。bids 初始化成 -1，这样前端能分清「没轮到」和「轮到了不叫」。
func NewBidding(seats, first int) (*Bidding, error) {
	if seats < MinPlayers || seats > MaxPlayers {
		return nil, fmt.Errorf("engine: 叫地主人数必须在 %d~%d 之间，收到 %d", MinPlayers, MaxPlayers, seats)
	}
	if first < 0 || first >= seats {
		return nil, fmt.Errorf("engine: 叫地主起始座位 %d 越界（共 %d 人）", first, seats)
	}

	bids := make([]int, seats)
	for i := range bids {
		bids[i] = -1
	}
	return &Bidding{
		seats:   seats,
		first:   first,
		current: first,
		best:    -1,
		bids:    bids,
	}, nil
}

// Bid 记录 seat 叫了 score 分，0 表示不叫。
//
// 三项校验按「轮到谁 → 分值范围 → 够不够大」的顺序做，全部通过才落状态，
// 这样一次非法调用不会把 current 推走，客户端可以原样重试。
func (b *Bidding) Bid(seat, score int) error {
	if b.over {
		return fmt.Errorf("%w：%d 号位的叫分无效", ErrBiddingOver, seat)
	}
	if seat != b.current {
		return fmt.Errorf("%w：现在轮到 %d 号位叫，%d 号位不能叫", ErrNotYourTurn, b.current, seat)
	}
	if score < 0 || score > MaxBid {
		return fmt.Errorf("%w：只能叫 0~%d 分，收到 %d", ErrBadBid, MaxBid, score)
	}
	// 叫分必须严格往上加：等分会让「谁最高」变得有歧义。
	if score != 0 && score <= b.highest {
		return fmt.Errorf("%w：必须高于当前最高分 %d，收到 %d", ErrBidTooLow, b.highest, score)
	}

	b.bids[seat] = score
	b.called++

	if score > b.highest {
		b.highest = score
		b.best = seat
	}
	// 顶分不必再问后面的人，直接定地主。
	if score == MaxBid {
		b.over = true
		return nil
	}
	// 一轮叫完：有人喊过分就由最高分者坐庄。
	if b.called == b.seats {
		b.over = true
		if b.highest == 0 {
			// 两人局没人叫时不流局：单挑只有两个人，重发一轮大概率还是没人叫，
			// 会一直空转。通行的二人斗地主规则是「都不叫则由第一家叫的人做地主」，
			// 底分按 1 分算。
			if b.seats == TwoPlayerSeats {
				b.highest = 1
				b.best = b.first
				b.bids[b.first] = 1
				return nil
			}
			b.redeal = true
		}
		return nil
	}

	b.current = (b.current + 1) % b.seats
	return nil
}

// Over 表示叫地主阶段结束（定出地主或流局）。
func (b *Bidding) Over() bool {
	return b.over
}

// Redeal 表示流局，上层要重新洗牌发牌再叫一轮。
func (b *Bidding) Redeal() bool {
	return b.redeal
}

// Landlord 返回地主座位与底分（地主叫出的最高分）。还没结束或流局时 ok 为 false，
// 调用方据此决定是继续等叫分还是重发。
func (b *Bidding) Landlord() (seat int, base int, ok bool) {
	if !b.over || b.redeal {
		return 0, 0, false
	}
	return b.best, b.highest, true
}

// Snapshot 返回一份可安全外发的快照。Bids 是拷贝，调用方改它不会污染状态机。
func (b *Bidding) Snapshot() BiddingView {
	bids := make([]int, len(b.bids))
	copy(bids, b.bids)
	return BiddingView{
		Current: b.current,
		Bids:    bids,
		Highest: b.highest,
		Best:    b.best,
		Over:    b.over,
		Redeal:  b.redeal,
	}
}

// TakeBottom 把底牌并进地主手牌并重新排序。
//
// 只在叫地主分出结果后调用一次。返回新切片而不是原地追加：调用方手里那份
// 原始手牌还要留着算牌（比如回放里的「发牌后」快照），不能被底牌污染。
func TakeBottom(hand []Card, bottom []Card) []Card {
	merged := make([]Card, 0, len(hand)+len(bottom))
	merged = append(merged, hand...)
	merged = append(merged, bottom...)
	sortCards(merged)
	return merged
}
