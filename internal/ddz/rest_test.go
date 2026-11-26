package ddz

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// apiBody 是全项目统一的响应包体。这里只关心 data 与 message。
type apiBody struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// restServer 起一个挂了斗地主 REST 接口的服务。
//
// 用户身份用请求头 X-Test-User 模拟：真路由里这条链路由 JWTAuth 负责，
// 这里只关心 handler 拿到 userID 之后做了什么。
type restServer struct {
	manager *Manager
	invites *Invites
	hub     *fakeHub
	router  *gin.Engine
}

func newRestServer(t *testing.T) *restServer {
	t.Helper()
	gin.SetMode(gin.TestMode)

	manager := NewManager()
	invites := NewInvites()
	hub := newFakeHub()
	handler := NewHandler(manager, fakeBriefs{}, invites, hub)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		if raw := c.GetHeader("X-Test-User"); raw != "" {
			id, err := strconv.ParseUint(raw, 10, 64)
			if err == nil {
				c.Set("userID", uint(id))
			}
		}
	})
	router.POST("/api/ddz/tables", handler.CreateTable)
	router.POST("/api/ddz/tables/join", handler.JoinTable)
	router.GET("/api/ddz/my-table", handler.MyTable)
	router.GET("/api/ddz/tables/:id", handler.Table)
	router.POST("/api/ddz/tables/:id/leave", handler.LeaveTable)
	router.GET("/api/ddz/online", handler.Online)
	router.GET("/api/ddz/live", handler.Live)
	router.GET("/api/ddz/invites/pending", handler.PendingInvites)
	router.POST("/api/ddz/invites", handler.CreateInvite)
	router.POST("/api/ddz/invites/:id/accept", handler.AcceptInvite)
	router.POST("/api/ddz/invites/:id/decline", handler.DeclineInvite)
	router.POST("/api/ddz/invites/:id/cancel", handler.CancelInvite)

	return &restServer{manager: manager, invites: invites, hub: hub, router: router}
}

// do 发一次请求，返回状态码与解析后的包体。
func (s *restServer) do(t *testing.T, method, path, user, body string) (int, apiBody) {
	t.Helper()

	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if user != "" {
		req.Header.Set("X-Test-User", user)
	}

	recorder := httptest.NewRecorder()
	s.router.ServeHTTP(recorder, req)

	var payload apiBody
	if recorder.Body.Len() > 0 {
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatalf("响应不是 JSON：%s", recorder.Body.String())
		}
	}
	return recorder.Code, payload
}

// dataOf 把包体里的 data 解成指定类型。
func dataOf[T any](t *testing.T, payload apiBody) T {
	t.Helper()

	var out T
	if err := json.Unmarshal(payload.Data, &out); err != nil {
		t.Fatalf("data 解不成目标类型：%v", err)
	}
	return out
}

// TestRestCreateTable 建桌默认坐进去，房号是六位数字。
func TestRestCreateTable(t *testing.T) {
	server := newRestServer(t)

	code, payload := server.do(t, http.MethodPost, "/api/ddz/tables", "7", `{"seats":3}`)
	if code != http.StatusOK {
		t.Fatalf("建桌应当成功，实际 %d：%s", code, payload.Message)
	}
	created := dataOf[tableResp](t, payload)
	if created.TableID == 0 {
		t.Fatal("应当返回牌桌编号")
	}
	if len(created.Code) != 6 {
		t.Fatalf("房号应当是 6 位，实际 %q", created.Code)
	}
	if created.Capacity != 3 {
		t.Fatalf("容量应当是 3，实际 %d", created.Capacity)
	}

	// 建桌的人已经在 0 号位上，昵称由服务端查出来。
	table, ok := server.manager.Get(created.TableID)
	if !ok {
		t.Fatal("建完桌应当能在登记表里取到")
	}
	view := table.Snapshot(Spectator)
	if view.Players[0].UserID != 7 || view.Players[0].Nickname != "用户7" {
		t.Fatalf("建桌的人应当坐在 0 号位，实际 %+v", view.Players[0])
	}

	// 房号也能反查到这张桌。
	if byCode, ok := server.manager.ByCode(created.Code); !ok || byCode.ID() != created.TableID {
		t.Fatalf("房号 %s 应当能查回编号 %d", created.Code, created.TableID)
	}
}

