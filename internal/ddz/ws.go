package ddz

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"forum-backend/internal/ddz/engine"
	"forum-backend/internal/gamekit"
	"forum-backend/internal/user"
	"forum-backend/internal/ws"
	"forum-backend/pkg/jwt"
	"forum-backend/pkg/response"
)

// 斗地主对局连接的上行命令。全部走同一条 WS：坐下之后的操作没有一个是
// 「刷新页面还要保留」的，走 HTTP 只会多一轮握手，回合提示也会晚到。
const (
	// CmdReady 准备。所有在座真人都准备好就自动开局。
	CmdReady = "ready"
	// CmdUnready 取消准备。点错了、或者想等人齐，都要能退回来。
	CmdUnready = "unready"
	// CmdBid 叫分，data 是 {"score": 0~3}。
	CmdBid = "bid"
	// CmdPlay 出牌，data 是 {"cards": [{"rank": 1~15, "suit": 0~3}]}。
	CmdPlay = "play"
	// CmdPass 过牌。
	CmdPass = "pass"
	// CmdChat 发言，data 是 {"text": "..."}。
	CmdChat = "chat"
	// CmdRestart 打完一局后再来一局。
	CmdRestart = "restart"
	// CmdHint 要提示，服务端回一条 TypeHint。
	CmdHint = "hint"
	// CmdCapacity 改房间人数，data 是 {"capacity": 2~4}。只有房主能发。
	CmdCapacity = "capacity"
)

// TypeHint 是「提示」的下行：data 是 {"cards": [...]}，空数组表示要不起。
const TypeHint = "hint"

// 业务错误码。前端按这几个分支决定提示语气，不要让它去匹配中文。
const (
	CodeBadParams     = "bad_params"
	CodeWrongPhase    = "wrong_phase"
	CodeNotSeated     = "not_seated"
	CodeChatFast      = "chat_too_fast"
	CodeTableGone     = "table_gone"
	CodeNotYourTurn   = "not_your_turn"
	CodeBadCards      = "bad_cards"
	CodeTooSmall      = "too_small"
	CodeCannotPass    = "cannot_pass"
	CodeBadBid        = "bad_bid"
	CodeSpectatorFull = "spectator_full"
	// CodeNotHost 是「只有房主能改人数」。
	CodeNotHost = "not_host"
)

// WebSocket 关闭码。握手前的 4xx 浏览器读不到，业务性拒绝一律放到升级之后。
const (
	// CloseTableGone 表示这张桌子不在内存里（已回收或编号不对）。
	CloseTableGone = 4010
	// CloseSpectatorFull 表示既坐不下、观战名额也满了。
	CloseSpectatorFull = 4011
)

// UserBriefs 是「按 id 取昵称」的读接口，和 pool 用的是同一份实现。
//
// 牌桌上要显示「谁在这桌」，昵称不能由客户端自己报：报了别人就顶着
// 任意名字坐进来。所以连接建立时由服务端查一次。
type UserBriefs interface {
	Briefs(ctx context.Context, ids []uint) (map[uint]user.Brief, error)
}

// WSHandler 是 /api/ws/ddz 的入口：认人、认桌、坐下或观战，然后把上行命令
// 转给牌桌。
//
// 它不持有牌桌状态，也不做规则判断：那些都在 Table 的锁里。
type WSHandler struct {
	manager  *Manager
	jwt      *jwt.Manager
	users    UserBriefs
	upgrader websocket.Upgrader
}

// NewWSHandler 由装配层调用。origins 为空表示浏览器连接一律被拒。
func NewWSHandler(manager *Manager, jwtManager *jwt.Manager, users UserBriefs, origins []string) *WSHandler {
	return &WSHandler{
		manager: manager,
		jwt:     jwtManager,
		users:   users,
		upgrader: websocket.Upgrader{
			// 斗地主的上行只有几张牌的编号，2 KiB 都嫌多；
			// 但下行也没有大包，两边都给 4 KiB 就够。
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			CheckOrigin:     ws.OriginChecker(origins),
		},
	}
}

// connOptions 是斗地主这条连接自己的参数：上行消息小，上限从 1 MiB 收到 64 KiB。
//
// 收到 64 KiB 仍然比「一手上限 4 张牌×4 人」宽出好几个数量级，
// 但比默认的 1 MiB 少了一层「有人拿大包打我们」的面。
func connOptions() gamekit.ConnOptions {
	opts := gamekit.DefaultConnOptions()
	opts.MaxMessage = 64 << 10
	// 心跳与台球用同一个帧，前端两侧共用一套看门狗。
	opts.Heartbeat = []byte(`{"type":"ping","data":{}}`)
	return opts
}

