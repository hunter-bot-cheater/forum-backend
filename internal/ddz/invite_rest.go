package ddz

import (
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/gin-gonic/gin"

	"forum-backend/internal/httputil"
	"forum-backend/internal/realtime"
	"forum-backend/internal/user"
	"forum-backend/pkg/response"
)

// Realtime 是斗地主要用到的那部分实时能力：推一条消息，以及查谁现在在线。
//
// 和 pool.Realtime 是同一份能力，各自声明一遍是因为两个包里都不该 import
// 对方；抽成接口的另一个好处是测试可以塞一个假的，不用真起 Hub。
type Realtime interface {
	Push(userID uint, msg realtime.PushMessage)
	IsOnline(userID uint) bool
	OnlineUserIDs() []uint
}

// playerBrief 是邀请卡片上要显示的「谁邀请了我」。
type playerBrief struct {
	UserID   uint   `json:"user_id"`
	Nickname string `json:"nickname"`
	Avatar   string `json:"avatar"`
}

// onlineResp 是「现在在线的人」列表里的一条。
type onlineResp struct {
	UserID   uint   `json:"user_id"`
	Nickname string `json:"nickname"`
	Avatar   string `json:"avatar"`
}

// inviteResp 是发出邀请后的返回。房号一并给，邀请人可以直接把它念给对方。
type inviteResp struct {
	InviteID  string `json:"invite_id"`
	TableID   uint   `json:"table_id"`
	Code      string `json:"code"`
	ExpiresIn int    `json:"expires_in"`
}

// pendingInviteResp 是「我收到的邀请」列表里的一条。
type pendingInviteResp struct {
	InviteID  string      `json:"invite_id"`
	TableID   uint        `json:"table_id"`
	Code      string      `json:"code"`
	From      playerBrief `json:"from"`
	ExpiresIn int         `json:"expires_in"`
}

// acceptInviteResp 是接受邀请后的返回，前端拿它直接跳牌桌页。
type acceptInviteResp struct {
	TableID uint   `json:"table_id"`
	Code    string `json:"code"`
}

// liveTableResp 是大厅「正在打」列表里的一条。观战入口就是它。
type liveTableResp struct {
	TableID  uint         `json:"table_id"`
	Code     string       `json:"code"`
	Phase    Phase        `json:"phase"`
	Capacity int          `json:"capacity"`
	Occupied int          `json:"occupied"`
	Round    int          `json:"round"`
	Watchers int          `json:"watchers"`
	Players  []PlayerView `json:"players"`
}

// Online 处理 GET /api/ddz/online：现在能邀请的人。
//
// 三类人不出现在名单里：
//   - 自己；
//   - 已经和我坐在同一桌的人——再邀请一次，服务端只会回「这桌人满了」；
//   - 正在叫分或出牌的人——被邀请过来也只能干等一局。
//
// 结算阶段不算忙：这一局已经结束，人要么在等下一局、要么早就走了，
// 而走了的人座位会一直挂到空桌回收（10 分钟）——按「占着桌」排除的话，
// 这个人会从在线名单里消失很久，明明他就在别的页面上。
func (h *Handler) Online(c *gin.Context) {
	ctx := c.Request.Context()
	userID, ok := httputil.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}

	busy := make(map[uint]struct{})
	mates := make(map[uint]struct{})
	for _, table := range h.manager.List() {
		view := table.Snapshot(Spectator)
		// 先确认我坐在这桌上：同桌的人要单独记一份，和「忙不忙」不是一回事
		// （等人阶段的人既不忙、也不能再被邀请一次）。
		seated := false
		for _, p := range view.Players {
			if p.UserID == userID && !p.Bot {
				seated = true
				break
			}
		}
		playing := view.Phase == PhaseBidding || view.Phase == PhasePlaying
		for _, p := range view.Players {
			if p.UserID == 0 || p.Bot {
				continue
			}
			if seated {
				mates[p.UserID] = struct{}{}
			}
			if playing {
				busy[p.UserID] = struct{}{}
			}
		}
	}

	candidates := make([]uint, 0, 32)
	if h.hub != nil {
		for _, id := range h.hub.OnlineUserIDs() {
			if id == userID {
				continue
			}
			if _, playing := busy[id]; playing {
				continue
			}
			if _, mate := mates[id]; mate {
				continue
			}
			candidates = append(candidates, id)
		}
	}
	// 上限按一屏能看的人数给：再多也只是让人划半天。
	const maxCandidates = 60
	if len(candidates) > maxCandidates {
		candidates = candidates[:maxCandidates]
	}

	briefs, err := h.users.Briefs(ctx, candidates)
	if err != nil {
		httputil.LogRequestError(c, "load ddz online briefs", err)
		response.Error(c, http.StatusInternalServerError, "服务暂时不可用")
		return
	}

	items := make([]onlineResp, 0, len(candidates))
	for _, id := range candidates {
		brief := briefOf(briefs, id)
		items = append(items, onlineResp{UserID: brief.UserID, Nickname: brief.Nickname, Avatar: brief.Avatar})
	}
	response.OK(c, items)
}

