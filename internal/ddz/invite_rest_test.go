package ddz

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"forum-backend/internal/realtime"
)

// fakeHub 只记推送与在线名单，不真起 Hub。
//
// 邀请的三个分支（到达、接受、拒绝）都靠推送通知对方，推送内容本身不重要，
// 重要的是「推给了谁、推的是哪一种」——所以这里只留这两列。
type fakeHub struct {
	mu     sync.Mutex
	online []uint
	pushes []hubPush
}

// hubPush 是一条推送的记录。
type hubPush struct {
	userID uint
	kind   string
}

// newFakeHub 建一个在线名单为空的假 Hub。
func newFakeHub() *fakeHub {
	return &fakeHub{}
}

// Push 记下一条推送。
func (h *fakeHub) Push(userID uint, msg realtime.PushMessage) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pushes = append(h.pushes, hubPush{userID: userID, kind: msg.Type})
}

// IsOnline 判断某个人在不在线。
func (h *fakeHub) IsOnline(userID uint) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, id := range h.online {
		if id == userID {
			return true
		}
	}
	return false
}

// OnlineUserIDs 返回在线名单。
func (h *fakeHub) OnlineUserIDs() []uint {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]uint(nil), h.online...)
}

// setOnline 换一份在线名单。
func (h *fakeHub) setOnline(ids ...uint) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.online = append([]uint(nil), ids...)
}

// kindsTo 取出推给某个人的全部消息类型，按先后顺序。
func (h *fakeHub) kindsTo(userID uint) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	kinds := make([]string, 0, len(h.pushes))
	for _, push := range h.pushes {
		if push.userID == userID {
			kinds = append(kinds, push.kind)
		}
	}
	return kinds
}

// createTable 让某个用户开一桌，返回编号与房号。
func createTable(t *testing.T, server *restServer, user string, seats int) tableResp {
	t.Helper()

	status, body := server.do(t, http.MethodPost, "/api/ddz/tables", user, fmt.Sprintf(`{"seats":%d}`, seats))
	if status != http.StatusOK {
		t.Fatalf("开桌应当 200，实际 %d：%s", status, body.Message)
	}
	var table tableResp
	if err := json.Unmarshal(body.Data, &table); err != nil {
		t.Fatalf("解建桌响应失败：%v", err)
	}
	return table
}

// TestInviteFlow 邀请一条龙：发出 → 对方看到 → 接受 → 两人同桌 → 邀请人收到推送。
func TestInviteFlow(t *testing.T) {
	server := newRestServer(t)
	server.hub.setOnline(2)
	table := createTable(t, server, "1", 2)

	status, body := server.do(t, http.MethodPost, "/api/ddz/invites", "1",
		fmt.Sprintf(`{"to_user_id":2,"table_id":%d}`, table.TableID))
	if status != http.StatusOK {
		t.Fatalf("发邀请应当 200，实际 %d：%s", status, body.Message)
	}
	var sent inviteResp
	if err := json.Unmarshal(body.Data, &sent); err != nil {
		t.Fatalf("解邀请响应失败：%v", err)
	}
	if sent.Code != table.Code || sent.ExpiresIn <= 0 {
		t.Fatalf("邀请应当带上房号与有效期，实际 %+v", sent)
	}
	if kinds := server.hub.kindsTo(2); len(kinds) != 1 || kinds[0] != "ddz_invite" {
		t.Fatalf("被邀请人应当收到一条 ddz_invite，实际 %v", kinds)
	}

	// 对方拉 pending：一条，来自 1 号，带房号。
	status, body = server.do(t, http.MethodGet, "/api/ddz/invites/pending", "2", "")
	if status != http.StatusOK {
		t.Fatalf("拉邀请列表应当 200，实际 %d", status)
	}
	var pending []pendingInviteResp
	if err := json.Unmarshal(body.Data, &pending); err != nil {
		t.Fatalf("解邀请列表失败：%v", err)
	}
	if len(pending) != 1 || pending[0].InviteID != sent.InviteID || pending[0].From.UserID != 1 {
		t.Fatalf("待接受邀请不对：%+v", pending)
	}

	// 接受：座位上多一个人，邀请人收到 accepted。
	status, body = server.do(t, http.MethodPost, "/api/ddz/invites/"+sent.InviteID+"/accept", "2", "")
	if status != http.StatusOK {
		t.Fatalf("接受邀请应当 200，实际 %d：%s", status, body.Message)
	}
	var accepted acceptInviteResp
	if err := json.Unmarshal(body.Data, &accepted); err != nil {
		t.Fatalf("解接受响应失败：%v", err)
	}
	if accepted.TableID != table.TableID {
		t.Fatalf("接受邀请应当回到同一桌，实际 %d", accepted.TableID)
	}

	live, ok := server.manager.Get(table.TableID)
	if !ok {
		t.Fatal("接受邀请之后牌桌不该消失")
	}
	if got := countOccupied(live.Snapshot(Spectator)); got != 2 {
		t.Fatalf("接受之后桌上应当有 2 个人，实际 %d", got)
	}
	if kinds := server.hub.kindsTo(1); len(kinds) != 1 || kinds[0] != "ddz_invite_accepted" {
		t.Fatalf("邀请人应当收到 ddz_invite_accepted，实际 %v", kinds)
	}

	// 同一条邀请不能再用一次。
	if status, _ := server.do(t, http.MethodPost, "/api/ddz/invites/"+sent.InviteID+"/accept", "2", ""); status == http.StatusOK {
		t.Fatal("同一条邀请不该被接受两次")
	}
}