// Serve 处理一次牌桌连接。
//
// 鉴权与参数校验必须在 Upgrade 之前：升级之后响应头已经发出去，
// 再想返回 401 来不及。反过来，业务性拒绝（桌没了、观战也满了）
// 一律放到升级之后用关闭码告诉浏览器。
func (h *WSHandler) Serve(c *gin.Context) {
	token := c.Query("token")
	if token == "" {
		response.Error(c, http.StatusUnauthorized, "未登录")
		return
	}
	userID, err := h.jwt.ParseAccess(token)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "登录已过期，请重新登录")
		return
	}

	tableID, err := strconv.ParseUint(c.Query("table_id"), 10, 64)
	if err != nil || tableID == 0 {
		response.Error(c, http.StatusBadRequest, "缺少牌桌编号")
		return
	}

	raw, err := h.upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		// Upgrade 失败时它自己已经写过响应，这里只能记日志。
		slog.ErrorContext(c.Request.Context(), "upgrade ddz websocket", "error", err)
		return
	}

	conn := gamekit.NewConn(raw, connOptions())
	go conn.WriteLoop()
	// ReadLoop 返回之后必须把连接关掉：hijack 之后的连接不会被 net/http 回收。
	defer conn.Close()

	table, ok := h.manager.Get(uint(tableID))
	if !ok {
		conn.CloseWith(CloseTableGone, "牌桌已关闭")
		return
	}

	seat, err := table.Join(userID, h.nickname(c.Request.Context(), userID), conn)
	if err != nil {
		switch {
		case errors.Is(err, ErrTableFull), errors.Is(err, ErrAlreadyStarted):
			// 坐不上就观战：分享链接发出去之后，来晚的人看一局比被弹回去有用。
			if _, werr := table.Watch(conn); werr != nil {
				if errors.Is(werr, ErrSpectatorFull) {
					conn.CloseWith(CloseSpectatorFull, "这桌已经坐满，观战名额也满了")
				} else {
					conn.CloseWith(CloseTableGone, "牌桌已关闭")
				}
				return
			}
			seat = Spectator
		default:
			conn.CloseWith(CloseTableGone, "牌桌已关闭")
			return
		}
	}

	conn.ReadLoop(func(msg gamekit.ClientMessage) { h.dispatch(table, seat, conn, msg) })

	// 走到这里说明连接断了。断线不等于离桌，处理方式见 Table.Disconnect。
	if seat == Spectator {
		table.Unwatch(conn)
	} else {
		table.Disconnect(seat, conn)
	}
}

// dispatch 把一条上行消息翻译成牌桌动作。
//
// 所有校验都在牌桌里做（轮次、牌在不在手上、压不压得住），这里只解包，
// 否则规则一改就要改两处。
func (h *WSHandler) dispatch(table *Table, seat Seat, conn *gamekit.Conn, msg gamekit.ClientMessage) {
	if seat == Spectator {
		conn.Send(gamekit.ErrorEnvelope(msg.Seq, CodeNotSeated, "观战中不能操作"))
		return
	}

	var err error
	switch msg.Type {
	case CmdReady:
		err = table.Ready(seat)
	case CmdUnready:
		err = table.Unready(seat)
	case CmdBid:
		var payload struct {
			Score int `json:"score"`
		}
		if !decodeData(msg, &payload) {
			conn.Send(gamekit.ErrorEnvelope(msg.Seq, CodeBadParams, "叫分参数不对"))
			return
		}
		err = table.Bid(seat, payload.Score)
	case CmdPlay:
		var payload struct {
			Cards []engine.Card `json:"cards"`
		}
		if !decodeData(msg, &payload) {
			conn.Send(gamekit.ErrorEnvelope(msg.Seq, CodeBadParams, "出牌参数不对"))
			return
		}
		err = table.Play(seat, payload.Cards)
	case CmdPass:
		err = table.Pass(seat)
	case CmdChat:
		var payload struct {
			Text string `json:"text"`
		}
		if !decodeData(msg, &payload) {
			conn.Send(gamekit.ErrorEnvelope(msg.Seq, CodeBadParams, "聊天内容不对"))
			return
		}
		err = table.Chat(seat, payload.Text)
	case CmdRestart:
		err = table.Restart()
	case CmdCapacity:
		var payload struct {
			Capacity int `json:"capacity"`
		}
		if !decodeData(msg, &payload) {
			conn.Send(gamekit.ErrorEnvelope(msg.Seq, CodeBadParams, "人数参数不对"))
			return
		}
		err = table.SetCapacity(seat, payload.Capacity)
	case CmdHint:
		h.sendHint(table, seat, conn, msg.Seq)
		return
	default:
		conn.Send(gamekit.ErrorEnvelope(msg.Seq, CodeBadParams, "不认识的指令"))
		return
	}

	if err != nil {
		conn.Send(gamekit.ErrorEnvelope(msg.Seq, codeOf(err), messageOf(err)))
	}
}

// sendHint 回一条提示。压不住时给空数组而不是报错：
// 「要不起」是正常结果，报错会让前端弹出没必要的红条。
func (h *WSHandler) sendHint(table *Table, seat Seat, conn *gamekit.Conn, seq int) {
	cards, err := table.Hint(seat)
	if err != nil {
		conn.Send(gamekit.ErrorEnvelope(seq, codeOf(err), messageOf(err)))
		return
	}
	if cards == nil {
		cards = []engine.Card{}
	}
	conn.Send(gamekit.Envelope{
		Type: TypeHint,
		Seq:  seq,
		TS:   time.Now().UnixMilli(),
		Data: struct {
			Cards []engine.Card `json:"cards"`
		}{Cards: cards},
	})
}