// Live 处理 GET /api/ddz/live：内存里还有人坐着的牌桌，供大厅挑一桌观战。
//
// 只有机器人的桌不列：那种桌子是别人开了又走了、还没到回收时间的残骸，
// 点进去只有三个机器人在互相出牌。
func (h *Handler) Live(c *gin.Context) {
	if _, ok := httputil.CurrentUserID(c); !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}

	items := make([]liveTableResp, 0, 8)
	for _, table := range h.manager.List() {
		view := table.Snapshot(Spectator)
		occupied, humans := 0, 0
		for _, p := range view.Players {
			if p.UserID != 0 || p.Bot {
				occupied++
			}
			if p.UserID != 0 && !p.Bot {
				humans++
			}
		}
		if humans == 0 {
			continue
		}
		items = append(items, liveTableResp{
			TableID:  view.TableID,
			Code:     table.Code(),
			Phase:    view.Phase,
			Capacity: view.Capacity,
			Occupied: occupied,
			Round:    view.Round,
			Watchers: table.Watchers(),
			Players:  view.Players,
		})
	}

	// 打着的排最前，其次是等人与结算：大厅里最想看的显然是正在进行的局。
	// 同一档里按编号倒序，新开的桌在上面。
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := phaseRank(items[i].Phase), phaseRank(items[j].Phase)
		if ri != rj {
			return ri < rj
		}
		return items[i].TableID > items[j].TableID
	})
	const maxTables = 12
	if len(items) > maxTables {
		items = items[:maxTables]
	}
	response.OK(c, items)
}

// phaseRank 给阶段排序用：越小越靠前。
func phaseRank(phase Phase) int {
	switch phase {
	case PhasePlaying:
		return 0
	case PhaseBidding:
		return 1
	case PhaseSettled:
		return 2
	default:
		return 3
	}
}

