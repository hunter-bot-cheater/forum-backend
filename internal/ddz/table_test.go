package ddz

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"forum-backend/internal/ddz/engine"
	"forum-backend/internal/gamekit"
)

// fakeConn 记下收到的每一条下行，用来断言「谁收到了什么」。
type fakeConn struct {
	mu     sync.Mutex
	msgs   []gamekit.Envelope
	closed bool
}

// Send 收下消息。永远返回 true：这些用例不关心背压。
func (c *fakeConn) Send(msg gamekit.Envelope) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return false
	}
	c.msgs = append(c.msgs, msg)
	return true
}

// Close 记下已经关过。
func (c *fakeConn) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
}

// states 取出收到的全部状态帧。
func (c *fakeConn) states() []View {
	c.mu.Lock()
	defer c.mu.Unlock()

	views := make([]View, 0, len(c.msgs))
	for _, msg := range c.msgs {
		if msg.Type != TypeState {
			continue
		}
		view, ok := msg.Data.(View)
		if !ok {
			continue
		}
		views = append(views, view)
	}
	return views
}

// last 取最后一条状态帧。
func (c *fakeConn) last(t *testing.T) View {
	t.Helper()
	views := c.states()
	if len(views) == 0 {
		t.Fatal("没收到任何状态帧")
	}
	return views[len(views)-1]
}

// chats 取出收到的全部聊天。
func (c *fakeConn) chats() []ChatView {
	c.mu.Lock()
	defer c.mu.Unlock()

	out := make([]ChatView, 0)
	for _, msg := range c.msgs {
		if msg.Type != gamekit.TypeChat {
			continue
		}
		chat, ok := msg.Data.(ChatView)
		if !ok {
			continue
		}
		out = append(out, chat)
	}
	return out
}

// newTestTable 建一张时长极长的牌桌。
//
// 读秒与机器人思考都设成一小时：用例要的是「这一步之后状态对不对」，
// 不需要真等定时器；要推进回合就调 fireTurn。
func newTestTable(t *testing.T, capacity int) *Table {
	t.Helper()

	table, err := NewTable(1, capacity, Options{
		BidTimeout:  time.Hour,
		PlayTimeout: time.Hour,
		BotDelay:    time.Hour,
		Seed:        20261125,
	})
	if err != nil {
		t.Fatalf("建桌失败：%v", err)
	}
	t.Cleanup(table.Close)
	return table
}

// seatPlayers 坐下 count 个真人，返回他们的假连接。
func seatPlayers(t *testing.T, table *Table, count int) []*fakeConn {
	t.Helper()

	conns := make([]*fakeConn, count)
	for i := 0; i < count; i++ {
		conn := &fakeConn{}
		seat, err := table.Join(uint(i+1), fmt.Sprintf("玩家%d", i+1), conn)
		if err != nil {
			t.Fatalf("第 %d 个人坐下失败：%v", i+1, err)
		}
		if int(seat) != i {
			t.Fatalf("第 %d 个人应当坐在 %d 号位，实际 %d 号位", i+1, i, seat)
		}
		conns[i] = conn
	}
	return conns
}

// readyAll 让所有在座真人准备。全准备好会自动开局。
//
// 跳机器人：最后一个人准备完就开局了，这时补位的机器人已经在座，
// 再对它调 Ready 会撞上「现在不是准备阶段」。
func readyAll(t *testing.T, table *Table) {
	t.Helper()

	for seat := 0; seat < table.capacity; seat++ {
		p := table.players[seat]
		if p == nil || p.bot {
			continue
		}
		if err := table.Ready(Seat(seat)); err != nil {
			t.Fatalf("%d 号位准备失败：%v", seat, err)
		}
	}
}

// fireTurn 立刻触发当前这一手的定时动作：机器人思考，或真人超时。
//
// 用它代替真等定时器：用例跑得快，也不会因为机器负载漂移。
func fireTurn(table *Table) {
	table.mu.Lock()
	gen := table.turnGen
	table.mu.Unlock()
	table.onTimer(gen)
}

