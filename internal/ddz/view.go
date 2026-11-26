package ddz

import (
	"time"

	"forum-backend/internal/ddz/engine"
)

// TypeState 是牌桌状态下行。坐下、离开、准备、叫分、出牌、过牌、结算、重开
// 各推一条；前端靠对比前后两份快照决定播什么动画，不另设事件类型。
const TypeState = "state"

// View 是一份按座位裁剪过的牌桌快照。
//
// 裁剪只做一件事：手牌只给本人。其余信息（各家剩几张、场上待压的牌、底牌）
// 本来就是公开的，给全套，前端不用为「我是不是地主」再算一遍。
type View struct {
	TableID  uint  `json:"table_id"`
	Phase    Phase `json:"phase"`
	Capacity int   `json:"capacity"`
	// Seats 是本局实际人数（含机器人补位），准备阶段为 0。
	Seats int `json:"seats"`
	// You 是取这份快照的人坐在几号位，观战为 -1。
	You Seat `json:"you"`
	// Host 表示取这份快照的人是不是房主。改人数只有房主能做，前端据此决定
	// 顶栏那几个按钮是能点还是灰的。
	Host    bool         `json:"host"`
	Round   int          `json:"round"`
	Players []PlayerView `json:"players"`

	// Hand 是自己的手牌，按点数从大到小。别人看不到这一项。
	Hand []engine.Card `json:"hand,omitempty"`
	// Bottom 是底牌。叫地主结束前不下发：提前亮出来等于告诉所有人地主拿了什么。
	Bottom []engine.Card `json:"bottom,omitempty"`

	Bidding *engine.BiddingView `json:"bidding,omitempty"`
	Trick   *engine.TrickView   `json:"trick,omitempty"`
	// Settlement 是这一局的算分结果，打完才有。
	Settlement *engine.Settlement `json:"settlement,omitempty"`

	// TurnEndsIn 是当前这一手还剩多少毫秒超时，机器人回合为 0。
	TurnEndsIn int64 `json:"turn_ends_in"`
}

// PlayerView 是一位玩家在别人眼里的样子。
type PlayerView struct {
	Seat     Seat   `json:"seat"`
	UserID   uint   `json:"user_id"`
	Nickname string `json:"nickname"`
	// Bot 表示这个座位由机器人代打（补位或中途离开）。
	Bot      bool `json:"bot"`
	Ready    bool `json:"ready"`
	Online   bool `json:"online"`
	Landlord bool `json:"landlord"`
	// Count 是剩余手牌张数，前端照着画牌背。
	Count int `json:"count"`
	// Bid 是本局叫分：-1 没轮到，0 不叫，1~3 分值。
	Bid int `json:"bid"`
	// Played 是他最近出的那手牌，过牌时保持原样。
	Played []engine.Card `json:"played,omitempty"`
}

// ChatView 是一条聊天的下行包体。
type ChatView struct {
	Seat     Seat   `json:"seat"`
	UserID   uint   `json:"user_id"`
	Nickname string `json:"nickname"`
	Text     string `json:"text"`
}

// viewLocked 组装 seat 视角的快照。调用方必须持有 t.mu。
func (t *Table) viewLocked(seat Seat) View {
	// 槽位数取房间容量与实际人数的较大者：准备阶段按容量画空位，
	// 三/四人的房间开局补了机器人之后，实际人数就是容量，两者一致。
	slots := t.capacity
	if t.seats > slots {
		slots = t.seats
	}

	players := make([]PlayerView, slots)
	for i := 0; i < slots; i++ {
		players[i] = t.playerViewLocked(i)
	}

	view := View{
		TableID:  t.id,
		Phase:    t.phase,
		Capacity: t.capacity,
		Seats:    t.seats,
		You:      seat,
		Host:     t.hostLocked(seat),
		Round:    t.round,
		Players:  players,
	}

	if seat >= 0 && int(seat) < slots {
		view.Hand = t.handOf(int(seat))
	}
	if t.phase == PhasePlaying || t.phase == PhaseSettled {
		view.Bottom = append([]engine.Card(nil), t.bottom...)
	}
	if t.bidding != nil {
		bidding := t.bidding.Snapshot()
		view.Bidding = &bidding
	}
	if t.trick != nil {
		trick := t.trick.Snapshot()
		view.Trick = &trick
	}
	// 结算结果产生之后不再改动，可以直接引用。
	view.Settlement = t.settle

	if remain := time.Until(t.turnEnds); remain > 0 {
		view.TurnEndsIn = remain.Milliseconds()
	}
	return view
}

// playerViewLocked 组装一个座位的公开信息。空座位返回零值，只有座位号。
func (t *Table) playerViewLocked(index int) PlayerView {
	view := PlayerView{Seat: Seat(index), Bid: -1}
	p := t.players[index]
	if p == nil {
		return view
	}

	view.UserID = p.userID
	view.Nickname = p.nickname
	view.Bot = p.bot
	view.Ready = p.ready
	view.Online = p.conn != nil
	view.Landlord = index == t.landlord
	view.Bid = p.bid
	view.Count = len(t.handOf(index))
	if len(p.played) > 0 {
		view.Played = append([]engine.Card(nil), p.played...)
	}
	return view
}
