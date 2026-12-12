package ddz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"forum-backend/internal/ddz/engine"
	"forum-backend/internal/gamekit"
	"forum-backend/internal/user"
	"forum-backend/pkg/jwt"
)

// fakeBriefs 是固定的昵称表：用例只关心「服务端有没有自己去查名字」，
// 不关心查的是哪个库。
type fakeBriefs struct{}

func (fakeBriefs) Briefs(_ context.Context, ids []uint) (map[uint]user.Brief, error) {
	out := make(map[uint]user.Brief, len(ids))
	for _, id := range ids {
		out[id] = user.Brief{ID: id, Nickname: fmt.Sprintf("用户%d", id)}
	}
	return out, nil
}

// newTestWSServer 起一个只挂了斗地主 WS 的 gin 服务。
func newTestWSServer(t *testing.T, manager *Manager) (string, *jwt.Manager) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	jwtManager, err := jwt.NewManager(strings.Repeat("k", 32), 15*time.Minute, time.Hour)
	if err != nil {
		t.Fatalf("构造 jwt manager 失败：%v", err)
	}

	router := gin.New()
	router.GET("/api/ws/ddz", NewWSHandler(manager, jwtManager, fakeBriefs{}, []string{"example.com"}).Serve)

	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server.URL, jwtManager
}

// wsClient 是一个测试用的牌桌连接，包一层处理信封。
type wsClient struct {
	t    *testing.T
	conn *websocket.Conn
}

// dialDDZ 连上牌桌。token 为空或 tableID 为 0 时按原样拼 URL，用于验参数分支。
//
// 第二个返回值是握手的状态码（握手没发生时为 0），不是 *http.Response：
// 用例只关心 401/400 这类状态，把整个响应交出去就得在每个调用点重复关 Body。
// 响应体在这里读完状态码就关掉，连接该复用还是该丢由 transport 决定。
func dialDDZ(t *testing.T, baseURL, token string, tableID uint) (*wsClient, int, error) {
	t.Helper()

	url := "ws" + strings.TrimPrefix(baseURL, "http") + "/api/ws/ddz?table_id=" + strconv.FormatUint(uint64(tableID), 10)
	if token != "" {
		url += "&token=" + token
	}
	conn, resp, err := websocket.DefaultDialer.Dial(url, nil)
	status := 0
	if resp != nil {
		status = resp.StatusCode
		// 握手失败时的响应体是一段说明文字，测试里没人读，直接关。
		_ = resp.Body.Close()
	}
	if err != nil {
		return nil, status, err
	}
	client := &wsClient{t: t, conn: conn}
	t.Cleanup(func() { _ = conn.Close() })
	return client, status, nil
}

// mustDial 连上并断言握手成功。
func mustDial(t *testing.T, baseURL string, jwtManager *jwt.Manager, userID uint, tableID uint) *wsClient {
	t.Helper()

	token, err := jwtManager.SignAccess(userID)
	if err != nil {
		t.Fatalf("签发 token 失败：%v", err)
	}
	client, _, err := dialDDZ(t, baseURL, token, tableID)
	if err != nil {
		t.Fatalf("%d 号用户连接失败：%v", userID, err)
	}
	return client
}

// send 发一条上行。
func (c *wsClient) send(msgType string, seq int, data any) {
	c.t.Helper()

	msg := map[string]any{"type": msgType, "seq": seq, "ts": time.Now().UnixMilli()}
	if data != nil {
		msg["data"] = data
	}
	if err := c.conn.WriteJSON(msg); err != nil {
		c.t.Fatalf("发 %s 失败：%v", msgType, err)
	}
}