// bidToLandlord 让 seat 叫 score 分，其余人接着不叫，把地主定出来。
//
// 叫到顶分会立刻坐庄，其余分值要等一轮走完，所以不能只调一次 Bid 就假定
// 已经进入出牌阶段。
func bidToLandlord(t *testing.T, table *Table, seat Seat, score int) {
	t.Helper()

	if err := table.Bid(seat, score); err != nil {
		t.Fatalf("%d 号位叫 %d 分失败：%v", seat, score, err)
	}
	for step := 0; step < table.seats; step++ {
		view := table.Snapshot(0)
		if view.Phase != PhaseBidding {
			return
		}
		current := Seat(view.Bidding.Current)
		if err := table.Bid(current, 0); err != nil {
			t.Fatalf("%d 号位不叫失败：%v", current, err)
		}
	}
	t.Fatal("一轮叫完还没定出地主")
}

// playHint 让 seat 按引擎给的最小提示出牌，压不住就过。
func playHint(t *testing.T, table *Table, seat Seat) {
	t.Helper()

	view := table.Snapshot(seat)
	cards := engine.Hint(table.handOf(int(seat)), view.Trick.Last)
	if len(cards) == 0 {
		if err := table.Pass(seat); err != nil {
			t.Fatalf("%d 号位过牌失败：%v", seat, err)
		}
		return
	}
	if err := table.Play(seat, cards); err != nil {
		t.Fatalf("%d 号位出牌失败：%v", seat, err)
	}
}

// finishWithHints 用地主第一手之后的提示把整局打完，返回结算。
func finishWithHints(t *testing.T, table *Table) View {
	t.Helper()

	for step := 0; step < 400; step++ {
		view := table.Snapshot(0)
		if view.Phase == PhaseSettled {
			return view
		}
		if view.Phase != PhasePlaying {
			t.Fatalf("第 %d 步停在 %s，既没打完也不能出牌", step, view.Phase)
		}
		playHint(t, table, Seat(view.Trick.Current))
	}
	t.Fatal("400 步之内没打完")
	return View{}
}

// TestTableTwoSeatRoomIsHeadsUp 两人房就是两个人单挑：不补机器人，各 17 张。
func TestTableTwoSeatRoomIsHeadsUp(t *testing.T) {
	table := newTestTable(t, 2)
	seatPlayers(t, table, 2)
	readyAll(t, table)

	view := table.Snapshot(0)
	if view.Phase != PhaseBidding {
		t.Fatalf("两个人准备好之后应当进入叫地主，实际 %s", view.Phase)
	}
	if view.Seats != 2 {
		t.Fatalf("两人房应当 2 人开局，实际 %d 人", view.Seats)
	}
	if len(view.Players) != 2 {
		t.Fatalf("快照应当有 2 个座位，实际 %d 个", len(view.Players))
	}
	for seat, p := range view.Players {
		if p.Bot {
			t.Fatalf("%d 号位不该是机器人：两人房没有补位", seat)
		}
	}
	if len(view.Hand) != 17 {
		t.Fatalf("两人局每人 17 张，实际 %d 张", len(view.Hand))
	}
	if len(view.Bottom) != 0 {
		t.Fatalf("叫地主结束前不该下发底牌，实际 %d 张", len(view.Bottom))
	}
}

// TestTableHeadsUpSettles 两人局能从发牌走到结算：地主 20 张、只算两份得失。
func TestTableHeadsUpSettles(t *testing.T) {
	table := newTestTable(t, 2)
	seatPlayers(t, table, 2)
	readyAll(t, table)

	landlord := Seat(table.Snapshot(0).Bidding.Current)
	bidToLandlord(t, table, landlord, engine.MaxBid)

	view := table.Snapshot(landlord)
	if view.Phase != PhasePlaying {
		t.Fatalf("叫完地主应当进入出牌，实际 %s", view.Phase)
	}
	if got := len(view.Hand); got != 20 {
		t.Fatalf("地主应当 17+3 共 20 张，实际 %d", got)
	}
	if len(view.Bottom) != 3 {
		t.Fatalf("底牌应当 3 张，实际 %d", len(view.Bottom))
	}

	view = finishWithHints(t, table)
	if len(view.Settlement.Changes) != 2 {
		t.Fatalf("两人局只该有两份得失，实际 %d", len(view.Settlement.Changes))
	}
	if sum := view.Settlement.Changes[0] + view.Settlement.Changes[1]; sum != 0 {
		t.Fatalf("得失加起来应当是 0，实际 %d", sum)
	}
	if got := view.Settlement.Winner; got != int(landlord) && got != 1-int(landlord) {
		t.Fatalf("赢家只能是这两家之一，实际 %d", got)
	}
	if view.Settlement.LandlordWin != (view.Settlement.Winner == int(landlord)) {
		t.Fatal("地主赢的标志应当与赢家是谁一致")
	}
}