// decodeData 解一条命令的包体。data 允许缺省，缺省时按零值处理。
func decodeData(msg gamekit.ClientMessage, out any) bool {
	if len(msg.Data) == 0 {
		return true
	}
	return json.Unmarshal(msg.Data, out) == nil
}

// nickname 查一次昵称。查不到就用「玩家+编号」兜住：
// 昵称只是显示用的，不该因为它查不出来就让人坐不进去。
func (h *WSHandler) nickname(ctx context.Context, userID uint) string {
	if h.users == nil {
		return fallbackName(userID)
	}
	briefs, err := h.users.Briefs(ctx, []uint{userID})
	if err != nil {
		slog.WarnContext(ctx, "ddz: 取昵称失败", "user_id", userID, "error", err)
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

// fallbackName 在查不到昵称时顶一个能区分人的名字。
func fallbackName(userID uint) string {
	return "玩家" + strconv.FormatUint(uint64(userID), 10)
}

// codeOf 把牌桌与规则层的错误映射成给前端的错误码。
func codeOf(err error) string {
	switch {
	case errors.Is(err, ErrNotSeated):
		return CodeNotSeated
	case errors.Is(err, ErrChatTooFast):
		return CodeChatFast
	case errors.Is(err, ErrTableClosed):
		return CodeTableGone
	case errors.Is(err, ErrSpectatorFull):
		return CodeSpectatorFull
	case errors.Is(err, engine.ErrNotYourTurn):
		return CodeNotYourTurn
	case errors.Is(err, engine.ErrBadPattern),
		errors.Is(err, engine.ErrNotInHand),
		errors.Is(err, engine.ErrEmptyPlay):
		return CodeBadCards
	case errors.Is(err, engine.ErrTooSmall):
		return CodeTooSmall
	case errors.Is(err, engine.ErrCannotPass):
		return CodeCannotPass
	case errors.Is(err, engine.ErrBadBid), errors.Is(err, engine.ErrBidTooLow):
		return CodeBadBid
	case errors.Is(err, ErrNotHost):
		return CodeNotHost
	case errors.Is(err, ErrSeatBusy), errors.Is(err, ErrBadCapacity):
		return CodeBadParams
	case errors.Is(err, ErrNotWaiting),
		errors.Is(err, ErrNotBidding),
		errors.Is(err, ErrNotPlaying),
		errors.Is(err, ErrNotSettled),
		errors.Is(err, ErrAlreadyStarted),
		errors.Is(err, ErrTableFull),
		errors.Is(err, engine.ErrHandOver),
		errors.Is(err, engine.ErrBiddingOver):
		return CodeWrongPhase
	default:
		return gamekit.CodeInternal
	}
}

// messageOf 给出能直接显示给玩家的说明。
func messageOf(err error) string {
	switch {
	case errors.Is(err, ErrNotSeated):
		return "你不在这一桌"
	case errors.Is(err, ErrChatTooFast):
		return "说话太快了，歇一下"
	case errors.Is(err, ErrTableClosed):
		return "牌桌已关闭"
	case errors.Is(err, ErrNotWaiting):
		return "现在不是准备阶段"
	case errors.Is(err, ErrNotBidding):
		return "现在不是叫地主阶段"
	case errors.Is(err, ErrNotPlaying):
		return "现在不是出牌阶段"
	case errors.Is(err, ErrNotSettled):
		return "这一局还没打完"
	case errors.Is(err, ErrAlreadyStarted):
		return "这局已经开始了"
	case errors.Is(err, ErrTableFull):
		return "这桌人满了"
	case errors.Is(err, ErrSpectatorFull):
		return "观战的人也满了"
	case errors.Is(err, ErrNotHost):
		return "只有房主能改人数"
	case errors.Is(err, ErrSeatBusy):
		return "在座的人数已经超过这个数了"
	case errors.Is(err, ErrBadCapacity):
		return "一桌只能坐 2 到 4 个人"
	case errors.Is(err, engine.ErrNotYourTurn):
		return "还没轮到你"
	case errors.Is(err, engine.ErrBadPattern):
		return "这几张牌不成牌型"
	case errors.Is(err, engine.ErrNotInHand):
		return "这些牌不在你手里"
	case errors.Is(err, engine.ErrEmptyPlay):
		return "先选几张牌"
	case errors.Is(err, engine.ErrTooSmall):
		return "压不过场上的牌"
	case errors.Is(err, engine.ErrCannotPass):
		return "该你领出，不能过牌"
	case errors.Is(err, engine.ErrBadBid):
		return "只能叫 0 到 3 分"
	case errors.Is(err, engine.ErrBidTooLow):
		return "叫分要比现在的最高分大"
	default:
		return "操作没成功，再试一次"
	}
}
