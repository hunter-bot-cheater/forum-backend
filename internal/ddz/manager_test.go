package ddz

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"forum-backend/internal/ddz/engine"
)

// newCleanTable 建一张用完即关的牌桌，供 Manager 的用例填充。
func newCleanTable(t *testing.T, id uint) *Table {
	t.Helper()

	table, err := NewTable(id, 3, Options{Seed: int64(id)})
	if err != nil {
		t.Fatalf("建桌失败：%v", err)
	}
	t.Cleanup(table.Close)
	return table
}

// TestManagerAddGetRemove 登记、按编号取、摘掉。
func TestManagerAddGetRemove(t *testing.T) {
	manager := NewManager()
	if got := manager.Count(); got != 0 {
		t.Fatalf("新建的登记表应当是空的，实际 %d 张", got)
	}

	first := newCleanTable(t, 1)
	manager.Add(first)
	if got := manager.Count(); got != 1 {
		t.Fatalf("登记之后应当有 1 张，实际 %d 张", got)
	}
	if got, ok := manager.Get(1); !ok || got != first {
		t.Fatal("按编号应当取到刚登记的那张")
	}
	if _, ok := manager.Get(2); ok {
		t.Fatal("没登记过的编号不该取到东西")
	}

	// 同一个编号再登记：新的接手，旧的关掉。
	second := newCleanTable(t, 1)
	manager.Add(second)
	if got, _ := manager.Get(1); got != second {
		t.Fatal("重复登记应当由新的那张接手")
	}
	first.mu.Lock()
	closed := first.closed
	first.mu.Unlock()
	if !closed {
		t.Fatal("被顶掉的牌桌应当关掉")
	}

	manager.Remove(1)
	if _, ok := manager.Get(1); ok {
		t.Fatal("摘掉之后不该再取到")
	}
	// 重复摘同一张不该出问题：清扫与主动关桌可能同时发生。
	manager.Remove(1)
}

// TestManagerCloseAll 退出时一次关掉全部，且清空登记表。
func TestManagerCloseAll(t *testing.T) {
	manager := NewManager()
	tables := []*Table{newCleanTable(t, 1), newCleanTable(t, 2), newCleanTable(t, 3)}
	for _, table := range tables {
		manager.Add(table)
	}

	manager.CloseAll()
	if got := manager.Count(); got != 0 {
		t.Fatalf("关完之后登记表应当是空的，实际 %d 张", got)
	}
	for i, table := range tables {
		table.mu.Lock()
		closed := table.closed
		table.mu.Unlock()
		if !closed {
			t.Fatalf("第 %d 张牌桌应当被关掉", i+1)
		}
	}

	// 关完之后还能继续用：装配层重建一套不该被上一次的状态绊住。
	fresh := newCleanTable(t, 4)
	manager.Add(fresh)
	if got := manager.Count(); got != 1 {
		t.Fatalf("关完之后再登记应当是 1 张，实际 %d 张", got)
	}
}

// TestNewTableValidatesCapacity 容量只收 2~4。
func TestNewTableValidatesCapacity(t *testing.T) {
	for _, capacity := range []int{-1, 0, 1, MaxSeats + 1} {
		if _, err := NewTable(1, capacity, Options{Seed: 1}); err == nil {
			t.Fatalf("容量 %d 应当被拒", capacity)
		}
	}
}

// TestNewTableFillsDefaultOptions 零值参数按默认补齐，种子没给就用时间。
func TestNewTableFillsDefaultOptions(t *testing.T) {
	table, err := NewTable(1, 3, Options{})
	if err != nil {
		t.Fatalf("建桌失败：%v", err)
	}
	defer table.Close()

	if table.opts.BidTimeout != DefaultBidTimeout {
		t.Fatalf("叫分读秒应当是默认值，实际 %s", table.opts.BidTimeout)
	}
	if table.opts.PlayTimeout != DefaultPlayTimeout {
		t.Fatalf("出牌读秒应当是默认值，实际 %s", table.opts.PlayTimeout)
	}
	if table.opts.BotDelay != DefaultBotDelay {
		t.Fatalf("机器人思考时长应当是默认值，实际 %s", table.opts.BotDelay)
	}
	if table.opts.Seed == 0 {
		t.Fatal("没给种子时应当用时间兜底，否则每张桌子都发同一副牌")
	}
	if table.ID() != 1 || table.Capacity() != 3 {
		t.Fatalf("编号与容量没存对：%d、%d", table.ID(), table.Capacity())
	}
}