// TestTableFourSeatRoomFillsTwoBots 4 人房两个人也能开，补两个机器人凑成两副牌的局。
func TestTableFourSeatRoomFillsTwoBots(t *testing.T) {
	table := newTestTable(t, 4)
	seatPlayers(t, table, 2)
	readyAll(t, table)

	view := table.Snapshot(0)
	if view.Seats != 4 {
		t.Fatalf("4 人房应当按 4 人开局，实际 %d 人", view.Seats)
	}
	if !view.Players[2].Bot || !view.Players[3].Bot {
		t.Fatalf("后两个座位都应当是机器人，实际 %v %v", view.Players[2].Bot, view.Players[3].Bot)
	}
	if len(view.Players) != 4 {
		t.Fatalf("快照应当有 4 个座位，实际 %d 个", len(view.Players))
	}
	// 4 人两副牌：每人 25 张，底牌 8 张。
	if len(view.Hand) != 25 {
		t.Fatalf("4 人局每人 25 张，实际 %d 张", len(view.Hand))
	}
}

// TestTableJoinRejectsWhenFull 座位坐满之后再来的人拿到「人满」。
func TestTableJoinRejectsWhenFull(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 3)

	if _, err := table.Join(99, "晚到的", &fakeConn{}); !errors.Is(err, ErrTableFull) {
		t.Fatalf("坐满之后应当返回 ErrTableFull，实际 %v", err)
	}
}

// TestTableJoinRejectsAfterStart 开局之后才来的人进不去。
func TestTableJoinRejectsAfterStart(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 2)
	readyAll(t, table)

	if _, err := table.Join(99, "晚到的", &fakeConn{}); !errors.Is(err, ErrAlreadyStarted) {
		t.Fatalf("开局之后应当返回 ErrAlreadyStarted，实际 %v", err)
	}
}

// TestTableRejoinKeepsSeat 同一个账号再进来是换连接，不是另占一个座位。
func TestTableRejoinKeepsSeat(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 2)

	again := &fakeConn{}
	seat, err := table.Join(1, "玩家1", again)
	if err != nil {
		t.Fatalf("重连失败：%v", err)
	}
	if seat != 0 {
		t.Fatalf("应当回到 0 号位，实际 %d 号位", seat)
	}
	if len(again.states()) == 0 {
		t.Fatal("换了连接之后应当立刻收到一份状态")
	}
}

// TestTableLeaveWhenWaitingFreesSeat 准备阶段离开会把座位空出来。
func TestTableLeaveWhenWaitingFreesSeat(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 2)

	if err := table.Leave(1); err != nil {
		t.Fatalf("离开失败：%v", err)
	}
	view := table.Snapshot(0)
	if view.Players[1].UserID != 0 {
		t.Fatalf("1 号位应当空出来，实际还坐着 %d", view.Players[1].UserID)
	}

	// 空出来的位置要给新来的人。
	seat, err := table.Join(3, "玩家3", &fakeConn{})
	if err != nil {
		t.Fatalf("空位应当能坐人：%v", err)
	}
	if seat != 1 {
		t.Fatalf("新来的人应当坐 1 号位，实际 %d 号位", seat)
	}
}

// TestTableBidMakesLandlord 叫到 3 分立刻坐庄，并进入出牌阶段。
func TestTableBidMakesLandlord(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 3)
	readyAll(t, table)

	first := Seat(table.Snapshot(0).Bidding.Current)
	if err := table.Bid(first, engine.MaxBid); err != nil {
		t.Fatalf("叫 %d 分失败：%v", engine.MaxBid, err)
	}

	view := table.Snapshot(first)
	if view.Phase != PhasePlaying {
		t.Fatalf("叫到顶分应当直接进叫牌阶段，实际 %s", view.Phase)
	}
	if !view.Players[first].Landlord {
		t.Fatal("叫分的人应当是地主")
	}
	if view.Trick == nil {
		t.Fatal("出牌阶段应当有出牌状态")
	}
	if view.Trick.Current != int(first) {
		t.Fatalf("应当由地主先出，实际轮到 %d 号位", view.Trick.Current)
	}
	// 3 人局底牌 3 张，地主 17+3=20 张，农民各 17 张。
	if got := view.Trick.Counts[first]; got != 20 {
		t.Fatalf("地主应当有 20 张，实际 %d 张", got)
	}
	if got := view.Players[first].Bid; got != engine.MaxBid {
		t.Fatalf("地主的叫分应当记成 %d，实际 %d", engine.MaxBid, got)
	}
	if len(view.Bottom) != 3 {
		t.Fatalf("叫完之后底牌要公开，应当是 3 张，实际 %d 张", len(view.Bottom))
	}
}

