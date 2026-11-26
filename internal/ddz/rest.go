package ddz

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"forum-backend/internal/httputil"
	"forum-backend/pkg/response"
)

// Handler 是斗地主的 HTTP 入口：建桌、按房号进桌、看桌面概况、邀请与在线名单。
//
// 开局之后的一切（准备、取消准备、叫分、出牌、聊天）都在 /api/ws/ddz 上，
// 这里只管「把人送到桌边」这一件事。
type Handler struct {
	manager *Manager
	users   UserBriefs
	// invites 是进程内唯一的邀请登记表，与台球共用 gamekit 的实现。
	invites *Invites
	// hub 负责「谁现在在线」与邀请的实时推送，可以为 nil（测试里不关心推送）。
	hub Realtime
}

// NewHandler 由装配层调用。
func NewHandler(manager *Manager, users UserBriefs, invites *Invites, hub Realtime) *Handler {
	return &Handler{manager: manager, users: users, invites: invites, hub: hub}
}

// tableResp 是建桌与进桌的返回。前端拿 table_id 去连 WS，房号只是给人看的。
type tableResp struct {
	TableID  uint   `json:"table_id"`
	Code     string `json:"code"`
	Capacity int    `json:"capacity"`
	// You 是调用者坐在几号位，观战为 -1。大厅拿它判断「这张卡是不是我坐的」。
	You Seat `json:"you"`
	// Host 表示调用者是不是房主，决定人数标签能不能点。
	Host bool `json:"host"`
}

// CreateTable 建一张新牌桌。
//
// 请求体是 {"seats": 2|3|4}，缺省按 3 人。2 人房开局会自动补一个机器人，
// 所以这里不需要区分「要不要 AI」——座位不满就补，是所有人数下的统一规则。
func (h *Handler) CreateTable(c *gin.Context) {
	userID, ok := httputil.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}

	var payload struct {
		Seats int `json:"seats"`
	}
	// 空请求体按零值处理：玩家只点「开一桌」时前端不必凑一个 JSON。
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&payload); err != nil {
			response.Error(c, http.StatusBadRequest, "参数格式不对")
			return
		}
	}
	if payload.Seats == 0 {
		payload.Seats = MinTableSeats
	}
	if payload.Seats < 2 || payload.Seats > MaxSeats {
		response.Error(c, http.StatusBadRequest, "一桌只能坐 2 到 4 个人")
		return
	}

	table, code, err := h.manager.Create(payload.Seats, Options{})
	if err != nil {
		response.Error(c, http.StatusBadRequest, "开桌失败，稍后再试")
		return
	}
	// 建桌的人先占个座位：不占的话，他把链接发出去之后自己反而要再挤一次，
	// 而分享链接是「先到先得」——别人先点进来就把位子拿走了。
	// 此刻还没有 WS 连接，座位先记下人，等连接上来按 userId 认回同一位。
	//
	// 占座之前先把他从别的牌桌上摘掉：一个人只能坐一桌，否则旧桌会一直挂着
	// 一个再也不会动的人——大厅里看着「有人在等」，别人进去还得陪他干等。
	h.detachOtherTables(c, userID, table.ID())
	seat, err := table.Join(userID, h.nickname(c.Request.Context(), userID), nil)
	if err != nil {
		h.manager.Remove(table.ID())
		response.Error(c, http.StatusBadRequest, "开桌失败，稍后再试")
		return
	}
	// 开桌的人就是房主：改人数只有他能做，见 Table.SetCapacity。
	table.SetHost(userID)

	response.OK(c, tableResp{TableID: table.ID(), Code: code, Capacity: table.Capacity(), You: seat, Host: true})
}

