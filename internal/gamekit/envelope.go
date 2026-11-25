package gamekit

import (
	"encoding/json"
	"time"
)

// 下行信封与通用消息类型。
//
// 统一信封：type 定路由，seq 用于「请求—应答」配对，ts 让客户端算延迟。
// 不用裸结构体是因为一个连接上要跑好几种消息，每加一种就多一个顶层字段的话，
// 解析逻辑会变成一堆 if。

// Envelope 是下行信封。Data 由各游戏自己填，信封层不关心它的形状。
type Envelope struct {
	Type string `json:"type"`
	Seq  int    `json:"seq,omitempty"`
	TS   int64  `json:"ts"`
	Data any    `json:"data,omitempty"`
}

// ClientMessage 是上行信封。Data 交给各命令自己解。
//
// Data 必须是 json.RawMessage 而不是 []byte：后者在 encoding/json 里
// 对应的是 base64 字符串，客户端发对象过来会直接解不动。
type ClientMessage struct {
	Type string          `json:"type"`
	Seq  int             `json:"seq"`
	TS   int64           `json:"ts"`
	Data json.RawMessage `json:"data,omitempty"`
}

// ErrorData 是业务错误。Code 是稳定标识，Message 是给玩家看的中文。
type ErrorData struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// 两个游戏都会用到的消息类型。
//
// 其余类型（台球的 shot/aim、斗地主的 play/pass）由各自包定义：
// 它们只在自己那条连接上出现，放进这里反而要跟着每个游戏改。
const (
	// TypeError 是业务错误，与上行请求的 seq 配对。
	TypeError = "error"
	// TypePing 是随 ping 控制帧一起下发的应用层心跳，前端拿它当看门狗时钟。
	TypePing = "ping"
	// TypeChat 是一条聊天。
	TypeChat = "chat"
)

// CodeInternal 表示服务端自己出了问题（消息解不动、内部状态不对）。
const CodeInternal = "internal"

// ErrorEnvelope 拼一条错误下行，省得各处重复写时间戳。
func ErrorEnvelope(seq int, code, message string) Envelope {
	return Envelope{
		Type: TypeError,
		Seq:  seq,
		TS:   time.Now().UnixMilli(),
		Data: ErrorData{Code: code, Message: message},
	}
}