// TestRestCreateTableDefaults 空请求体按 3 人开，容量越界要拒。
func TestRestCreateTableDefaults(t *testing.T) {
	server := newRestServer(t)

	code, payload := server.do(t, http.MethodPost, "/api/ddz/tables", "1", "")
	if code != http.StatusOK {
		t.Fatalf("空请求体应当按默认人数开桌，实际 %d：%s", code, payload.Message)
	}
	if got := dataOf[tableResp](t, payload).Capacity; got != MinTableSeats {
		t.Fatalf("默认应当 %d 人，实际 %d", MinTableSeats, got)
	}

	for _, body := range []string{`{"seats":1}`, `{"seats":5}`, `{"seats":-1}`} {
		code, _ := server.do(t, http.MethodPost, "/api/ddz/tables", "1", body)
		if code != http.StatusBadRequest {
			t.Fatalf("%s 应当被拒成 400，实际 %d", body, code)
		}
	}
}

// TestRestNeedsLogin 没有登录态时一律 401，一条都不能放过。
func TestRestNeedsLogin(t *testing.T) {
	server := newRestServer(t)

	cases := []struct{ method, path, body string }{
		{http.MethodPost, "/api/ddz/tables", `{}`},
		{http.MethodPost, "/api/ddz/tables/join", `{"code":"123456"}`},
		{http.MethodGet, "/api/ddz/tables/1", ""},
		{http.MethodPost, "/api/ddz/tables/1/leave", ""},
	}
	for _, c := range cases {
		code, _ := server.do(t, c.method, c.path, "", c.body)
		if code != http.StatusUnauthorized {
			t.Fatalf("%s %s 应当 401，实际 %d", c.method, c.path, code)
		}
	}
}

// TestRestJoinByCode 按房号进桌，拿到同一个编号；房号不对给 404。
func TestRestJoinByCode(t *testing.T) {
	server := newRestServer(t)

	_, payload := server.do(t, http.MethodPost, "/api/ddz/tables", "1", `{"seats":2}`)
	created := dataOf[tableResp](t, payload)

	code, joined := server.do(t, http.MethodPost, "/api/ddz/tables/join", "2", `{"code":"`+created.Code+`"}`)
	if code != http.StatusOK {
		t.Fatalf("按房号进桌应当成功，实际 %d：%s", code, joined.Message)
	}
	if got := dataOf[tableResp](t, joined).TableID; got != created.TableID {
		t.Fatalf("应当进同一张桌 %d，实际 %d", created.TableID, got)
	}

	code, _ = server.do(t, http.MethodPost, "/api/ddz/tables/join", "2", `{"code":"000000"}`)
	if code != http.StatusNotFound {
		t.Fatalf("房号不存在应当 404，实际 %d", code)
	}
	code, _ = server.do(t, http.MethodPost, "/api/ddz/tables/join", "2", `{}`)
	if code != http.StatusBadRequest {
		t.Fatalf("没给房号应当 400，实际 %d", code)
	}
}

// TestRestTableInfo 概况只给公开信息，不带任何手牌。
func TestRestTableInfo(t *testing.T) {
	server := newRestServer(t)

	_, payload := server.do(t, http.MethodPost, "/api/ddz/tables", "1", `{"seats":3}`)
	created := dataOf[tableResp](t, payload)

	code, info := server.do(t, http.MethodGet, "/api/ddz/tables/"+strconv.FormatUint(uint64(created.TableID), 10), "2", "")
	if code != http.StatusOK {
		t.Fatalf("看概况应当成功，实际 %d：%s", code, info.Message)
	}
	detail := dataOf[tableInfo](t, info)
	if detail.TableID != created.TableID || detail.Phase != PhaseWaiting {
		t.Fatalf("概况不对：%+v", detail)
	}
	if len(detail.Players) != 3 {
		t.Fatalf("3 人桌应当给 3 个座位，实际 %d", len(detail.Players))
	}
	if detail.Players[0].UserID != 1 {
		t.Fatalf("0 号位应当是建桌的人，实际 %+v", detail.Players[0])
	}

	code, _ = server.do(t, http.MethodGet, "/api/ddz/tables/999", "2", "")
	if code != http.StatusNotFound {
		t.Fatalf("桌子不在应当 404，实际 %d", code)
	}
}