// TestTableBidMustBeHigher 等分会被拒，而且轮次不会往前走。
func TestTableBidMustBeHigher(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 3)
	readyAll(t, table)

	first := Seat(table.Snapshot(0).Bidding.Current)
	if err := table.Bid(first, 1); err != nil {
		t.Fatalf("叫 1 分失败：%v", err)
	}
	next := Seat((int(first) + 1) % 3)
	if err := table.Bid(next, 1); err == nil {
		t.Fatal("等分应当被拒绝")
	}
	if got := table.Snapshot(0).Bidding.Current; got != int(next) {
		t.Fatalf("被拒之后仍然该轮到 %d 号位，实际 %d 号位", next, got)
	}
}

// TestTableRedealWhenNobodyBids 三家都不叫就重新发牌，并且换下一个人先叫。
func TestTableRedealWhenNobodyBids(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 3)
	readyAll(t, table)

	first := Seat(table.Snapshot(0).Bidding.Current)
	for i := 0; i < 3; i++ {
		if err := table.Bid(Seat((int(first)+i)%3), 0); err != nil {
			t.Fatalf("第 %d 个不叫失败：%v", i, err)
		}
	}

	view := table.Snapshot(0)
	if view.Phase != PhaseBidding {
		t.Fatalf("流局之后应当重新叫地主，实际 %s", view.Phase)
	}
	if view.Bidding.Redeal {
		t.Fatal("重发之后应当是新的一轮，不该停在流局状态")
	}
	if view.Bidding.Highest != 0 {
		t.Fatalf("新的一轮最高分应当归零，实际 %d", view.Bidding.Highest)
	}
	if got, want := Seat(view.Bidding.Current), Seat((int(first)+1)%3); got != want {
		t.Fatalf("重发之后应当由 %d 号位先叫，实际 %d 号位", want, got)
	}
	if len(view.Hand) != 17 {
		t.Fatalf("重发之后手牌应当还是 17 张，实际 %d 张", len(view.Hand))
	}
}

// TestTablePlayRejectsOutOfTurn 轮不到的人出牌会被拒。
func TestTablePlayRejectsOutOfTurn(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 3)
	readyAll(t, table)

	landlord := Seat(table.Snapshot(0).Bidding.Current)
	bidToLandlord(t, table, landlord, engine.MaxBid)

	other := Seat((int(landlord) + 1) % 3)
	card := table.handOf(int(other))[0]
	if err := table.Play(other, []engine.Card{card}); err == nil {
		t.Fatal("不是自己回合应当被拒")
	}
}

// TestTablePassRejectsLeader 场上没牌时领出方不能过，否则这一局卡死。
func TestTablePassRejectsLeader(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 3)
	readyAll(t, table)

	landlord := Seat(table.Snapshot(0).Bidding.Current)
	bidToLandlord(t, table, landlord, engine.MaxBid)
	if err := table.Pass(landlord); err == nil {
		t.Fatal("领出方过牌应当被拒")
	}
}

