package ddz

import (
	"errors"
	"testing"
	"time"

	"forum-backend/internal/ddz/engine"
)

// TestWatchLimit 观战名额按连接封顶，第 9 条要明确被拒
// （前端据此提示「观战也满了」，而不是一直转圈等画面）。
func TestWatchLimit(t *testing.T) {
	table := newTestTable(t, 3)

	conns := make([]*fakeConn, 0, MaxWatchers)
	for i := 0; i < MaxWatchers; i++ {
		conn := &fakeConn{}
		if _, err := table.Watch(conn); err != nil {
			t.Fatalf("第 %d 个观战者应当进得来：%v", i+1, err)
		}
		conns = append(conns, conn)
	}

	if _, err := table.Watch(&fakeConn{}); !errors.Is(err, ErrSpectatorFull) {
		t.Fatalf("超出名额应当返回 ErrSpectatorFull，实际 %v", err)
	}

	// 观战者接到的是观战视角：没有手牌，You 是 -1。
	view := conns[0].last(t)
	if view.You != Spectator {
		t.Fatalf("观战视角的 you 应当是 -1，实际 %d", view.You)
	}
	if len(view.Players) != 3 {
		t.Fatalf("3 人桌应当看到 3 个座位，实际 %d", len(view.Players))
	}
}

// TestWatchOnClosedTable 桌子已经关掉就进不来。
func TestWatchOnClosedTable(t *testing.T) {
	table := newTestTable(t, 3)
	table.Close()

	if _, err := table.Watch(&fakeConn{}); !errors.Is(err, ErrTableClosed) {
		t.Fatalf("关掉的桌子应当返回 ErrTableClosed，实际 %v", err)
	}
}

// TestUnwatchStopsBroadcasts 摘掉之后不再收状态。
func TestUnwatchStopsBroadcasts(t *testing.T) {
	table := newTestTable(t, 3)
	players := seatPlayers(t, table, 2)

	watcher := &fakeConn{}
	if _, err := table.Watch(watcher); err != nil {
		t.Fatalf("观战失败：%v", err)
	}
	table.Unwatch(watcher)
	before := len(watcher.states())

	if err := table.Ready(0); err != nil {
		t.Fatalf("准备失败：%v", err)
	}
	if got := len(watcher.states()); got != before {
		t.Fatalf("摘掉的观战者不该再收到状态，多收了 %d 条", got-before)
	}
	// 在座的人照样收到。
	if got := len(players[0].states()); got == 0 {
		t.Fatal("在座玩家应当收到状态")
	}

	// 重复摘与摘不存在的连接都不该有副作用。
	table.Unwatch(watcher)
	table.Unwatch(&fakeConn{})
}

// TestWatchThenSit 同一条连接从观战转成玩家：观战名单要摘掉，
// 否则它会同时收到「本人手牌」和「观战视角」两份状态。
func TestWatchThenSit(t *testing.T) {
	table := newTestTable(t, 3)
	conn := &fakeConn{}

	if _, err := table.Watch(conn); err != nil {
		t.Fatalf("先观战失败：%v", err)
	}
	seat, err := table.Join(1, "自己", conn)
	if err != nil {
		t.Fatalf("坐下失败：%v", err)
	}
	if seat != 0 {
		t.Fatalf("应当坐在 0 号位，实际 %d", seat)
	}

	table.mu.Lock()
	watchers := len(table.watchers)
	table.mu.Unlock()
	if watchers != 0 {
		t.Fatalf("坐下之后观战名单应当清空，实际还剩 %d 条", watchers)
	}

	// 之后每推一次状态只发一条，而且带手牌字段（叫地主阶段开始后）。
	before := len(conn.states())
	if err := table.Ready(0); err != nil {
		t.Fatalf("准备失败：%v", err)
	}
	if got := len(conn.states()) - before; got != 1 {
		t.Fatalf("一次变化应当只推一条状态，实际 %d 条", got)
	}
}

// TestHintBranches 提示的三个前提：坐着、在出牌阶段、手里有牌。
func TestHintBranches(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 3)

	if _, err := table.Hint(Seat(9)); !errors.Is(err, ErrNotSeated) {
		t.Fatalf("没坐下要提示应当返回 ErrNotSeated，实际 %v", err)
	}
	if _, err := table.Hint(0); !errors.Is(err, ErrNotPlaying) {
		t.Fatalf("还没出牌要提示应当返回 ErrNotPlaying，实际 %v", err)
	}

	readyAll(t, table)
	landlord := Seat(table.Snapshot(0).Bidding.Current)
	bidToLandlord(t, table, landlord, engine.MaxBid)

	// 领出时至少给一手，而且这几张牌确实在手里。
	cards, err := table.Hint(landlord)
	if err != nil {
		t.Fatalf("领出提示失败：%v", err)
	}
	if len(cards) == 0 {
		t.Fatal("领出时提示不能是空")
	}
	if _, ok := engine.Parse(cards); !ok {
		t.Fatalf("提示的牌应当构成合法牌型，实际 %v", cards)
	}
}