// TestRestLeaveTable 离开之后座位就空了，别人能补上来。
func TestRestLeaveTable(t *testing.T) {
	server := newRestServer(t)

	_, payload := server.do(t, http.MethodPost, "/api/ddz/tables", "1", `{"seats":2}`)
	created := dataOf[tableResp](t, payload)
	path := "/api/ddz/tables/" + strconv.FormatUint(uint64(created.TableID), 10)

	if code, body := server.do(t, http.MethodPost, path+"/leave", "1", ""); code != http.StatusOK {
		t.Fatalf("离开应当成功，实际 %d：%s", code, body.Message)
	}
	table, _ := server.manager.Get(created.TableID)
	if got := table.Snapshot(Spectator).Players[0].UserID; got != 0 {
		t.Fatalf("0 号位应当空出来，实际还坐着 %d", got)
	}

	// 本来就不在座位上：依然算成功，否则前端每次退出都要弹错。
	if code, _ := server.do(t, http.MethodPost, path+"/leave", "99", ""); code != http.StatusOK {
		t.Fatalf("不在座位上退出也应当成功，实际 %d", code)
	}
}

// TestRestCreateTableBadJSON 包体不是 JSON 时给 400，不要 500。
func TestRestCreateTableBadJSON(t *testing.T) {
	server := newRestServer(t)

	code, _ := server.do(t, http.MethodPost, "/api/ddz/tables", "1", `{"seats":`)
	if code != http.StatusBadRequest {
		t.Fatalf("脏包应当 400，实际 %d", code)
	}
}

// TestRestNicknameFallback 昵称查不到也用兜底名字坐下，不能因此开不了桌。
func TestRestNicknameFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := map[string]struct {
		briefs UserBriefs
		want   string
	}{
		"查询失败":  {briefs: errBriefs{}, want: "玩家5"},
		"只有用户名": {briefs: emptyBriefs{}, want: "someone"},
		"查不到人":  {briefs: ghostBriefs{}, want: "玩家5"},
		"没接服务":  {briefs: nil, want: "玩家5"},
	}
	for name, c := range cases {
		manager := NewManager()
		handler := NewHandler(manager, c.briefs, NewInvites(), nil)
		router := gin.New()
		router.Use(func(c *gin.Context) { c.Set("userID", uint(5)) })
		router.POST("/api/ddz/tables", handler.CreateTable)

		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/ddz/tables", strings.NewReader(`{"seats":2}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, req)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s 时也应当能开桌，实际 %d：%s", name, recorder.Code, recorder.Body.String())
		}

		table, ok := manager.Get(1)
		if !ok {
			t.Fatalf("%s 时应当建出 1 号桌", name)
		}
		if got := table.Snapshot(Spectator).Players[0].Nickname; got != c.want {
			t.Fatalf("%s 时昵称应当是 %q，实际 %q", name, c.want, got)
		}
	}
}

// TestRestLeaveClosedTable 桌子已经关掉再点退出：给 409 说明「现在离不开」，
// 而不是假装成功留下一个幽灵座位。
func TestRestLeaveClosedTable(t *testing.T) {
	server := newRestServer(t)

	_, payload := server.do(t, http.MethodPost, "/api/ddz/tables", "1", `{"seats":2}`)
	created := dataOf[tableResp](t, payload)

	table, ok := server.manager.Get(created.TableID)
	if !ok {
		t.Fatal("应当能取到刚建的桌")
	}
	table.Close()

	code, _ := server.do(t, http.MethodPost, "/api/ddz/tables/"+strconv.FormatUint(uint64(created.TableID), 10)+"/leave", "1", "")
	if code != http.StatusConflict {
		t.Fatalf("关掉的桌子退出应当 409，实际 %d", code)
	}
}