// CreateInvite 处理 POST /api/ddz/invites：把某一桌推给一个在线的人。
func (h *Handler) CreateInvite(c *gin.Context) {
	ctx := c.Request.Context()
	fromID, ok := httputil.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}

	var payload struct {
		ToUserID uint `json:"to_user_id"`
		TableID  uint `json:"table_id"`
	}
	if err := c.ShouldBindJSON(&payload); err != nil || payload.ToUserID == 0 || payload.TableID == 0 {
		response.Error(c, http.StatusBadRequest, "请选择要邀请的人")
		return
	}
	if payload.ToUserID == fromID {
		response.Error(c, http.StatusBadRequest, "不能邀请自己")
		return
	}
	// 离线的邀请只能干等一分钟，对方根本不会知道。
	if h.hub == nil || !h.hub.IsOnline(payload.ToUserID) {
		response.Error(c, http.StatusBadRequest, "对方不在线，把房号发给他更快")
		return
	}

	table, ok := h.manager.Get(payload.TableID)
	if !ok {
		response.Error(c, http.StatusNotFound, "这桌已经散了")
		return
	}
	// 只能邀请到自己坐着的、还能再坐人的桌：打完的局再拉人进来没有意义。
	seat := seatOf(table, fromID)
	if seat == Spectator {
		response.Error(c, http.StatusConflict, "你先坐下再邀请")
		return
	}
	view := table.Snapshot(Spectator)
	if view.Phase != PhaseWaiting {
		response.Error(c, http.StatusConflict, "这局已经开始了，等下一局")
		return
	}
	if countOccupied(view) >= view.Capacity {
		response.Error(c, http.StatusConflict, "这桌人满了")
		return
	}

	invite, err := h.invites.Create(fromID, payload.ToUserID, table.ID(), table.Code())
	if err != nil {
		if errors.Is(err, ErrInviteBusy) {
			response.Error(c, http.StatusConflict, "你已有一条待接受的邀请")
			return
		}
		if errors.Is(err, ErrInviteMutual) {
			response.Error(c, http.StatusConflict, "对方已经邀请你了，接受他那条邀请即可")
			return
		}
		httputil.LogRequestError(c, "create ddz invite", err)
		response.Error(c, http.StatusInternalServerError, "邀请发送失败")
		return
	}

	briefs, err := h.users.Briefs(ctx, []uint{fromID})
	if err != nil {
		httputil.LogRequestError(c, "load ddz inviter brief", err)
		response.Error(c, http.StatusInternalServerError, "服务暂时不可用")
		return
	}

	// 邀请到达时推一条实时消息，对方任何页面都会弹出邀请卡片。
	// 推送失败不影响邀请本身：刷新一下仍能从 pending 列表里看到。
	h.hub.Push(payload.ToUserID, realtime.PushMessage{
		Type: "ddz_invite",
		Data: pendingInviteResp{
			InviteID:  invite.ID,
			TableID:   table.ID(),
			Code:      table.Code(),
			From:      briefOf(briefs, fromID),
			ExpiresIn: int(InviteTTL / time.Second),
		},
	})

	response.OK(c, inviteResp{
		InviteID:  invite.ID,
		TableID:   table.ID(),
		Code:      table.Code(),
		ExpiresIn: int(InviteTTL / time.Second),
	})
}

// PendingInvites 处理 GET /api/ddz/invites/pending。
func (h *Handler) PendingInvites(c *gin.Context) {
	ctx := c.Request.Context()
	userID, ok := httputil.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}

	pending := h.invites.PendingFor(userID)
	items := make([]pendingInviteResp, 0, len(pending))
	if len(pending) == 0 {
		response.OK(c, items)
		return
	}

	fromIDs := make([]uint, 0, len(pending))
	for _, invite := range pending {
		fromIDs = append(fromIDs, invite.FromID)
	}
	briefs, err := h.users.Briefs(ctx, fromIDs)
	if err != nil {
		httputil.LogRequestError(c, "load ddz inviter briefs", err)
		response.Error(c, http.StatusInternalServerError, "服务暂时不可用")
		return
	}

	for _, invite := range pending {
		items = append(items, pendingInviteResp{
			InviteID:  invite.ID,
			TableID:   invite.MatchID,
			Code:      invite.RoomCode,
			From:      briefOf(briefs, invite.FromID),
			ExpiresIn: remainingSeconds(invite.CreatedAt),
		})
	}
	response.OK(c, items)
}

// AcceptInvite 处理 POST /api/ddz/invites/:id/accept。
//
// 进桌用 table.Join(userID, name, nil)：先把座位占下来，等他连上 WS 再认回
// 同一位（Join 对同一个账号是「换连接」而不是「再占一个座」）。
func (h *Handler) AcceptInvite(c *gin.Context) {
	ctx := c.Request.Context()
	userID, ok := httputil.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}

	invite, ok := h.usableInvite(c, userID)
	if !ok {
		return
	}

	table, ok := h.manager.Get(invite.MatchID)
	if !ok {
		h.invites.SetStatus(invite.ID, InviteExpired)
		response.Error(c, http.StatusNotFound, "这桌已经散了")
		return
	}

	if _, err := table.Join(userID, h.nickname(ctx, userID), nil); err != nil {
		// 座位被别人先占了、或者这局已经开了：这条邀请到此为止。
		h.invites.SetStatus(invite.ID, InviteExpired)
		if errors.Is(err, ErrTableFull) || errors.Is(err, ErrAlreadyStarted) {
			response.ErrorWithCode(c, http.StatusConflict, response.ErrCodeRoomFull, "这桌人满了")
			return
		}
		response.Error(c, http.StatusConflict, "进桌失败，请重试")
		return
	}

	h.invites.SetStatus(invite.ID, InviteAccepted)
	// 他在别处挂着的邀请一并作废：人已经坐到这一桌了，再来一条只会误导。
	h.invites.CancelOutgoing(userID)
	// 他原来坐的那张桌也要腾出来，否则那边会一直挂着一个不会动的人。
	h.detachOtherTables(c, userID, table.ID())

	// 通知邀请人：对方接受了，等待页会立刻把空位换成人。
	h.hub.Push(invite.FromID, realtime.PushMessage{
		Type: "ddz_invite_accepted",
		Data: acceptInviteResp{TableID: table.ID(), Code: table.Code()},
	})

	response.OK(c, acceptInviteResp{TableID: table.ID(), Code: table.Code()})
}