// TestHintGivesNothingWhenCannotBeat 跟牌压不住时给空，而不是报错。
func TestHintGivesNothingWhenCannotBeat(t *testing.T) {
	// 地主手里只有 3 和 4，农民手里有 K，地主领 4 之后农民压得住；
	// 反过来让地主只剩两张小牌、场上是大牌，就该「要不起」。
	table := newTestTable(t, 2)
	table.mu.Lock()
	table.seats = 2
	table.players[0] = &player{userID: 1, nickname: "地主", ready: true, bid: -1}
	table.players[1] = &player{userID: 2, nickname: "农民", ready: true, bid: -1}
	table.phase = PhasePlaying
	table.landlord = 0
	table.base = 1
	table.hands = [][]engine.Card{
		{card(3, 0), card(4, 0)},
		{card(14, 0), card(15, 0)},
	}
	table.mu.Unlock()

	trick, err := engine.NewTrick(table.hands, 0)
	if err != nil {
		t.Fatalf("建轮转失败：%v", err)
	}
	table.mu.Lock()
	table.trick = trick
	table.mu.Unlock()

	// 地主领一张 3，农民出大王压住。
	if err := table.Play(0, []engine.Card{card(3, 0)}); err != nil {
		t.Fatalf("地主领出失败：%v", err)
	}
	if err := table.Play(1, []engine.Card{card(15, 0)}); err != nil {
		t.Fatalf("农民压牌失败：%v", err)
	}

	cards, err := table.Hint(0)
	if err != nil {
		t.Fatalf("要提示不该报错：%v", err)
	}
	if len(cards) != 0 {
		t.Fatalf("压不住时应当给空提示，实际 %v", cards)
	}
}

// TestDisconnectIgnoresStaleConn 重连之后旧连接才断：不能把新连接顶掉。
func TestDisconnectIgnoresStaleConn(t *testing.T) {
	table := newTestTable(t, 3)
	fresh := &fakeConn{}
	if _, err := table.Join(1, "自己", fresh); err != nil {
		t.Fatalf("坐下失败：%v", err)
	}

	stale := &fakeConn{}
	table.Disconnect(0, stale)

	view := table.Snapshot(Spectator)
	if !view.Players[0].Online {
		t.Fatal("旧连接断开不该把新连接顶掉")
	}

	// 不在座位的连接断开什么都不做。
	table.Disconnect(Seat(5), stale)
	table.Disconnect(0, fresh)
	if table.Snapshot(Spectator).Players[0].Online {
		t.Fatal("本人连接断开之后应当显示离线")
	}
}

// TestDisconnectOnClosedTable 桌子关掉之后断线回调可能还会来，不能报错也不能改状态。
func TestDisconnectOnClosedTable(t *testing.T) {
	table := newTestTable(t, 3)
	conn := &fakeConn{}
	if _, err := table.Join(1, "自己", conn); err != nil {
		t.Fatalf("坐下失败：%v", err)
	}
	table.Close()

	table.Disconnect(0, conn)
	if got := table.Snapshot(Spectator).Players[0].UserID; got != 1 {
		t.Fatalf("关掉的桌子不该再改座位，实际 0 号位变成 %d", got)
	}
}

// TestManagerCreate 自己发号、自己登记，房号唯一。
func TestManagerCreate(t *testing.T) {
	manager := NewManager()

	codes := make(map[string]bool, 32)
	lastID := uint(0)
	for i := 0; i < 32; i++ {
		table, code, err := manager.Create(3, Options{Seed: int64(i + 1)})
		if err != nil {
			t.Fatalf("第 %d 次建桌失败：%v", i+1, err)
		}
		if codes[code] {
			t.Fatalf("房号 %s 重复了", code)
		}
		codes[code] = true
		if len(code) != 6 {
			t.Fatalf("房号应当是 6 位，实际 %q", code)
		}
		if table.ID() <= lastID {
			t.Fatalf("编号应当递增，上一张 %d、这一张 %d", lastID, table.ID())
		}
		lastID = table.ID()

		if byCode, ok := manager.ByCode(code); !ok || byCode != table {
			t.Fatalf("房号 %s 应当查回同一张桌", code)
		}
	}
	if got := manager.Count(); got != 32 {
		t.Fatalf("应当登记 32 张桌，实际 %d", got)
	}
}

// TestManagerCreateRejectsBadCapacity 容量越界时不登记，编号也不会被占掉。
func TestManagerCreateRejectsBadCapacity(t *testing.T) {
	manager := NewManager()

	for _, capacity := range []int{0, 1, MaxSeats + 1} {
		if _, _, err := manager.Create(capacity, Options{}); err == nil {
			t.Fatalf("容量 %d 应当被拒", capacity)
		}
	}
	if got := manager.Count(); got != 0 {
		t.Fatalf("失败的建桌不该留下登记，实际 %d 张", got)
	}

	table, _, err := manager.Create(3, Options{})
	if err != nil {
		t.Fatalf("合法容量应当成功：%v", err)
	}
	if table.ID() != 1 {
		t.Fatalf("编号应当从 1 开始，实际 %d", table.ID())
	}
}