// SetCapacity 改房间能坐几个人。大厅里点那几个人数标签走这条路。
//
// 规则与牌桌里的那条命令完全一致（都在 Table.SetCapacity 里）：只有房主、
// 只有准备阶段、目标人数不能比在座的人还少。大厅没有 WS，所以必须有一条 REST。
func (h *Handler) SetCapacity(c *gin.Context) {
	userID, ok := httputil.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}

	table, ok := h.tableByParam(c)
	if !ok {
		return
	}

	var payload struct {
		Capacity int `json:"capacity"`
	}
	if err := c.ShouldBindJSON(&payload); err != nil {
		response.Error(c, http.StatusBadRequest, "参数格式不对")
		return
	}

	seat := seatOf(table, userID)
	if seat == Spectator {
		response.Error(c, http.StatusForbidden, "你不在这一桌")
		return
	}
	if err := table.SetCapacity(seat, payload.Capacity); err != nil {
		// 409 是「现在不能改」：人数不够、不是房主、不在准备阶段都属于这一类，
		// 客户端拿到 message 直接显示，不需要再分支。
		status := http.StatusConflict
		if errors.Is(err, ErrBadCapacity) {
			status = http.StatusBadRequest
		}
		response.Error(c, status, messageOf(err))
		return
	}

	response.OK(c, tableResp{TableID: table.ID(), Code: table.Code(), Capacity: table.Capacity(), You: seat, Host: true})
}

// JoinTable 按房号找到牌桌。前端拿到 table_id 后再连 WS，坐下还是观战由 WS 决定。
func (h *Handler) JoinTable(c *gin.Context) {
	userID, ok := httputil.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}

	var payload struct {
		Code string `json:"code"`
	}
	if err := c.ShouldBindJSON(&payload); err != nil || payload.Code == "" {
		response.Error(c, http.StatusBadRequest, "请输入房号")
		return
	}

	table, ok := h.manager.ByCode(payload.Code)
	if !ok {
		// 房号不对与桌子已回收给同一句话：对玩家来说都是「这个房号现在没用」。
		response.Error(c, http.StatusNotFound, "房号不存在，或者这桌已经散了")
		return
	}

	// 这一步还没坐下（坐下在连上 WS 之后），所以 You 只按「本来坐没坐」填，
	// 房主判断则直接比账号。
	response.OK(c, tableResp{
		TableID:  table.ID(),
		Code:     payload.Code,
		Capacity: table.Capacity(),
		You:      seatOf(table, userID),
		Host:     table.HostID() == userID,
	})
}

// MyTable 返回「我此刻坐着的那张牌桌」，没坐就返回 null。
//
// 大厅要靠它画自己那张桌：开完桌跳进牌桌页、再退回大厅时，前端手里没有
// 任何牌桌编号（开桌的返回值只活在牌桌页的内存里），不给这条接口，
// 大厅就只能再开一张——而开新桌会把他从旧桌上摘下来，等于把一桌人晾在那儿。
func (h *Handler) MyTable(c *gin.Context) {
	userID, ok := httputil.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}

	for _, table := range h.manager.List() {
		seat := seatOf(table, userID)
		if seat == Spectator {
			continue
		}
		response.OK(c, tableInfoOf(table, seat))
		return
	}
	// 没坐着任何一桌是常态，不该给错误码：大厅拿到 null 就去画「开一桌」。
	response.OK(c, nil)
}

// Table 返回一张桌子的概况：现在几个人、在什么阶段。
//
// 给「点进链接先看一眼」用，所以只有公开信息，不带任何手牌。
func (h *Handler) Table(c *gin.Context) {
	userID, ok := httputil.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}

	table, ok := h.tableByParam(c)
	if !ok {
		return
	}
	response.OK(c, tableInfoOf(table, seatOf(table, userID)))
}

// LeaveTable 主动离开牌桌。
//
// 关掉页面也会走断线处理，但「点退出」要立刻生效：等待阶段腾座位，
// 开局之后转机器人，与断线是同一套规则。
func (h *Handler) LeaveTable(c *gin.Context) {
	userID, ok := httputil.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}

	table, ok := h.tableByParam(c)
	if !ok {
		return
	}

	seat := seatOf(table, userID)
	if seat == Spectator {
		// 本来就不在座位上（观战、或者被回收后重进），退出算成功。
		response.OK(c, nil)
		return
	}
	if err := table.Leave(seat); err != nil {
		response.Error(c, http.StatusConflict, messageOf(err))
		return
	}
	response.OK(c, nil)
}