// TestTablePlayOutToSettle 从发牌打到结算，检查账目守恒与赢家手牌。
func TestTablePlayOutToSettle(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 3)
	readyAll(t, table)

	landlord := Seat(table.Snapshot(0).Bidding.Current)
	bidToLandlord(t, table, landlord, 2)

	view := finishWithHints(t, table)
	settlement := view.Settlement
	if settlement == nil {
		t.Fatal("打完应当有结算")
	}
	if settlement.Landlord != int(landlord) {
		t.Fatalf("地主应当是 %d 号位，结算里是 %d", landlord, settlement.Landlord)
	}
	if settlement.Base != 2 {
		t.Fatalf("底分应当是 2，实际 %d", settlement.Base)
	}
	if len(settlement.Changes) != 3 {
		t.Fatalf("三人局应当有 3 份得失，实际 %d 份", len(settlement.Changes))
	}

	// 计分的硬约束：有人赢多少就有人输多少。
	sum := 0
	for _, change := range settlement.Changes {
		sum += change
	}
	if sum != 0 {
		t.Fatalf("得失之和应当是 0，实际 %d（%v）", sum, settlement.Changes)
	}
	if got := view.Trick.Counts[settlement.Winner]; got != 0 {
		t.Fatalf("赢家应当出完手牌，实际还剩 %d 张", got)
	}

	// 下一局由这一局的赢家先叫。
	table.mu.Lock()
	next := table.firstSeat
	table.mu.Unlock()
	if next != settlement.Winner {
		t.Fatalf("下一局应当由赢家（%d 号位）先叫，实际记成 %d 号位", settlement.Winner, next)
	}
}

// TestTableTimeoutHandlesBothSides 读秒到点：场上有牌就过，领出就出最小的一手。
func TestTableTimeoutHandlesBothSides(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 3)
	readyAll(t, table)

	landlord := Seat(table.Snapshot(0).Bidding.Current)
	bidToLandlord(t, table, landlord, engine.MaxBid)

	// 地主超时：领出没有「过」这个选项，必须替他出一手。
	fireTurn(table)
	view := table.Snapshot(0)
	if view.Trick.Free {
		t.Fatal("地主超时之后场上应当有牌")
	}
	if view.Trick.Passes != 0 {
		t.Fatalf("地主是领出方，不该记成过牌，实际 %d 次", view.Trick.Passes)
	}
	if got := view.Trick.Counts[landlord]; got == 20 {
		t.Fatalf("地主超时应当出掉牌，实际还是 %d 张", got)
	}

	// 下一家超时：场上有牌，超时就过。
	fireTurn(table)
	view = table.Snapshot(0)
	if view.Trick.Passes != 1 {
		t.Fatalf("场上有人出牌时超时应当过牌，实际过牌 %d 次", view.Trick.Passes)
	}
}

// TestTableBotSeatFinishesGame 机器人补位之后能把整局打完。
//
// 补位只发生在三人及以上的房间：两人房是单挑，空着的那个人不能拿机器人顶。
func TestTableBotSeatFinishesGame(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 2)
	readyAll(t, table)

	for step := 0; step < 800; step++ {
		if table.Snapshot(0).Phase == PhaseSettled {
			break
		}
		fireTurn(table)
	}

	view := table.Snapshot(0)
	if view.Phase != PhaseSettled {
		t.Fatalf("机器人补位的一局没打完，停在 %s", view.Phase)
	}
	if !view.Players[2].Bot {
		t.Fatal("第三个座位应当是机器人")
	}
	if view.Settlement.Changes[2] == 0 {
		t.Fatalf("机器人参与了这一局，得失不该是 0（%v）", view.Settlement.Changes)
	}
}

// TestTableSetCapacityByHost 只有房主能改人数；改大改小都行，但不能小到在座的人坐不下。
func TestTableSetCapacityByHost(t *testing.T) {
	table := newTestTable(t, 3)
	table.SetHost(1)
	seatPlayers(t, table, 3)

	// 不是房主：二号位的人点不动。
	if err := table.SetCapacity(1, 4); !errors.Is(err, ErrNotHost) {
		t.Fatalf("非房主改人数应当被拒，实际 %v", err)
	}
	if got := table.Snapshot(0).Capacity; got != 3 {
		t.Fatalf("被拒之后容量不该变，实际 %d", got)
	}

	// 房主改到 4 人：多出来的座位先空着，等人进来。
	if err := table.SetCapacity(0, 4); err != nil {
		t.Fatalf("房主改成 4 人失败：%v", err)
	}
	view := table.Snapshot(0)
	if view.Capacity != 4 {
		t.Fatalf("容量应当变成 4，实际 %d", view.Capacity)
	}
	// 座位图要跟着变长，否则大厅里的「2/4 人」会显示成「2/3 人」。
	if len(view.Players) != 4 {
		t.Fatalf("改到 4 人之后快照应当有 4 个座位，实际 %d", len(view.Players))
	}
	if !view.Host {
		t.Fatal("房主自己那份快照里 Host 应当是 true")
	}
	if other := table.Snapshot(1); other.Host {
		t.Fatal("别人的快照里 Host 不该是 true")
	}

	// 已经坐着 3 个人，不能缩到 2 人。
	if err := table.SetCapacity(0, 2); !errors.Is(err, ErrSeatBusy) {
		t.Fatalf("在座 3 人缩到 2 人应当被拒，实际 %v", err)
	}

	// 越界的人数直接拒。
	for _, capacity := range []int{1, 5, 0, -1} {
		if err := table.SetCapacity(0, capacity); !errors.Is(err, ErrBadCapacity) {
			t.Fatalf("改成 %d 人应当被拒，实际 %v", capacity, err)
		}
	}

	// 缩到正好等于在座人数是允许的：3 个人坐 3 个位子。
	if err := table.SetCapacity(0, 3); err != nil {
		t.Fatalf("缩回 3 人失败：%v", err)
	}
	if got := table.Capacity(); got != 3 {
		t.Fatalf("容量应当回到 3，实际 %d", got)
	}
}

