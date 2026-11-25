package gamekit

import (
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// ConnOptions 是一条对局连接的参数。各游戏按自己的上行体量调。
type ConnOptions struct {
	// MaxMessage 是单条上行的字节上限。
	MaxMessage int64
	// SendBuffer 是发件箱容量：对手读得慢时先堆在这里，堆满就丢。
	SendBuffer int
	// WriteWait 是单次写的超时，防止网络阻塞挂住写协程。
	WriteWait time.Duration
	// PongWait 是多久收不到 pong 就判断掉线。
	PongWait time.Duration
	// PingPeriod 是发 ping 的周期，必须明显小于 PongWait。
	PingPeriod time.Duration
	// Heartbeat 是跟 ping 一起发下去的应用层心跳帧，nil 表示不发。
	Heartbeat []byte
}

// DefaultConnOptions 是两端共用的基准：10 秒写超时、40 秒判掉线、
// 25 秒一次 ping、1 MiB 上行上限、32 条发件箱。
//
// 40 秒判掉线、25 秒发 ping 比官方示例紧一档：对局中一次误判的代价是
// 「对手掉线了」弹到对面脸上，所以半开连接（手机切网、NAT 回收会话）
// 要尽快被发现，不能拖到一分钟。
//
// 1 MiB 是按台球留的：客户端会把整杆算好一起发上来，开球约 130 KiB，
// 撞库多、球一直滚的长杆会到四百多 KiB。消息小的游戏可以往下调。
func DefaultConnOptions() ConnOptions {
	return ConnOptions{
		MaxMessage: 1024 << 10,
		SendBuffer: 32,
		WriteWait:  10 * time.Second,
		PongWait:   40 * time.Second,
		PingPeriod: 25 * time.Second,
	}
}

// Conn 是一条对局用的 WebSocket 连接。
//
// 读写各占一个协程，send 是两者之间唯一的通道：
// gorilla/websocket 不允许并发写，所有出站数据都必须经过 WriteLoop。
type Conn struct {
	conn   *websocket.Conn
	send   chan []byte
	closed chan struct{}
	once   sync.Once
	opts   ConnOptions
}

// NewConn 在升级成功后调用。
func NewConn(raw *websocket.Conn, opts ConnOptions) *Conn {
	return &Conn{
		conn:   raw,
		send:   make(chan []byte, opts.SendBuffer),
		closed: make(chan struct{}),
		opts:   opts,
	}
}

// Send 把消息序列化后放进发件箱。返回 false 表示队列已满（对方读不动）。
func (c *Conn) Send(msg Envelope) bool {
	data, err := json.Marshal(msg)
	if err != nil {
		// 序列化失败是服务端的代码问题，不该因此断掉玩家连接。
		slog.Error("marshal game message", "type", msg.Type, "error", err)
		return true
	}

	select {
	case c.send <- data:
		return true
	default:
		return false
	}
}

// Close 幂等关闭。
func (c *Conn) Close() {
	c.once.Do(func() {
		close(c.closed)
		if c.conn != nil {
			_ = c.conn.Close()
		}
	})
}

// CloseWith 先发一条带业务关闭码的控制帧，再关连接。
//
// 用来区分「重试也没用」的失败：握手前的 HTTP 状态码在浏览器里读不到，
// 但关闭码读得到。不发这一帧的话，观战名额被抢这种事在客户端看来
// 就是一次普通断网，会白白退避重试四十七秒。
//
// gorilla 明确允许 WriteControl 与 WriteMessage 并发，不会和 WriteLoop 抢写。
func (c *Conn) CloseWith(code int, text string) {
	if c.conn != nil {
		_ = c.conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(code, text),
			time.Now().Add(time.Second),
		)
	}
	c.Close()
}

// WriteLoop 是唯一往这条连接写数据的协程。
func (c *Conn) WriteLoop() {
	ticker := time.NewTicker(c.opts.PingPeriod)
	defer func() {
		ticker.Stop()
		c.Close()
	}()

	for {
		select {
		case data := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(c.opts.WriteWait))
			if err := c.conn.WriteMessage(websocket.TextMessage, data); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(c.opts.WriteWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
			// 紧跟一条应用层心跳，前端的看门狗靠它判断连接是否还活着。
			if len(c.opts.Heartbeat) == 0 {
				continue
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, c.opts.Heartbeat); err != nil {
				return
			}
		case <-c.closed:
			return
		}
	}
}

// ReadLoop 读客户端上行消息并逐条交给 dispatch。
//
// 它必须占住处理这次请求的协程：Handler 一返回，net/http 就会回收底层连接。
// 读出错（断网、对端关闭、超时）就返回，由调用方决定是否要通知对手。
func (c *Conn) ReadLoop(dispatch func(ClientMessage)) {
	c.conn.SetReadLimit(c.opts.MaxMessage)
	_ = c.conn.SetReadDeadline(time.Now().Add(c.opts.PongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(c.opts.PongWait))
	})

	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}

		var msg ClientMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			// 收到脏包不踢人：前端版本不一致时偶尔会多发一条旧格式消息，
			// 断开重连只会让玩家更困惑，回一条 error 让它自己收敛。
			slog.Warn("bad client message", "error", err)
			c.Send(ErrorEnvelope(msg.Seq, CodeInternal, "消息格式不对"))
			continue
		}
		dispatch(msg)
	}
}