// TestTableRejectsWhenClosed 关桌之后每个入口都要被拒，不能有人往死桌上写。
func TestTableRejectsWhenClosed(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 3)
	table.Close()

	cases := []struct {
		name string
		err  error
	}{
		{name: "准备", err: table.Ready(0)},
		{name: "叫分", err: table.Bid(0, 1)},
		{name: "出牌", err: table.Play(0, nil)},
		{name: "过牌", err: table.Pass(0)},
		{name: "发言", err: table.Chat(0, "喂")},
		{name: "重开", err: table.Restart()},
		{name: "离开", err: table.Leave(0)},
	}
	for _, c := range cases {
		if !errors.Is(c.err, ErrTableClosed) {
			t.Fatalf("%s 应当返回 ErrTableClosed，实际 %v", c.name, c.err)
		}
	}
}

// TestTableRejectsUnknownSeat 没坐人的座位与越界座位一律 ErrNotSeated。
func TestTableRejectsUnknownSeat(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 2)

	cases := []struct {
		name string
		err  error
	}{
		{name: "准备空位", err: table.Ready(2)},
		{name: "空位叫分", err: table.Bid(2, 1)},
		{name: "空位出牌", err: table.Play(2, nil)},
		{name: "空位过牌", err: table.Pass(2)},
		{name: "空位发言", err: table.Chat(2, "喂")},
		{name: "越界座位", err: table.Ready(Seat(MaxSeats + 3))},
		{name: "空位离开", err: table.Leave(2)},
	}
	for _, c := range cases {
		if !errors.Is(c.err, ErrNotSeated) {
			t.Fatalf("%s 应当返回 ErrNotSeated，实际 %v", c.name, c.err)
		}
	}
}

// TestTableBidTimeoutCountsAsPass 叫地主读秒到点算不叫，轮次往前走。
func TestTableBidTimeoutCountsAsPass(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 3)
	readyAll(t, table)

	first := Seat(table.Snapshot(0).Bidding.Current)
	if got := table.Snapshot(0).TurnEndsIn; got <= 0 {
		t.Fatalf("轮到真人时快照应当带读秒剩余时间，实际 %d", got)
	}
	fireTurn(table)

	view := table.Snapshot(0)
	if got := view.Bidding.Bids[first]; got != 0 {
		t.Fatalf("超时应当算不叫，实际叫了 %d 分", got)
	}
	if got, want := Seat(view.Bidding.Current), Seat((int(first)+1)%3); got != want {
		t.Fatalf("超时之后应当轮到 %d 号位，实际 %d 号位", want, got)
	}
}

// TestTableStaleTimerIsIgnored 换手之后旧回调不该落到下一个人头上。
func TestTableStaleTimerIsIgnored(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 3)
	readyAll(t, table)

	table.mu.Lock()
	stale := table.turnGen - 1
	table.mu.Unlock()

	before := table.Snapshot(0)
	table.onTimer(stale)
	after := table.Snapshot(0)

	if after.Bidding.Current != before.Bidding.Current || after.Bidding.Bids[0] != before.Bidding.Bids[0] {
		t.Fatal("过期的定时回调不该动状态")
	}
}

// buildPlaying 直接摆好一个出牌阶段的牌桌，省得为了一个分支从发牌推到出牌。
//
// hands 原样作为各家手牌，first 是先出牌的人，1 号位摆成机器人。
func buildPlaying(t *testing.T, hands [][]engine.Card, first int) *Table {
	t.Helper()

	table := newTestTable(t, 3)

	table.mu.Lock()
	defer table.mu.Unlock()

	table.seats = len(hands)
	for seat := range hands {
		table.players[seat] = &player{
			nickname: fmt.Sprintf("%d号", seat),
			bot:      seat == 1,
			bid:      -1,
		}
	}
	trick, err := engine.NewTrick(hands, first)
	if err != nil {
		t.Fatalf("造局失败：%v", err)
	}
	table.hands = hands
	table.trick = trick
	table.landlord = 0
	table.base = 1
	table.phase = PhasePlaying
	return table
}