// read 读一条下行，返回类型、seq 与原始包体。
func (c *wsClient) read() (string, int, json.RawMessage) {
	c.t.Helper()

	_ = c.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, data, err := c.conn.ReadMessage()
	if err != nil {
		c.t.Fatalf("读消息失败：%v", err)
	}
	var envelope struct {
		Type string          `json:"type"`
		Seq  int             `json:"seq"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		c.t.Fatalf("下行不是 JSON：%s", data)
	}
	return envelope.Type, envelope.Seq, envelope.Data
}

// state 一直读到满足条件的快照为止，中间的状态、聊天、提示帧都跳过。
func (c *wsClient) state(cond func(View) bool) View {
	c.t.Helper()

	for i := 0; i < 64; i++ {
		msgType, _, data := c.read()
		if msgType != TypeState {
			continue
		}
		var view View
		if err := json.Unmarshal(data, &view); err != nil {
			c.t.Fatalf("状态帧解不动：%v", err)
		}
		if cond(view) {
			return view
		}
	}
	c.t.Fatal("读了 64 条还没等到要的状态")
	return View{}
}

// seated 等到自己被安排到 seat 号位。
func (c *wsClient) seated(seat Seat) View {
	c.t.Helper()
	return c.state(func(view View) bool { return view.You == seat })
}

// mustError 读到与 seq 配对的错误，返回错误包体。
func (c *wsClient) mustError(seq int) gamekit.ErrorData {
	c.t.Helper()

	for i := 0; i < 64; i++ {
		msgType, gotSeq, data := c.read()
		if msgType != gamekit.TypeError || gotSeq != seq {
			continue
		}
		var payload gamekit.ErrorData
		if err := json.Unmarshal(data, &payload); err != nil {
			c.t.Fatalf("错误帧解不动：%v", err)
		}
		return payload
	}
	c.t.Fatalf("没等到 seq=%d 的错误", seq)
	return gamekit.ErrorData{}
}

// hint 要一次提示并返回牌。
func (c *wsClient) hint(seq int) []engine.Card {
	c.t.Helper()

	c.send(CmdHint, seq, nil)
	for i := 0; i < 64; i++ {
		msgType, gotSeq, data := c.read()
		if msgType != TypeHint || gotSeq != seq {
			continue
		}
		var payload struct {
			Cards []engine.Card `json:"cards"`
		}
		if err := json.Unmarshal(data, &payload); err != nil {
			c.t.Fatalf("提示帧解不动：%v", err)
		}
		return payload.Cards
	}
	c.t.Fatal("没等到提示")
	return nil
}

// newPlayTable 建一张读秒极长的桌子：用例自己控制每一步，不跟定时器抢时序。
func newPlayTable(t *testing.T, capacity int) (*Manager, *Table) {
	t.Helper()

	manager := NewManager()
	table, _, err := manager.Create(capacity, Options{
		BidTimeout:  time.Hour,
		PlayTimeout: time.Hour,
		BotDelay:    time.Hour,
		Seed:        20261126,
	})
	if err != nil {
		t.Fatalf("建桌失败：%v", err)
	}
	t.Cleanup(table.Close)
	return manager, table
}

// TestWSRejectsBadHandshake 鉴权与参数都在升级之前判掉，浏览器能直接看到 401 / 400。
func TestWSRejectsBadHandshake(t *testing.T) {
	manager, table := newPlayTable(t, 3)
	baseURL, jwtManager := newTestWSServer(t, manager)

	// 没带 token。
	_, status, err := dialDDZ(t, baseURL, "", table.ID())
	if err == nil {
		t.Fatal("没带 token 不该连上")
	}
	if status != http.StatusUnauthorized {
		t.Fatalf("应当是 401，实际 %d", status)
	}

	// token 是假的。
	_, status, err = dialDDZ(t, baseURL, "not-a-token", table.ID())
	if err == nil {
		t.Fatal("假 token 不该连上")
	}
	if status != http.StatusUnauthorized {
		t.Fatalf("应当是 401，实际 %d", status)
	}

	// 带了 token 但没有桌号。
	token, err := jwtManager.SignAccess(1)
	if err != nil {
		t.Fatalf("签发 token 失败：%v", err)
	}
	_, status, dialErr := dialDDZ(t, baseURL, token, 0)
	if dialErr == nil {
		t.Fatal("没有桌号不该连上")
	}
	if status != http.StatusBadRequest {
		t.Fatalf("应当是 400，实际 %d", status)
	}
}

// TestWSClosesWhenTableGone 桌子不在内存里时用关闭码告诉浏览器，
// 前端据此回大厅而不是反复重连。
func TestWSClosesWhenTableGone(t *testing.T) {
	manager, _ := newPlayTable(t, 3)
	baseURL, jwtManager := newTestWSServer(t, manager)
	client := mustDial(t, baseURL, jwtManager, 1, 999)

	_ = client.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		_, _, err := client.conn.ReadMessage()
		if err == nil {
			continue
		}
		var closeErr *websocket.CloseError
		if !errors.As(err, &closeErr) {
			t.Fatalf("没带关闭码就断了：%v", err)
		}
		if closeErr.Code != CloseTableGone {
			t.Fatalf("关闭码应当是 %d，实际 %d", CloseTableGone, closeErr.Code)
		}
		return
	}
}

// TestWSSeatsThreeAndStartsBidding 三个人按顺序坐下、准备，然后进入叫地主。
func TestWSSeatsThreeAndStartsBidding(t *testing.T) {
	manager, table := newPlayTable(t, 3)
	baseURL, jwtManager := newTestWSServer(t, manager)

	clients := make([]*wsClient, 3)
	for i := range clients {
		clients[i] = mustDial(t, baseURL, jwtManager, uint(i+1), table.ID())
		view := clients[i].seated(Seat(i))
		if got := view.Players[i].Nickname; got != fmt.Sprintf("用户%d", i+1) {
			t.Fatalf("昵称应当是服务端查出来的，实际 %q", got)
		}
	}

	for i, client := range clients {
		client.send(CmdReady, 1, nil)
		if i < len(clients)-1 {
			// 还差一个人没准备，阶段不该动。
			view := client.state(func(v View) bool { return v.Players[i].Ready })
			if view.Phase != PhaseWaiting {
				t.Fatalf("还有人在等，不该开局，实际 %s", view.Phase)
			}
		}
	}

	view := clients[0].state(func(v View) bool { return v.Phase == PhaseBidding })
	if got := len(view.Hand); got != 17 {
		t.Fatalf("三家各 17 张，实际 %d 张", got)
	}
	if view.Seats != 3 {
		t.Fatalf("本局应当 3 个人，实际 %d", view.Seats)
	}
	if view.Bidding == nil || view.Bidding.Current < 0 {
		t.Fatal("叫地主阶段应当带叫分快照")
	}
	if len(view.Bottom) != 0 {
		t.Fatalf("叫地主结束前不该下发底牌，实际 %d 张", len(view.Bottom))
	}
}

// TestWSRunsBiddingAndATrick 走完「叫分 → 亮底牌 → 出牌 → 两家过牌」，
// 顺便验三条错误：抢着叫分、等分、抢着出牌。
func TestWSRunsBiddingAndATrick(t *testing.T) {
	manager, table := newPlayTable(t, 3)
	baseURL, jwtManager := newTestWSServer(t, manager)

	clients := make([]*wsClient, 3)
	bySeat := make(map[Seat]*wsClient, 3)
	for i := range clients {
		clients[i] = mustDial(t, baseURL, jwtManager, uint(i+1), table.ID())
		view := clients[i].seated(Seat(i))
		bySeat[view.You] = clients[i]
	}
	for _, client := range clients {
		client.send(CmdReady, 1, nil)
	}

	view := clients[0].state(func(v View) bool { return v.Phase == PhaseBidding })
	first := Seat(view.Bidding.Current)
	next := Seat((int(first) + 1) % 3)
	third := Seat((int(next) + 1) % 3)

	// 不是当前这家叫的分要拒掉。
	bySeat[next].send(CmdBid, 2, map[string]int{"score": 1})
	if got := bySeat[next].mustError(2); got.Code != CodeNotYourTurn {
		t.Fatalf("抢叫应当返回 %s，实际 %s（%s）", CodeNotYourTurn, got.Code, got.Message)
	}

	// 头家叫 1 分，下家叫同样的 1 分要被拒（必须严格加价）。
	bySeat[first].send(CmdBid, 3, map[string]int{"score": 1})
	bySeat[first].state(func(v View) bool {
		return v.Bidding != nil && v.Bidding.Bids[first] == 1
	})
	bySeat[next].send(CmdBid, 4, map[string]int{"score": 1})
	if got := bySeat[next].mustError(4); got.Code != CodeBadBid {
		t.Fatalf("等分应当返回 %s，实际 %s（%s）", CodeBadBid, got.Code, got.Message)
	}

	// 下家叫满 3 分，立刻坐庄，不用等第三家。
	landlord := next
	bySeat[landlord].send(CmdBid, 5, map[string]int{"score": engine.MaxBid})

	// 先读地主自己那份：它才有手牌。同一条连接读过的帧不会再出现，
	// 所以通用断言也拿这一份，不再单独向 0 号位要一遍。
	landlordClient := bySeat[landlord]
	landlordView := landlordClient.state(func(v View) bool { return v.Phase == PhasePlaying })
	if len(landlordView.Bottom) != 3 {
		t.Fatalf("出牌阶段应当亮出 3 张底牌，实际 %d 张", len(landlordView.Bottom))
	}
	if landlordView.Trick == nil || landlordView.Trick.Current != int(landlord) {
		t.Fatal("地主先出")
	}
	if got := len(landlordView.Hand); got != 20 {
		t.Fatalf("地主应当 20 张，实际 %d 张", got)
	}

	// 不是地主的人先出一张：要被拒成「还没轮到你」。
	other := bySeat[third]
	otherView := other.state(func(v View) bool { return v.Phase == PhasePlaying })
	other.send(CmdPlay, 6, map[string]any{"cards": otherView.Hand[:1]})
	if got := other.mustError(6); got.Code != CodeNotYourTurn {
		t.Fatalf("抢出应当返回 %s，实际 %s（%s）", CodeNotYourTurn, got.Code, got.Message)
	}

	// 地主按提示领出。
	cards := landlordClient.hint(7)
	if len(cards) == 0 {
		t.Fatal("领出时提示不能是空")
	}
	landlordClient.send(CmdPlay, 8, map[string]any{"cards": cards})
	afterLead := landlordClient.state(func(v View) bool {
		return v.Trick != nil && v.Trick.LastSeat == int(landlord) && !v.Trick.Free
	})
	if got := len(afterLead.Trick.Last.Cards); got != len(cards) {
		t.Fatalf("场上的牌应当是刚出的 %d 张，实际 %d 张", len(cards), got)
	}

	// 跟着出牌顺序依次过牌，两家都过之后场上作废，回到地主重新领出。
	// 顺序从快照里取，不写死：地主坐哪一位决定了谁先跟。
	turn := Seat(afterLead.Trick.Current)
	for i := 0; i < 2; i++ {
		bySeat[turn].send(CmdPass, 9+i, nil)
		turn = Seat((int(turn) + 1) % 3)
	}
	free := landlordClient.state(func(v View) bool { return v.Trick != nil && v.Trick.Free })
	if free.Trick.Current != int(landlord) {
		t.Fatalf("两家都过之后应当回到 %d 号位重新领出，实际 %d", landlord, free.Trick.Current)
	}
}

// TestWSSpectatorSeesNoHands 坐不上就观战：能看到全场，但拿不到任何手牌，也不能操作。
func TestWSSpectatorSeesNoHands(t *testing.T) {
	manager, table := newPlayTable(t, 3)
	baseURL, jwtManager := newTestWSServer(t, manager)

	// 先全部坐下再准备：准备满在座真人就开局，中途进来的人只能观战。
	clients := make([]*wsClient, 3)
	for i := range clients {
		clients[i] = mustDial(t, baseURL, jwtManager, uint(i+1), table.ID())
		clients[i].seated(Seat(i))
	}
	for _, client := range clients {
		client.send(CmdReady, 1, nil)
	}

	// 第四个人进来时已经在叫地主，坐不下只能看。
	spectator := mustDial(t, baseURL, jwtManager, 99, table.ID())
	view := spectator.seated(Spectator)
	if len(view.Hand) != 0 {
		t.Fatalf("观战者不该拿到手牌，实际 %d 张", len(view.Hand))
	}
	if len(view.Players) != 3 {
		t.Fatalf("观战者应当看到 3 个座位，实际 %d", len(view.Players))
	}

	spectator.send(CmdReady, 4, nil)
	if got := spectator.mustError(4); got.Code != CodeNotSeated {
		t.Fatalf("观战者操作应当返回 %s，实际 %s", CodeNotSeated, got.Code)
	}
}

// TestWSChatReachesEveryone 聊天是独立下行，观战者也收得到。
func TestWSChatReachesEveryone(t *testing.T) {
	manager, table := newPlayTable(t, 2)
	baseURL, jwtManager := newTestWSServer(t, manager)

	first := mustDial(t, baseURL, jwtManager, 1, table.ID())
	first.seated(0)
	second := mustDial(t, baseURL, jwtManager, 2, table.ID())
	second.seated(1)
	// 2 人房，坐满了，第三个人只能看。
	watcher := mustDial(t, baseURL, jwtManager, 3, table.ID())
	watcher.seated(Spectator)

	first.send(CmdChat, 3, map[string]string{"text": "  你好  "})

	for name, client := range map[string]*wsClient{"对手": second, "观战": watcher} {
		got := readChat(t, client)
		if got.Text != "你好" {
			t.Fatalf("%s收到的应当是去掉首尾空白的原文，实际 %q", name, got.Text)
		}
		if got.Seat != 0 {
			t.Fatalf("%s收到的聊天应当标明 0 号位，实际 %d", name, got.Seat)
		}
	}
}

// readChat 读到一条聊天。
func readChat(t *testing.T, client *wsClient) ChatView {
	t.Helper()

	for i := 0; i < 64; i++ {
		msgType, _, data := client.read()
		if msgType != gamekit.TypeChat {
			continue
		}
		var chat ChatView
		if err := json.Unmarshal(data, &chat); err != nil {
			t.Fatalf("聊天帧解不动：%v", err)
		}
		return chat
	}
	t.Fatal("没收到聊天")
	return ChatView{}
}

// TestWSDisconnectWaitingFreesSeat 等待阶段断线就腾座位，别人能补上来。
func TestWSDisconnectWaitingFreesSeat(t *testing.T) {
	manager, table := newPlayTable(t, 3)
	baseURL, jwtManager := newTestWSServer(t, manager)

	first := mustDial(t, baseURL, jwtManager, 1, table.ID())
	first.seated(0)

	_ = first.conn.Close()
	waitFor(t, "座位被腾出来", func() bool {
		view := table.Snapshot(Spectator)
		return view.Players[0].UserID == 0
	})

	second := mustDial(t, baseURL, jwtManager, 2, table.ID())
	second.seated(0)
}

// TestWSDisconnectPlayingKeepsSeat 开局之后断线只摘连接，座位与手牌都留着：
// 网络抖一下就丢位置，是玩家最不能接受的。
func TestWSDisconnectPlayingKeepsSeat(t *testing.T) {
	manager, table := newPlayTable(t, 3)
	baseURL, jwtManager := newTestWSServer(t, manager)

	clients := make([]*wsClient, 3)
	for i := range clients {
		clients[i] = mustDial(t, baseURL, jwtManager, uint(i+1), table.ID())
		clients[i].seated(Seat(i))
	}
	for _, client := range clients {
		client.send(CmdReady, 1, nil)
	}
	waitPhase(t, table, PhaseBidding)

	before := table.Snapshot(Spectator)
	handSize := before.Players[0].Count
	if handSize == 0 {
		t.Fatal("叫地主阶段应当已经发了牌")
	}

	_ = clients[0].conn.Close()
	waitFor(t, "0 号位变成离线", func() bool {
		return !table.Snapshot(Spectator).Players[0].Online
	})

	after := table.Snapshot(Spectator)
	if after.Players[0].UserID != 1 {
		t.Fatalf("断线不该丢座位，实际 0 号位已经换成了 %d", after.Players[0].UserID)
	}
	if got := after.Players[0].Count; got != handSize {
		t.Fatalf("断线不该丢手牌，应当还剩 %d 张，实际 %d 张", handSize, got)
	}

	// 重连回来还是同一个座位，手牌也还在。
	again := mustDial(t, baseURL, jwtManager, 1, table.ID())
	view := again.seated(0)
	if len(view.Hand) != handSize {
		t.Fatalf("重连应当拿回 %d 张手牌，实际 %d 张", handSize, len(view.Hand))
	}
}

// waitPhase 等到牌桌进入某个阶段，返回当时的快照。
func waitPhase(t *testing.T, table *Table, phase Phase) View {
	t.Helper()

	var view View
	waitFor(t, "阶段变成 "+string(phase), func() bool {
		view = table.Snapshot(Spectator)
		return view.Phase == phase
	})
	return view
}

// waitFor 轮询直到条件成立，超时就失败。断线处理在服务端协程里跑，
// 只能这样等，不能用固定 sleep 猜时间。
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("等了 3 秒还没等到：%s", what)
}

// errBriefs 让「查昵称」失败，用来验兜底名字。
type errBriefs struct{}

func (errBriefs) Briefs(context.Context, []uint) (map[uint]user.Brief, error) {
	return nil, errors.New("库挂了")
}

// emptyBriefs 查得到人，但只有用户名、没设昵称。
type emptyBriefs struct{}

func (emptyBriefs) Briefs(_ context.Context, ids []uint) (map[uint]user.Brief, error) {
	out := make(map[uint]user.Brief, len(ids))
	for _, id := range ids {
		out[id] = user.Brief{ID: id, Username: "someone"}
	}
	return out, nil
}

// ghostBriefs 查不到这个人（比如账号已经被删）。
type ghostBriefs struct{}

func (ghostBriefs) Briefs(context.Context, []uint) (map[uint]user.Brief, error) {
	return map[uint]user.Brief{}, nil
}

// TestNicknameFallbacks 昵称查不到不该让人坐不进来，用「玩家+编号」兜住。
func TestNicknameFallbacks(t *testing.T) {
	ctx := context.Background()

	noUsers := NewWSHandler(NewManager(), nil, nil, nil)
	if got := noUsers.nickname(ctx, 42); got != "玩家42" {
		t.Fatalf("没接用户服务时应当是 玩家42，实际 %q", got)
	}

	broken := NewWSHandler(NewManager(), nil, errBriefs{}, nil)
	if got := broken.nickname(ctx, 7); got != "玩家7" {
		t.Fatalf("查询失败时应当是 玩家7，实际 %q", got)
	}

	// 没设昵称就用用户名：直接显示「玩家8」等于把账号 id 写在牌桌上。
	empty := NewWSHandler(NewManager(), nil, emptyBriefs{}, nil)
	if got := empty.nickname(ctx, 8); got != "someone" {
		t.Fatalf("没设昵称时应当用用户名，实际 %q", got)
	}

	// 查不到人（账号已删）才用兜底名字。
	ghost := NewWSHandler(NewManager(), nil, ghostBriefs{}, nil)
	if got := ghost.nickname(ctx, 8); got != "玩家8" {
		t.Fatalf("查不到账号时应当是 玩家8，实际 %q", got)
	}

	// REST 侧同一套规则。
	rest := NewHandler(NewManager(), nil, NewInvites(), nil)
	if got := rest.nickname(ctx, 9); got != "玩家9" {
		t.Fatalf("REST 侧也应当兜底成 玩家9，实际 %q", got)
	}
}

// TestWSRejectsBadCommands 脏包、不认识的指令、阶段不对的指令都要一条明确的错误，
// 不能让连接静默吞掉。
func TestWSRejectsBadCommands(t *testing.T) {
	manager, table := newPlayTable(t, 3)
	baseURL, jwtManager := newTestWSServer(t, manager)

	clients := make([]*wsClient, 3)
	for i := range clients {
		clients[i] = mustDial(t, baseURL, jwtManager, uint(i+1), table.ID())
		clients[i].seated(Seat(i))
	}
	first := clients[0]

	// 不认识的指令。
	first.send("dance", 11, nil)
	if got := first.mustError(11); got.Code != CodeBadParams {
		t.Fatalf("不认识的指令应当返回 %s，实际 %s", CodeBadParams, got.Code)
	}

	// 包体类型不对（data 应该是对象）。
	if err := first.conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"bid","seq":12,"data":"nope"}`)); err != nil {
		t.Fatalf("发脏包失败：%v", err)
	}
	if got := first.mustError(12); got.Code != CodeBadParams {
		t.Fatalf("脏包应当返回 %s，实际 %s", CodeBadParams, got.Code)
	}

	// 不带包体的叫分按「不叫」处理，走到阶段判断再被拒。
	first.send(CmdBid, 17, nil)
	if got := first.mustError(17); got.Code != CodeWrongPhase {
		t.Fatalf("准备阶段叫分应当返回 %s，实际 %s", CodeWrongPhase, got.Code)
	}

	// 还没开局就要提示：阶段不对。
	first.send(CmdHint, 13, nil)
	if got := first.mustError(13); got.Code != CodeWrongPhase {
		t.Fatalf("准备阶段要提示应当返回 %s，实际 %s", CodeWrongPhase, got.Code)
	}

	// 还没打完就要重开：阶段不对。
	first.send(CmdRestart, 14, nil)
	if got := first.mustError(14); got.Code != CodeWrongPhase {
		t.Fatalf("没打完就重开应当返回 %s，实际 %s", CodeWrongPhase, got.Code)
	}

	// 聊天脏包要给 bad_params，不能静默吞掉。
	if err := first.conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"chat","seq":15,"data":"nope"}`)); err != nil {
		t.Fatalf("发脏包失败：%v", err)
	}
	if got := first.mustError(15); got.Code != CodeBadParams {
		t.Fatalf("聊天脏包应当返回 %s，实际 %s", CodeBadParams, got.Code)
	}

	// 准备与重开不带包体，多发的 data 一律忽略，只看阶段：
	// 这里仍在准备阶段，重开依旧被拒成阶段错。
	if err := first.conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"restart","seq":16,"data":"nope"}`)); err != nil {
		t.Fatalf("发脏包失败：%v", err)
	}
	if got := first.mustError(16); got.Code != CodeWrongPhase {
		t.Fatalf("带多余包体的重开应当按阶段判，实际 %s", got.Code)
	}
}