// tableByParam 解 :id 并取牌桌。失败时已经把响应写回去，调用方直接返回。
func (h *Handler) tableByParam(c *gin.Context) (*Table, bool) {
	tableID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || tableID == 0 {
		response.Error(c, http.StatusBadRequest, "牌桌编号不对")
		return nil, false
	}
	table, ok := h.manager.Get(uint(tableID))
	if !ok {
		response.Error(c, http.StatusNotFound, "这桌已经散了")
		return nil, false
	}
	return table, true
}

// tableInfo 是一张桌子的公开概况。
type tableInfo struct {
	TableID uint   `json:"table_id"`
	Code    string `json:"code"`
	// You 是取这份概况的人坐在几号位，没坐是 -1（观战）。
	You      Seat  `json:"you"`
	Phase    Phase `json:"phase"`
	Capacity int   `json:"capacity"`
	Seats    int   `json:"seats"`
	Round    int   `json:"round"`
	// Host 表示取这份概况的人是不是房主。
	Host    bool         `json:"host"`
	Players []PlayerView `json:"players"`
}

// tableInfoOf 用观战视角取一份概况，再把手牌之外的一切原样给出去。
// 观战视角里没有手牌，正好是这两个接口要的；you 由调用方按自己的座位填。
func tableInfoOf(table *Table, you Seat) tableInfo {
	view := table.Snapshot(Spectator)
	return tableInfo{
		TableID:  view.TableID,
		Code:     table.Code(),
		You:      you,
		Phase:    view.Phase,
		Capacity: view.Capacity,
		Seats:    view.Seats,
		Round:    view.Round,
		Host:     table.IsHost(you),
		Players:  view.Players,
	}
}

// seatOf 找这个人坐在这张桌的哪个位子上。没坐就返回 Spectator。
//
// 牌桌没有暴露「按 userId 查座位」的公开方法，这里读观战视角里的座位表：
// 一桌最多四个位置，一次快照足够，也不必为一次查询往 Table 上加接口。
func seatOf(table *Table, userID uint) Seat {
	view := table.Snapshot(Spectator)
	for _, p := range view.Players {
		if p.UserID == userID && !p.Bot {
			return p.Seat
		}
	}
	return Spectator
}

// detachOtherTables 把这个人从除 keep 之外的牌桌上摘掉。
//
// 只在「明确要换桌」的两个入口调用：开新桌、接受邀请。WS 重连也会走到 Join，
// 但那条路不能摘——两个标签页各坐一桌来回重连会互相踢，掉线重连本来就是常态。
func (h *Handler) detachOtherTables(c *gin.Context, userID uint, keep uint) {
	for _, table := range h.manager.List() {
		if table.ID() == keep {
			continue
		}
		seat := seatOf(table, userID)
		if seat == Spectator {
			continue
		}
		// 失败只可能是「座位刚被断线处理腾掉」或「这张桌刚好关了」，
		// 两种情形下想要的结果都已经成立，记一行日志就够。
		if err := table.Leave(seat); err != nil {
			httputil.LogRequestError(c, "detach ddz table on switch", err)
		}
	}
}

// nickname 查一次昵称，查不到用「玩家+编号」兜住。与 WS 侧同一套规则。
func (h *Handler) nickname(ctx context.Context, userID uint) string {
	if h.users == nil {
		return fallbackName(userID)
	}
	briefs, err := h.users.Briefs(ctx, []uint{userID})
	if err != nil {
		return fallbackName(userID)
	}
	brief, ok := briefs[userID]
	if !ok {
		return fallbackName(userID)
	}
	// 没设昵称的人用用户名顶上：注册时只填了用户名，直接显示「玩家 47」
	// 等于把账号 id 写在牌桌上。
	if name := brief.DisplayName(); name != "" {
		return name
	}
	return fallbackName(userID)
}