// TestBotPassesWhenItCannotBeat 机器人压不住场上那手牌时过牌，不硬拆牌。
func TestBotPassesWhenItCannotBeat(t *testing.T) {
	hands := [][]engine.Card{
		{engine.NewCard(2, engine.SuitSpade), engine.NewCard(3, engine.SuitClub)},
		{engine.NewCard(4, engine.SuitSpade), engine.NewCard(5, engine.SuitClub)},
		{engine.NewCard(6, engine.SuitSpade), engine.NewCard(7, engine.SuitClub)},
	}
	table := buildPlaying(t, hands, 0)

	table.mu.Lock()
	if err := table.playLocked(0, []engine.Card{engine.NewCard(2, engine.SuitSpade)}); err != nil {
		table.mu.Unlock()
		t.Fatalf("领出一张 2 失败：%v", err)
	}
	table.botPlayLocked(1)
	table.mu.Unlock()

	view := table.Snapshot(0)
	if view.Trick.Passes != 1 {
		t.Fatalf("机器人压不住就应当过牌，实际过牌 %d 次", view.Trick.Passes)
	}
	if got := view.Trick.Counts[1]; got != 2 {
		t.Fatalf("过牌不该掉牌，实际剩 %d 张", got)
	}
}

// TestBotBidGivesUpOnWeakHand 手里一把小牌、场上已经有人叫过，机器人就不叫。
func TestBotBidGivesUpOnWeakHand(t *testing.T) {
	table := newTestTable(t, 3)

	table.mu.Lock()
	table.seats = 3
	for seat := 0; seat < 3; seat++ {
		table.players[seat] = &player{nickname: fmt.Sprintf("%d号", seat), bid: -1}
	}
	table.players[2].bot = true
	table.hands = [][]engine.Card{
		{engine.NewCard(15, engine.SuitJoker)},
		{engine.NewCard(14, engine.SuitJoker)},
		{engine.NewCard(3, engine.SuitSpade)},
	}
	bidding, err := engine.NewBidding(3, 0)
	if err != nil {
		table.mu.Unlock()
		t.Fatalf("开叫失败：%v", err)
	}
	table.bidding = bidding
	table.phase = PhaseBidding
	table.firstSeat = 0

	if err := table.bidLocked(0, 2); err != nil {
		table.mu.Unlock()
		t.Fatalf("0 号叫 2 分失败：%v", err)
	}
	if err := table.bidLocked(1, 0); err != nil {
		table.mu.Unlock()
		t.Fatalf("1 号不叫失败：%v", err)
	}
	table.botBidLocked(2)
	table.mu.Unlock()

	view := table.Snapshot(0)
	if got := view.Bidding.Bids[2]; got != 0 {
		t.Fatalf("一把小牌应当不叫，实际叫了 %d 分", got)
	}
	if view.Phase != PhasePlaying {
		t.Fatalf("一轮叫完应当进入出牌，实际 %s", view.Phase)
	}
	if !view.Players[0].Landlord {
		t.Fatal("2 分坐庄的应当是 0 号位")
	}
	if view.Settlement != nil {
		t.Fatal("刚进叫牌阶段不该有结算")
	}
}

// TestTableRejectsWrongPhase 阶段没到就调对应的动作，一律被拒，状态不动。
func TestTableRejectsWrongPhase(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 3)

	// 准备阶段还没有牌，叫分与出牌都要挡掉。
	if err := table.Bid(0, 1); !errors.Is(err, ErrNotBidding) {
		t.Fatalf("准备阶段叫分应当返回 ErrNotBidding，实际 %v", err)
	}
	if err := table.Play(0, nil); !errors.Is(err, ErrNotPlaying) {
		t.Fatalf("准备阶段出牌应当返回 ErrNotPlaying，实际 %v", err)
	}
	if err := table.Pass(0); !errors.Is(err, ErrNotPlaying) {
		t.Fatalf("准备阶段过牌应当返回 ErrNotPlaying，实际 %v", err)
	}

	readyAll(t, table)
	if err := table.Ready(0); !errors.Is(err, ErrNotWaiting) {
		t.Fatalf("叫分阶段再准备应当返回 ErrNotWaiting，实际 %v", err)
	}

	landlord := Seat(table.Snapshot(0).Bidding.Current)
	bidToLandlord(t, table, landlord, engine.MaxBid)
	if err := table.Bid(landlord, 0); !errors.Is(err, ErrNotBidding) {
		t.Fatalf("出牌阶段叫分应当返回 ErrNotBidding，实际 %v", err)
	}
}