// TestInviteRejects 离线、自己、满桌、不在座位上都要拒绝，并且给出不同的状态码。
func TestInviteRejects(t *testing.T) {
	server := newRestServer(t)
	table := createTable(t, server, "1", 2)

	// 对方不在线：直接告诉他发房号更快。
	server.hub.setOnline()
	status, _ := server.do(t, http.MethodPost, "/api/ddz/invites", "1",
		fmt.Sprintf(`{"to_user_id":2,"table_id":%d}`, table.TableID))
	if status != http.StatusBadRequest {
		t.Fatalf("离线应当 400，实际 %d", status)
	}

	server.hub.setOnline(1, 2, 9)

	// 邀请自己。
	status, _ = server.do(t, http.MethodPost, "/api/ddz/invites", "1",
		fmt.Sprintf(`{"to_user_id":1,"table_id":%d}`, table.TableID))
	if status != http.StatusBadRequest {
		t.Fatalf("邀请自己应当 400，实际 %d", status)
	}

	// 邀请人不在这一桌。
	status, _ = server.do(t, http.MethodPost, "/api/ddz/invites", "9",
		fmt.Sprintf(`{"to_user_id":2,"table_id":%d}`, table.TableID))
	if status != http.StatusConflict {
		t.Fatalf("没坐下就邀请应当 409，实际 %d", status)
	}

	// 座位坐满：2 人房坐下两个人之后没有第三个位置。
	live, _ := server.manager.Get(table.TableID)
	if _, err := live.Join(2, "玩家2", nil); err != nil {
		t.Fatalf("第二个人坐下失败：%v", err)
	}
	status, _ = server.do(t, http.MethodPost, "/api/ddz/invites", "1",
		fmt.Sprintf(`{"to_user_id":9,"table_id":%d}`, table.TableID))
	if status != http.StatusConflict {
		t.Fatalf("人满之后邀请应当 409，实际 %d", status)
	}
}

