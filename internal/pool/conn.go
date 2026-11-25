package pool

import (
	"github.com/gorilla/websocket"

	"forum-backend/internal/gamekit"
)

// 连接本身（读协程、写协程、心跳、关闭码）搬到了 internal/gamekit，
// 斗地主用同一份。这里只留对局特有的两处配置与一个类型别名。

// gameHeartbeatFrame 是跟控制帧一起发下去的应用层心跳。
//
// websocket 的 ping 是控制帧，浏览器自动回 pong，页面里的 JS 看不到，
// 前端就没法自己判断连接死活。多推一条普通数据帧，前端拿它当时钟用
// （见 web/src/game/protocol.ts 的看门狗）。前端认不出这个 type，直接忽略。
var gameHeartbeatFrame = []byte(`{"type":"ping","data":{}}`)

// gameConnOptions 在对局连接上沿用 gamekit 的基准时长，只把上行上限调到
// 1 MiB：客户端会把整杆算好一起发上来（轨迹、事件、终局），开球约 130 KiB，
// 撞库多、球一直滚的长杆会到四百多 KiB。
var gameConnOptions = func() gamekit.ConnOptions {
	options := gamekit.DefaultConnOptions()
	options.MaxMessage = 1024 << 10
	options.Heartbeat = gameHeartbeatFrame
	return options
}()

// wsConn 是对局连接。类型别名让 Match、Handler 里几十处签名保持原样。
type wsConn = gamekit.Conn

// newWSConn 在升级成功后调用。
func newWSConn(raw *websocket.Conn) *wsConn {
	return gamekit.NewConn(raw, gameConnOptions)
}