// TestManagerRemoveClearsCode 摘掉的桌子不能再被房号查到。
func TestManagerRemoveClearsCode(t *testing.T) {
	manager := NewManager()
	table, code, err := manager.Create(3, Options{})
	if err != nil {
		t.Fatalf("建桌失败：%v", err)
	}

	manager.Remove(table.ID())
	if _, ok := manager.Get(table.ID()); ok {
		t.Fatal("摘掉之后不该还能按编号取到")
	}
	if _, ok := manager.ByCode(code); ok {
		t.Fatal("摘掉之后不该还能按房号查到")
	}
	// 重复摘不该 panic。
	manager.Remove(table.ID())
}

// TestManagerReapIdleTables 空桌放久了会被回收；有人在线的一张都不许动。
func TestManagerReapIdleTables(t *testing.T) {
	manager := NewManager()

	idle, idleCode, err := manager.Create(3, Options{})
	if err != nil {
		t.Fatalf("建空桌失败：%v", err)
	}
	busy, busyCode, err := manager.Create(3, Options{})
	if err != nil {
		t.Fatalf("建有人桌失败：%v", err)
	}
	conn := &fakeConn{}
	if _, err := busy.Join(1, "自己", conn); err != nil {
		t.Fatalf("坐下失败：%v", err)
	}

	// 把两张表的最后活动时间都推到很久以前，模拟「空转了很久」。
	backdate(t, idle, IdleTimeout+time.Minute)
	backdate(t, busy, IdleTimeout+time.Minute)

	// 再建一张会顺手回收一次。
	if _, _, err := manager.Create(2, Options{}); err != nil {
		t.Fatalf("建桌失败：%v", err)
	}

	if _, ok := manager.Get(idle.ID()); ok {
		t.Fatal("没人连线的空桌应当被回收")
	}
	if _, ok := manager.ByCode(idleCode); ok {
		t.Fatal("回收之后房号也该一起清掉")
	}
	if _, ok := manager.Get(busy.ID()); !ok {
		t.Fatal("有人在线的那张桌不该被回收")
	}
	if _, ok := manager.ByCode(busyCode); !ok {
		t.Fatal("有人在线的那张桌房号不该丢")
	}
}

// backdate 把一张桌的最后活动时间往前调，用例不必真等十分钟。
func backdate(t *testing.T, table *Table, ago time.Duration) {
	t.Helper()

	table.mu.Lock()
	table.lastActive = time.Now().Add(-ago)
	table.mu.Unlock()
}

// card 造一张手牌，只用于手工摆局的用例。
func card(rank int, suit int) engine.Card {
	return engine.NewCard(rank, engine.Suit(suit))
}

// TestHintOnClosedTable 桌子关掉之后提示也不能再给：前端拿到的应该是一句明确的失败。
func TestHintOnClosedTable(t *testing.T) {
	table := newTestTable(t, 3)
	seatPlayers(t, table, 3)
	table.Close()

	if _, err := table.Hint(0); !errors.Is(err, ErrTableClosed) {
		t.Fatalf("关掉的桌子要提示应当返回 ErrTableClosed，实际 %v", err)
	}
}

// TestWatchReceivesBroadcasts 观战者跟着状态变化一起收帧，视角始终是观战视角。
func TestWatchReceivesBroadcasts(t *testing.T) {
	table := newTestTable(t, 3)
	players := seatPlayers(t, table, 3)

	watcher := &fakeConn{}
	if _, err := table.Watch(watcher); err != nil {
		t.Fatalf("观战失败：%v", err)
	}
	before := len(watcher.states())

	if err := table.Ready(0); err != nil {
		t.Fatalf("准备失败：%v", err)
	}
	if got := len(watcher.states()); got <= before {
		t.Fatal("观战者应当跟着收到状态")
	}
	if got := watcher.last(t); got.You != Spectator {
		t.Fatalf("观战者收到的应当是观战视角，实际 you=%d", got.You)
	}
	// 在座玩家也照常收到。
	if got := len(players[0].states()); got == 0 {
		t.Fatal("在座玩家应当收到状态")
	}
}

// TestDisconnectedPlayerTimesOutFast 轮到一个断线的人时不该再等满 30 秒：
// 没人看着屏幕，让他干等只会把另外两个人一起拖住。
func TestDisconnectedPlayerTimesOutFast(t *testing.T) {
	table, err := NewTable(1, 3, Options{
		BidTimeout:  time.Hour,
		PlayTimeout: time.Hour,
		BotDelay:    20 * time.Millisecond,
		Seed:        20261126,
	})
	if err != nil {
		t.Fatalf("建桌失败：%v", err)
	}
	defer table.Close()

	conns := seatPlayers(t, table, 3)
	readyAll(t, table)

	current := Seat(table.Snapshot(0).Bidding.Current)
	// 断开当前这一家，然后只等「短等待」那点时间。
	table.Disconnect(current, conns[current])

	waitFor(t, "断线的人被自动跳过", func() bool {
		view := table.Snapshot(Spectator)
		return view.Bidding != nil && view.Bidding.Bids[current] == 0
	})
}