// TestInviteDeclineAndCancel 拒绝与撤回都要通知对方，而且邀请立刻失效。
func TestInviteDeclineAndCancel(t *testing.T) {
	server := newRestServer(t)
	server.hub.setOnline(2, 3)

	first := createTable(t, server, "1", 3)

	_, body := server.do(t, http.MethodPost, "/api/ddz/invites", "1",
		fmt.Sprintf(`{"to_user_id":2,"table_id":%d}`, first.TableID))
	var sent inviteResp
	if err := json.Unmarshal(body.Data, &sent); err != nil {
		t.Fatalf("解邀请响应失败：%v", err)
	}

	if status, _ := server.do(t, http.MethodPost, "/api/ddz/invites/"+sent.InviteID+"/decline", "2", ""); status != http.StatusOK {
		t.Fatalf("拒绝邀请应当 200，实际 %d", status)
	}
	if kinds := server.hub.kindsTo(1); len(kinds) != 1 || kinds[0] != "ddz_invite_declined" {
		t.Fatalf("邀请人应当收到 ddz_invite_declined，实际 %v", kinds)
	}
	// 拒绝之后不能再接受。
	if status, _ := server.do(t, http.MethodPost, "/api/ddz/invites/"+sent.InviteID+"/accept", "2", ""); status == http.StatusOK {
		t.Fatal("拒绝过的邀请不该还能接受")
	}

	// 再发一条，这次由邀请人撤回。
	_, body = server.do(t, http.MethodPost, "/api/ddz/invites", "1",
		fmt.Sprintf(`{"to_user_id":3,"table_id":%d}`, first.TableID))
	var second inviteResp
	if err := json.Unmarshal(body.Data, &second); err != nil {
		t.Fatalf("解第二条邀请失败：%v", err)
	}
	if status, _ := server.do(t, http.MethodPost, "/api/ddz/invites/"+second.InviteID+"/cancel", "1", ""); status != http.StatusOK {
		t.Fatalf("撤回邀请应当 200，实际 %d", status)
	}
	if kinds := server.hub.kindsTo(3); len(kinds) != 2 || kinds[1] != "ddz_invite_cancelled" {
		t.Fatalf("被邀请人应当收到 ddz_invite_cancelled，实际 %v", kinds)
	}
	// 别人不能撤回我的邀请。
	_, body = server.do(t, http.MethodPost, "/api/ddz/invites", "1",
		fmt.Sprintf(`{"to_user_id":2,"table_id":%d}`, first.TableID))
	var third inviteResp
	_ = json.Unmarshal(body.Data, &third)
	if status, _ := server.do(t, http.MethodPost, "/api/ddz/invites/"+third.InviteID+"/cancel", "2", ""); status != http.StatusNotFound {
		t.Fatalf("非发起人撤回应当 404，实际 %d", status)
	}
}

// TestOnlineExcludesPlaying 正在牌桌上的人不出现在可邀请名单里，自己也不出现。
func TestOnlineExcludesPlaying(t *testing.T) {
	server := newRestServer(t)
	table := createTable(t, server, "3", 2)

	live, _ := server.manager.Get(table.TableID)
	if _, err := live.Join(4, "玩家4", nil); err != nil {
		t.Fatalf("第二个人坐下失败：%v", err)
	}
	if err := live.Ready(0); err != nil {
		t.Fatalf("准备失败：%v", err)
	}
	if err := live.Ready(1); err != nil {
		t.Fatalf("准备失败：%v", err)
	}
	if phase := live.Snapshot(Spectator).Phase; phase == PhaseWaiting {
		t.Fatal("两个人都准备好之后应当开局")
	}

	server.hub.setOnline(2, 3, 4)
	status, body := server.do(t, http.MethodGet, "/api/ddz/online", "1", "")
	if status != http.StatusOK {
		t.Fatalf("在线名单应当 200，实际 %d", status)
	}
	var online []onlineResp
	if err := json.Unmarshal(body.Data, &online); err != nil {
		t.Fatalf("解在线名单失败：%v", err)
	}
	if len(online) != 1 || online[0].UserID != 2 {
		t.Fatalf("只有 2 号该留在名单里（3、4 正在打），实际 %+v", online)
	}
}

// TestOnlineKeepsSettled 结算阶段的人还留在可邀请名单里。
//
// 这一局已经打完，人可能是等着下一局，也可能早就关页面走了——后者会一直
// 占着座位到空桌回收。按「占着桌」排除的话，他明明开着别的页面也邀请不到。
func TestOnlineKeepsSettled(t *testing.T) {
	server := newRestServer(t)
	table := createTable(t, server, "3", 2)

	live, _ := server.manager.Get(table.TableID)
	if _, err := live.Join(4, "玩家4", nil); err != nil {
		t.Fatalf("第二个人坐下失败：%v", err)
	}
	if err := live.Ready(0); err != nil {
		t.Fatalf("准备失败：%v", err)
	}
	if err := live.Ready(1); err != nil {
		t.Fatalf("准备失败：%v", err)
	}

	// 直接把阶段推到结算，省掉打完一整局（结算本身由 engine 的测试覆盖）。
	live.mu.Lock()
	live.phase = PhaseSettled
	live.mu.Unlock()

	server.hub.setOnline(2, 3, 4)
	status, body := server.do(t, http.MethodGet, "/api/ddz/online", "1", "")
	if status != http.StatusOK {
		t.Fatalf("在线名单应当 200，实际 %d", status)
	}
	var online []onlineResp
	if err := json.Unmarshal(body.Data, &online); err != nil {
		t.Fatalf("解在线名单失败：%v", err)
	}

	got := make(map[uint]bool, len(online))
	for _, item := range online {
		got[item.UserID] = true
	}
	for _, want := range []uint{2, 3, 4} {
		if !got[want] {
			t.Fatalf("%d 号应当在名单里（结算不算忙），实际 %+v", want, online)
		}
	}
}