// TestRestCreateTableMovesSeat 一个人只能坐一桌：开第二桌时旧桌的座位要腾出来。
//
// 不腾的话旧桌会一直挂着一个再也不会动的人：大厅的「正在打的桌」里看着有人在等，
// 别人点进去还得陪他干等（只有真开打了才会转成机器人）。
func TestRestCreateTableMovesSeat(t *testing.T) {
	server := newRestServer(t)

	_, first := server.do(t, http.MethodPost, "/api/ddz/tables", "7", `{"seats":3}`)
	old := dataOf[tableResp](t, first)

	_, second := server.do(t, http.MethodPost, "/api/ddz/tables", "7", `{"seats":3}`)
	now := dataOf[tableResp](t, second)
	if now.TableID == old.TableID {
		t.Fatal("第二次开桌应当是一张新桌")
	}

	oldTable, ok := server.manager.Get(old.TableID)
	if !ok {
		t.Fatal("旧桌不该被回收")
	}
	view := oldTable.Snapshot(Spectator)
	for _, p := range view.Players {
		if p.UserID == 7 {
			t.Fatalf("旧桌的座位应当腾空，实际还坐在 %d 号位", p.Seat)
		}
	}

	newTable, ok := server.manager.Get(now.TableID)
	if !ok {
		t.Fatal("新桌应当已经登记")
	}
	if got := newTable.Snapshot(Spectator).Players[0].UserID; got != 7 {
		t.Fatalf("新桌 0 号位应当是他，实际 %d", got)
	}
}

// TestRestMyTable 大厅靠这条接口找回自己那张桌。
//
// 没坐着的时候必须是 200 + null，不能是 404：大厅每次刷新都会问一遍，
// 错误码会被请求拦截器弹成红条，没开桌的人一进大厅就看到一条报错。
func TestRestMyTable(t *testing.T) {
	server := newRestServer(t)

	code, payload := server.do(t, http.MethodGet, "/api/ddz/my-table", "7", "")
	if code != http.StatusOK {
		t.Fatalf("没开桌时应当 200，实际 %d：%s", code, payload.Message)
	}
	if string(payload.Data) != "null" {
		t.Fatalf("没开桌时 data 应当是 null，实际 %s", payload.Data)
	}

	_, created := server.do(t, http.MethodPost, "/api/ddz/tables", "7", `{"seats":4}`)
	mine := dataOf[tableResp](t, created)

	code, payload = server.do(t, http.MethodGet, "/api/ddz/my-table", "7", "")
	if code != http.StatusOK {
		t.Fatalf("查自己的桌应当 200，实际 %d", code)
	}
	got := dataOf[tableInfo](t, payload)
	if got.TableID != mine.TableID {
		t.Fatalf("应当返回 %d 号桌，实际 %d", mine.TableID, got.TableID)
	}
	if got.Code != mine.Code {
		t.Fatalf("房号应当与开桌时一致：%q / %q", got.Code, mine.Code)
	}
	if got.Capacity != 4 {
		t.Fatalf("容量应当跟着开桌时的 4 人，实际 %d", got.Capacity)
	}
	// 座位号要跟着人走：大厅靠它在座位图上标「你」，光比对 user_id 的话
	// 资料还没拉回来时（userId=0）会一个都标不出来。
	if got.You != 0 {
		t.Fatalf("开桌的人应当在 0 号位，实际 %d", got.You)
	}
	if len(got.Players) != 4 {
		t.Fatalf("四人桌应当返回 4 个座位，实际 %d", len(got.Players))
	}

	// 别人查到的必须不是这张桌：这条接口按人查，不按房号查。
	_, payload = server.do(t, http.MethodGet, "/api/ddz/my-table", "8", "")
	if string(payload.Data) != "null" {
		t.Fatalf("没坐下的人不该看到别人的桌，实际 %s", payload.Data)
	}

	// 退出之后立刻回到 null：大厅要能马上画回「开一桌」。
	server.do(t, http.MethodPost, "/api/ddz/tables/"+strconv.FormatUint(uint64(mine.TableID), 10)+"/leave", "7", "")
	_, payload = server.do(t, http.MethodGet, "/api/ddz/my-table", "7", "")
	if string(payload.Data) != "null" {
		t.Fatalf("退桌之后应当是 null，实际 %s", payload.Data)
	}
}