// TestTableSetCapacityKeepsSeatedPlayers 中间有人退出去留下空洞时，
// 不能把「容量改到只剩前面几个位子」当成合法——那会把 3 号位的人挤出去。
func TestTableSetCapacityKeepsSeatedPlayers(t *testing.T) {
	table := newTestTable(t, 3)
	table.SetHost(1)
	seatPlayers(t, table, 3)

	// 二号位的人走了，三号位还在。
	if err := table.Leave(1); err != nil {
		t.Fatalf("二号位离开失败：%v", err)
	}
	if err := table.SetCapacity(0, 2); !errors.Is(err, ErrSeatBusy) {
		t.Fatalf("3 号位还有人，缩到 2 人应当被拒，实际 %v", err)
	}

	// 三号位也走了，就能缩到 2 人。
	if err := table.Leave(2); err != nil {
		t.Fatalf("三号位离开失败：%v", err)
	}
	if err := table.SetCapacity(0, 2); err != nil {
		t.Fatalf("只剩一个人时缩到 2 人应当成功，实际 %v", err)
	}
}

// TestTableSetCapacityOnlyInWaiting 开局之后不能改人数：牌已经按人数发完了。
func TestTableSetCapacityOnlyInWaiting(t *testing.T) {
	table := newTestTable(t, 3)
	table.SetHost(1)
	seatPlayers(t, table, 3)
	readyAll(t, table)

	if err := table.SetCapacity(0, 4); !errors.Is(err, ErrNotWaiting) {
		t.Fatalf("叫地主阶段改人数应当被拒，实际 %v", err)
	}
}

// TestTableHostHandsOverOnLeave 房主离开后，房主身份交给还在座的人。
func TestTableHostHandsOverOnLeave(t *testing.T) {
	table := newTestTable(t, 3)
	table.SetHost(1)
	seatPlayers(t, table, 3)

	if err := table.Leave(0); err != nil {
		t.Fatalf("房主离开失败：%v", err)
	}
	if got := table.HostID(); got != 2 {
		t.Fatalf("房主应当交给二号位（账号 2），实际 %d", got)
	}
	if table.Snapshot(0).Host {
		t.Fatal("座位空着的人不该被当成房主")
	}
	if !table.Snapshot(1).Host {
		t.Fatal("接手的人自己那份快照里 Host 应当是 true")
	}
}

// TestTableLeaveWhenPlayingHandsSeatToBot 开局之后离开，座位交给机器人，这一局继续。
func TestTableLeaveWhenPlayingHandsSeatToBot(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 3)
	readyAll(t, table)

	landlord := Seat(table.Snapshot(0).Bidding.Current)
	bidToLandlord(t, table, landlord, engine.MaxBid)

	leaving := Seat((int(landlord) + 1) % 3)
	if err := table.Leave(leaving); err != nil {
		t.Fatalf("离开失败：%v", err)
	}

	view := table.Snapshot(0)
	if !view.Players[leaving].Bot {
		t.Fatal("开局后离开的座位应当交给机器人")
	}
	if view.Seats != 3 {
		t.Fatalf("人数不该因为有人离开而变，实际 %d 人", view.Seats)
	}

	for step := 0; step < 800; step++ {
		if table.Snapshot(0).Phase == PhaseSettled {
			break
		}
		fireTurn(table)
	}
	if view := table.Snapshot(0); view.Phase != PhaseSettled {
		t.Fatalf("机器人接手之后这一局应当能打完，实际停在 %s", view.Phase)
	}
}