// TestOnlineSkipsTableMates 已经和我坐在同一桌的人不该出现在可邀请名单里。
func TestOnlineSkipsTableMates(t *testing.T) {
	server := newRestServer(t)
	table := createTable(t, server, "3", 2)

	live, _ := server.manager.Get(table.TableID)
	if _, err := live.Join(4, "玩家4", nil); err != nil {
		t.Fatalf("第二个人坐下失败：%v", err)
	}

	server.hub.setOnline(2, 3, 4)
	status, body := server.do(t, http.MethodGet, "/api/ddz/online", "3", "")
	if status != http.StatusOK {
		t.Fatalf("在线名单应当 200，实际 %d", status)
	}
	var online []onlineResp
	if err := json.Unmarshal(body.Data, &online); err != nil {
		t.Fatalf("解在线名单失败：%v", err)
	}
	if len(online) != 1 || online[0].UserID != 2 {
		t.Fatalf("同桌的 4 号不该出现（自己也不出现），只该剩 2 号，实际 %+v", online)
	}
}

// TestLiveListsTables 大厅的围观列表：有人坐着的桌才列，空桌不列。
func TestLiveListsTables(t *testing.T) {
	server := newRestServer(t)
	table := createTable(t, server, "5", 3)

	status, body := server.do(t, http.MethodGet, "/api/ddz/live", "1", "")
	if status != http.StatusOK {
		t.Fatalf("围观列表应当 200，实际 %d", status)
	}
	var items []liveTableResp
	if err := json.Unmarshal(body.Data, &items); err != nil {
		t.Fatalf("解围观列表失败：%v", err)
	}
	if len(items) != 1 || items[0].TableID != table.TableID || items[0].Code != table.Code {
		t.Fatalf("应当列出刚开的那一桌，实际 %+v", items)
	}
	if items[0].Occupied != 1 {
		t.Fatalf("刚开桌应当只有 1 个人坐着，实际 %d", items[0].Occupied)
	}

	// 他走了之后这张桌只剩空位，不该再出现在列表里。
	if status, _ := server.do(t, http.MethodPost, fmt.Sprintf("/api/ddz/tables/%d/leave", table.TableID), "5", ""); status != http.StatusOK {
		t.Fatalf("离桌应当 200，实际 %d", status)
	}
	_, body = server.do(t, http.MethodGet, "/api/ddz/live", "1", "")
	if err := json.Unmarshal(body.Data, &items); err != nil {
		t.Fatalf("解围观列表失败：%v", err)
	}
	if len(items) != 0 {
		t.Fatalf("空桌不该出现在围观列表里，实际 %+v", items)
	}
}

// TestInviteAcceptMovesSeat 接受邀请的人如果原本坐在别的桌上，那张桌的座位要腾出来。
//
// 不腾的话他会在两张桌上各占一个位子：旧桌那边的人永远等不到他准备，
// 大厅里还会多出一张「有人在等」的僵尸桌。
func TestInviteAcceptMovesSeat(t *testing.T) {
	server := newRestServer(t)
	server.hub.setOnline(2)

	own := createTable(t, server, "2", 3)
	host := createTable(t, server, "1", 3)

	status, body := server.do(t, http.MethodPost, "/api/ddz/invites", "1",
		fmt.Sprintf(`{"to_user_id":2,"table_id":%d}`, host.TableID))
	if status != http.StatusOK {
		t.Fatalf("发邀请应当 200，实际 %d：%s", status, body.Message)
	}
	var sent inviteResp
	if err := json.Unmarshal(body.Data, &sent); err != nil {
		t.Fatalf("解邀请响应失败：%v", err)
	}

	status, body = server.do(t, http.MethodPost, "/api/ddz/invites/"+sent.InviteID+"/accept", "2", "")
	if status != http.StatusOK {
		t.Fatalf("接受邀请应当 200，实际 %d：%s", status, body.Message)
	}

	old, ok := server.manager.Get(own.TableID)
	if !ok {
		t.Fatal("他原来那张桌不该消失")
	}
	for _, p := range old.Snapshot(Spectator).Players {
		if p.UserID == 2 {
			t.Fatalf("原来那张桌的座位应当腾空，实际还坐在 %d 号位", p.Seat)
		}
	}
}