// DeclineInvite 处理 POST /api/ddz/invites/:id/decline。
func (h *Handler) DeclineInvite(c *gin.Context) {
	userID, ok := httputil.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}

	invite, ok := h.usableInvite(c, userID)
	if !ok {
		return
	}
	h.invites.SetStatus(invite.ID, InviteDeclined)
	// 邀请人那边的卡片不必等一分钟过期，立刻收起来。
	h.pushToInviter(invite, "ddz_invite_declined")
	response.OK(c, nil)
}

// CancelInvite 处理 POST /api/ddz/invites/:id/cancel：邀请人自己撤回。
func (h *Handler) CancelInvite(c *gin.Context) {
	userID, ok := httputil.CurrentUserID(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}

	invite, ok := h.invites.Get(c.Param("id"))
	if !ok || invite.FromID != userID || invite.Status != InvitePending {
		response.Error(c, http.StatusNotFound, "邀请不存在或已失效")
		return
	}
	h.invites.SetStatus(invite.ID, InviteExpired)
	h.hub.Push(invite.ToID, realtime.PushMessage{
		Type: "ddz_invite_cancelled",
		Data: struct {
			InviteID string `json:"invite_id"`
		}{InviteID: invite.ID},
	})
	response.OK(c, nil)
}

// usableInvite 取 :id，并确认它还在等我处理。失败时已经把响应写回去。
func (h *Handler) usableInvite(c *gin.Context, userID uint) (*Invite, bool) {
	invite, ok := h.invites.Get(c.Param("id"))
	if !ok || invite.ToID != userID {
		response.Error(c, http.StatusNotFound, "邀请不存在或已失效")
		return nil, false
	}
	if invite.Status != InvitePending {
		response.Error(c, http.StatusNotFound, "邀请已经处理过了")
		return nil, false
	}
	return invite, true
}

// pushToInviter 把「对方拒绝了」这类消息推给发起人。
func (h *Handler) pushToInviter(invite *Invite, kind string) {
	if h.hub == nil {
		return
	}
	h.hub.Push(invite.FromID, realtime.PushMessage{
		Type: kind,
		Data: struct {
			InviteID string `json:"invite_id"`
			TableID  uint   `json:"table_id"`
		}{InviteID: invite.ID, TableID: invite.MatchID},
	})
}

// briefOf 把用户资料转成邀请卡片上的结构。
func briefOf(briefs map[uint]user.Brief, userID uint) playerBrief {
	brief, ok := briefs[userID]
	if !ok {
		return playerBrief{UserID: userID}
	}
	return playerBrief{UserID: userID, Nickname: brief.DisplayName(), Avatar: brief.AvatarURL}
}

// countOccupied 数一份快照里坐了几个位置（含机器人）。
//
// 不能用 View.Seats：那个字段表示「本局实际人数」，准备阶段恒为 0，
// 而这里要的恰恰是准备阶段已经坐下几个人。
func countOccupied(view View) int {
	count := 0
	for _, p := range view.Players {
		if p.UserID != 0 || p.Bot {
			count++
		}
	}
	return count
}

// remainingSeconds 返回一条邀请还剩多少秒，最少给 1 秒：
// 前端拿 0 去渲染倒计时会显示成「已过期」，可它其实刚刚还能点。
func remainingSeconds(createdAt time.Time) int {
	remain := InviteTTL - time.Since(createdAt)
	if remain <= 0 {
		return 1
	}
	return int(remain / time.Second)
}