// TestWSRequiresUpgrade 不带 Upgrade 头的普通请求走不到升级，直接按 HTTP 返回。
func TestWSRequiresUpgrade(t *testing.T) {
	manager, table := newPlayTable(t, 3)
	baseURL, jwtManager := newTestWSServer(t, manager)

	token, err := jwtManager.SignAccess(1)
	if err != nil {
		t.Fatalf("签发 token 失败：%v", err)
	}
	url := baseURL + "/api/ws/ddz?table_id=" + strconv.FormatUint(uint64(table.ID()), 10) + "&token=" + token

	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("请求失败：%v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusSwitchingProtocols {
		t.Fatal("没有 Upgrade 头不该升级成功")
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("应当是 400，实际 %d", resp.StatusCode)
	}
}

// TestWSSpectatorFullCloses 坐不下、观战也满了：用关闭码告诉浏览器别再重试。
func TestWSSpectatorFullCloses(t *testing.T) {
	manager, table := newPlayTable(t, 2)

	// 两个座位先占满，观战名额也用假连接占满，这样新连接两边都进不去。
	for i := 0; i < 2; i++ {
		if _, err := table.Join(uint(i+1), fmt.Sprintf("玩家%d", i+1), &fakeConn{}); err != nil {
			t.Fatalf("坐下失败：%v", err)
		}
	}
	for i := 0; i < MaxWatchers; i++ {
		if _, err := table.Watch(&fakeConn{}); err != nil {
			t.Fatalf("观战失败：%v", err)
		}
	}

	baseURL, jwtManager := newTestWSServer(t, manager)
	client := mustDial(t, baseURL, jwtManager, 99, table.ID())

	_ = client.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		_, _, err := client.conn.ReadMessage()
		if err == nil {
			continue
		}
		var closeErr *websocket.CloseError
		if !errors.As(err, &closeErr) {
			t.Fatalf("没带关闭码就断了：%v", err)
		}
		if closeErr.Code != CloseSpectatorFull {
			t.Fatalf("关闭码应当是 %d，实际 %d", CloseSpectatorFull, closeErr.Code)
		}
		return
	}
}

// TestWSServeClosesOnClosedTable 桌子还在登记表里但已经关掉：也走「桌已关闭」。
func TestWSServeClosesOnClosedTable(t *testing.T) {
	manager, table := newPlayTable(t, 3)
	table.Close()
	baseURL, jwtManager := newTestWSServer(t, manager)

	client := mustDial(t, baseURL, jwtManager, 1, table.ID())
	_ = client.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		_, _, err := client.conn.ReadMessage()
		if err == nil {
			continue
		}
		var closeErr *websocket.CloseError
		if !errors.As(err, &closeErr) {
			t.Fatalf("没带关闭码就断了：%v", err)
		}
		if closeErr.Code != CloseTableGone {
			t.Fatalf("关闭码应当是 %d，实际 %d", CloseTableGone, closeErr.Code)
		}
		return
	}
}