// TestTableViewHidesOtherHands 观战者拿不到任何手牌，玩家只拿到自己的。
func TestTableViewHidesOtherHands(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 3)
	readyAll(t, table)

	mine := table.Snapshot(1)
	if len(mine.Hand) != 17 {
		t.Fatalf("自己应当看到 17 张手牌，实际 %d 张", len(mine.Hand))
	}
	if mine.You != 1 {
		t.Fatalf("快照应当标明自己是 1 号位，实际 %d", mine.You)
	}
	if got := mine.Players[0].Count; got != 17 {
		t.Fatalf("别人的手牌只该看到张数 17，实际 %d", got)
	}

	spectator := table.Snapshot(Spectator)
	if len(spectator.Hand) != 0 {
		t.Fatalf("观战者不该拿到手牌，实际 %d 张", len(spectator.Hand))
	}
	if spectator.You != Spectator {
		t.Fatalf("观战者的座位号应当是 %d，实际 %d", Spectator, spectator.You)
	}
}

// TestTableChatReachesEveryone 聊天发给桌上所有人，并且有最小间隔。
func TestTableChatReachesEveryone(t *testing.T) {
	table := newTestTable(t, 3)
	conns := seatPlayers(t, table, 3)

	if err := table.Chat(0, "  大家好  "); err != nil {
		t.Fatalf("发言失败：%v", err)
	}
	for i, conn := range conns {
		chats := conn.chats()
		if len(chats) != 1 {
			t.Fatalf("%d 号连接应当收到 1 条聊天，实际 %d 条", i, len(chats))
		}
		if chats[0].Text != "大家好" {
			t.Fatalf("聊天正文应当去掉首尾空白，实际 %q", chats[0].Text)
		}
		if chats[0].Seat != 0 || chats[0].Nickname != "玩家1" {
			t.Fatalf("聊天应当带着发言人的座位与昵称，实际 %+v", chats[0])
		}
	}

	if err := table.Chat(0, "再说一句"); !errors.Is(err, ErrChatTooFast) {
		t.Fatalf("连着两条应当被限流，实际 %v", err)
	}
	// 换个人不受影响：限流是按座位算的。
	if err := table.Chat(1, "我也是"); err != nil {
		t.Fatalf("另一个人发言不该被前一个人的限流挡住：%v", err)
	}
}

// TestTableRestartClearsBots 打完一局重开：机器人清掉，真人要重新准备。
func TestTableRestartClearsBots(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 2)
	readyAll(t, table)

	for step := 0; step < 800; step++ {
		if table.Snapshot(0).Phase == PhaseSettled {
			break
		}
		fireTurn(table)
	}
	if table.Snapshot(0).Phase != PhaseSettled {
		t.Fatal("这一局没打完，不能测重开")
	}

	if err := table.Restart(); err != nil {
		t.Fatalf("重开失败：%v", err)
	}
	view := table.Snapshot(0)
	if view.Phase != PhaseWaiting {
		t.Fatalf("重开之后应当回到准备阶段，实际 %s", view.Phase)
	}
	if view.Seats != 0 {
		t.Fatalf("重开之后还没有开局，人数应当是 0，实际 %d", view.Seats)
	}
	if view.Players[2].Bot {
		t.Fatal("重开应当把补位的机器人清掉")
	}
	if view.Players[0].Ready {
		t.Fatal("重开之后真人要重新点准备")
	}
	if view.Trick != nil || view.Settlement != nil || view.Hand != nil {
		t.Fatal("重开应当把上一局的出牌、结算与手牌都清掉")
	}
}

// TestTableRestartRequiresSettled 没打完不能重开。
func TestTableRestartRequiresSettled(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 2)
	readyAll(t, table)

	if err := table.Restart(); !errors.Is(err, ErrNotSettled) {
		t.Fatalf("叫地主阶段重开应当返回 ErrNotSettled，实际 %v", err)
	}
}