// TestTableChatDropsBlankText 只有空白与空串的消息不发出去，也不占限流额度。
func TestTableChatDropsBlankText(t *testing.T) {
	table := newTestTable(t, 3)
	conns := seatPlayers(t, table, 3)

	for _, text := range []string{"", "   ", "\n\t "} {
		if err := table.Chat(0, text); err != nil {
			t.Fatalf("空白消息不该报错，实际 %v", err)
		}
	}
	for i, conn := range conns {
		if chats := conn.chats(); len(chats) != 0 {
			t.Fatalf("%d 号连接不该收到空白消息，实际 %d 条", i, len(chats))
		}
	}
	// 没占额度：紧接着一条正常发言应当发得出去。
	if err := table.Chat(0, "在的"); err != nil {
		t.Fatalf("空白消息不该占用限流额度：%v", err)
	}
}

// TestTableRealTimerDrivesTheGame 真定时器也能把一局推完。
//
// 其余用例都用 fireTurn 手动触发，只有这条走 time.AfterFunc 那条路：
// 读秒与机器人思考都调到 5ms，让整局自己跑起来，顺便验证定时器回调
// 与牌桌锁不会互相卡死。
//
// 用三人房两个人：第三位由机器人补上。两人房没有机器人，真人超时一律「不叫」，
// 两家都不叫虽然会保底给第一家坐庄，但这里要验的是「机器人把牌打完」那条路。
func TestTableRealTimerDrivesTheGame(t *testing.T) {
	table, err := NewTable(2, 3, Options{
		BidTimeout:  5 * time.Millisecond,
		PlayTimeout: 5 * time.Millisecond,
		BotDelay:    5 * time.Millisecond,
		Seed:        20261125,
	})
	if err != nil {
		t.Fatalf("建桌失败：%v", err)
	}
	defer table.Close()

	seatPlayers(t, table, 2)
	readyAll(t, table)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if table.Snapshot(0).Phase == PhaseSettled {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("真定时器跑了 5 秒还没打完，停在 %s", table.Snapshot(0).Phase)
}

// TestTableBroadcastsEveryStateChange 每次状态变化都推一条，且每人收到的是自己那份。
func TestTableBroadcastsEveryStateChange(t *testing.T) {
	table := newTestTable(t, 3)
	conns := seatPlayers(t, table, 3)
	readyAll(t, table)

	// 三条连接的下行条数本来就不一样：先坐下的人多收了几帧「有人进来了」，
	// 所以基线要各记各的。
	before := make([]int, len(conns))
	for i, conn := range conns {
		before[i] = len(conn.states())
	}

	landlord := Seat(table.Snapshot(0).Bidding.Current)
	bidToLandlord(t, table, landlord, engine.MaxBid)

	for i, conn := range conns {
		states := conn.states()
		if len(states) <= before[i] {
			t.Fatalf("%d 号连接在叫分之后应当又收到状态帧", i)
		}
		if got := states[len(states)-1].Phase; got != PhasePlaying {
			t.Fatalf("%d 号连接最后一条应当是出牌阶段，实际 %s", i, got)
		}
	}

	first := conns[0].last(t)
	second := conns[1].last(t)
	if len(first.Hand) == 0 || len(second.Hand) == 0 {
		t.Fatal("每个人都应当收到自己的手牌")
	}
	if first.You == second.You {
		t.Fatalf("两条连接收到的快照应当标明各自的座位，实际都是 %d", first.You)
	}

	// 出牌也要推：拿地主领出的第一手来验。
	afterBid := len(conns[0].states())
	if err := table.Play(landlord, engine.Hint(table.handOf(int(landlord)), nil)); err != nil {
		t.Fatalf("地主领出失败：%v", err)
	}
	if len(conns[0].states()) <= afterBid {
		t.Fatal("出牌之后应当又推了一条状态")
	}
	if got := conns[0].last(t); got.Trick == nil || got.Trick.Free {
		t.Fatal("出牌之后的状态里场上应当有牌")
	}
}