// TestTableCloseDisconnectsAndRefusesWork 关桌之后连接断开，后续调用一律被拒。
func TestTableCloseDisconnectsAndRefusesWork(t *testing.T) {
	table := newTestTable(t, 3)
	conns := seatPlayers(t, table, 3)

	table.Close()
	table.Close() // 重复关不应当出问题

	for i, conn := range conns {
		conn.mu.Lock()
		closed := conn.closed
		conn.mu.Unlock()
		if !closed {
			t.Fatalf("%d 号连接应当被关掉", i)
		}
	}
	if err := table.Ready(0); !errors.Is(err, ErrTableClosed) {
		t.Fatalf("关桌之后准备应当返回 ErrTableClosed，实际 %v", err)
	}
	if _, err := table.Join(9, "路人", &fakeConn{}); !errors.Is(err, ErrTableClosed) {
		t.Fatalf("关桌之后进桌应当返回 ErrTableClosed，实际 %v", err)
	}
}

// TestBotBidCountsBigCards 叫分的启发式：大牌越多叫得越高，小牌不叫。
func TestBotBidCountsBigCards(t *testing.T) {
	cases := []struct {
		name  string
		ranks []int
		want  int
	}{
		{name: "一把小牌", ranks: []int{3, 4, 5, 6, 7, 8, 9}, want: 0},
		{name: "一张大王", ranks: []int{3, 4, 15}, want: 1},
		{name: "大王加一张 2", ranks: []int{3, 2, 15}, want: 1},
		{name: "大小王加一张 2", ranks: []int{3, 2, 14, 15}, want: 2},
		{name: "大小王加两张 2", ranks: []int{2, 2, 14, 15}, want: 3},
		{name: "一个炸弹", ranks: []int{3, 3, 3, 3}, want: 1},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			hand := make([]engine.Card, len(c.ranks))
			for i, rank := range c.ranks {
				hand[i] = engine.NewCard(rank, engine.SuitSpade)
			}
			if got := botBid(hand); got != c.want {
				t.Fatalf("叫分应当是 %d，实际 %d", c.want, got)
			}
		})
	}
}

// TestTableUnready 准备可以取消：取消之后别人准备好了也不开局，重复取消不报错。
//
// 这是用户明确要的一条：点了准备才发现人没齐、或者想换桌，总得能退回来。
func TestTableUnready(t *testing.T) {
	table := newTestTable(t, 3)
	conns := seatPlayers(t, table, 2)

	if err := table.Ready(0); err != nil {
		t.Fatalf("准备失败：%v", err)
	}
	if !table.Snapshot(0).Players[0].Ready {
		t.Fatal("准备之后应当显示已准备")
	}

	if err := table.Unready(0); err != nil {
		t.Fatalf("取消准备失败：%v", err)
	}
	if table.Snapshot(0).Players[0].Ready {
		t.Fatal("取消之后不该还是已准备")
	}

	// 另一个人准备好了也不该开局：取消的那位还没准备。
	if err := table.Ready(1); err != nil {
		t.Fatalf("1 号位准备失败：%v", err)
	}
	if phase := table.Snapshot(0).Phase; phase != PhaseWaiting {
		t.Fatalf("还有人没准备就开局了，阶段 %s", phase)
	}

	// 同桌的人要能看到「他取消了」：广播里 0 号位必须变回未准备。
	if view := conns[1].last(t); view.Players[0].Ready {
		t.Fatal("同桌看到的 0 号位应当已经取消准备")
	}

	// 重复取消：前端按钮是同一个位置切换的，双击不该弹红条。
	if err := table.Unready(0); err != nil {
		t.Fatalf("重复取消应当无副作用，实际 %v", err)
	}

	// 再准备一次仍然能正常开局（取消不该把这个人卡死）。
	if err := table.Ready(0); err != nil {
		t.Fatalf("重新准备失败：%v", err)
	}
	if phase := table.Snapshot(0).Phase; phase != PhaseBidding {
		t.Fatalf("两个人都准备好之后应当进入叫地主，实际 %s", phase)
	}
}

// TestTableUnreadyRejects 座位不对、阶段不对都要明确拒绝。
func TestTableUnreadyRejects(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 2)

	if err := table.Unready(2); !errors.Is(err, ErrNotSeated) {
		t.Fatalf("空位取消准备应当返回 ErrNotSeated，实际 %v", err)
	}

	readyAll(t, table)
	if err := table.Unready(0); !errors.Is(err, ErrNotWaiting) {
		t.Fatalf("开局之后取消准备应当返回 ErrNotWaiting，实际 %v", err)
	}
}
