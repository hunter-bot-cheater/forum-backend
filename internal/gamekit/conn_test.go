package gamekit

import (
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// testConnOptions 关掉心跳、放长读超时，测试里不想被 ping 或掉线判定干扰。
func testConnOptions() ConnOptions {
	options := DefaultConnOptions()
	options.WriteWait = 5 * time.Second
	options.PongWait = time.Minute
	options.PingPeriod = time.Minute
	return options
}

// dialTestConn 起一个只跑 Conn 的服务端，返回客户端连接。
// handle 在升级完成后执行，参数是服务端这条连接。
func dialTestConn(t *testing.T, handle func(conn *Conn)) *websocket.Conn {
	t.Helper()
	return dialTestConnWith(t, testConnOptions(), handle)
}

// dialTestConnWith 与 dialTestConn 相同，但可以改连接参数（发件箱容量之类）。
func dialTestConnWith(t *testing.T, options ConnOptions, handle func(conn *Conn)) *websocket.Conn {
	t.Helper()
	upgrader := websocket.Upgrader{}
	ready := make(chan struct{})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		conn := NewConn(raw, options)
		close(ready)
		defer conn.Close()
		handle(conn)
	}))
	t.Cleanup(server.Close)

	url := "ws" + strings.TrimPrefix(server.URL, "http")
	client, resp, err := websocket.DefaultDialer.Dial(url, nil)
	if resp != nil {
		// 升级成功时 Body 是个空壳，但 dialer 仍然返回它，关掉才算干净。
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatalf("握手失败：%v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	// 等服务的 handle 真的拿到连接，避免用例和升级抢时序。
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("服务端没有完成升级")
	}
	return client
}

// TestConnRoundTrip 一条真实连接上三个方向都要通：
// 服务端 Send 客户端读得到，客户端上行能进 dispatch，dispatch 里再 Send 也能到。
func TestConnRoundTrip(t *testing.T) {
	received := make(chan ClientMessage, 4)

	client := dialTestConn(t, func(conn *Conn) {
		go conn.WriteLoop()
		conn.Send(Envelope{Type: "hello"})
		conn.ReadLoop(func(msg ClientMessage) {
			received <- msg
			conn.Send(Envelope{Type: "echo", Seq: msg.Seq})
		})
	})

	_, data, err := client.ReadMessage()
	if err != nil {
		t.Fatalf("读服务端推送失败：%v", err)
	}
	if !strings.Contains(string(data), `"hello"`) {
		t.Fatalf("第一条应当是 hello，实际 %s", data)
	}

	// 上行一条，dispatch 要收到解好的信封与原始 data。
	if err := client.WriteMessage(websocket.TextMessage, []byte(`{"type":"chat","seq":7,"data":{"text":"hi"}}`)); err != nil {
		t.Fatalf("上行失败：%v", err)
	}
	select {
	case msg := <-received:
		if msg.Type != "chat" || msg.Seq != 7 {
			t.Fatalf("dispatch 收到的信封不对：%+v", msg)
		}
		if string(msg.Data) != `{"text":"hi"}` {
			t.Fatalf("data 应当原样保留，实际 %s", msg.Data)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("服务端没收到上行消息")
	}

	_, data, err = client.ReadMessage()
	if err != nil {
		t.Fatalf("读回包失败：%v", err)
	}
	if !strings.Contains(string(data), `"echo"`) {
		t.Fatalf("第二条应当是 echo，实际 %s", data)
	}
}

// TestConnBadMessageGetsErrorFrame 收到解不动的包回一条 error，但不断连接：
// 前端版本不一致时偶尔会多发一条旧格式消息，断开重连只会让玩家更困惑。
func TestConnBadMessageGetsErrorFrame(t *testing.T) {
	client := dialTestConn(t, func(conn *Conn) {
		go conn.WriteLoop()
		conn.ReadLoop(func(ClientMessage) {})
	})

	if err := client.WriteMessage(websocket.TextMessage, []byte(`{oops`)); err != nil {
		t.Fatalf("发送脏包失败：%v", err)
	}

	_ = client.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, data, err := client.ReadMessage()
	if err != nil {
		t.Fatalf("应当收到一条 error 帧：%v", err)
	}
	text := string(data)
	if !strings.Contains(text, `"type":"error"`) || !strings.Contains(text, `"internal"`) {
		t.Fatalf("错误帧内容不对：%s", text)
	}

	// 连接还活着：再发一条合法消息不该报错。
	if err := client.WriteMessage(websocket.TextMessage, []byte(`{"type":"leave"}`)); err != nil {
		t.Fatalf("脏包之后连接应当还能用：%v", err)
	}
}

// TestConnCloseWithSendsCloseCode 关连接前先发业务关闭码：
// 握手前的 HTTP 状态码在浏览器里读不到，但关闭码读得到。
// 没有这一帧，客户端会把「观战名额满了」当成普通断网，白白退避重试。
func TestConnCloseWithSendsCloseCode(t *testing.T) {
	client := dialTestConn(t, func(conn *Conn) {
		conn.CloseWith(4001, "观战人数已满")
	})

	_ = client.SetReadDeadline(time.Now().Add(3 * time.Second))
	for i := 0; i < 3; i++ {
		_, _, err := client.ReadMessage()
		if err == nil {
			continue
		}
		var closeErr *websocket.CloseError
		if !errors.As(err, &closeErr) {
			t.Fatalf("应当是关闭帧，实际 %v", err)
		}
		if closeErr.Code != 4001 || closeErr.Text != "观战人数已满" {
			t.Fatalf("关闭码不对：%d %s", closeErr.Code, closeErr.Text)
		}
		return
	}
	t.Fatal("没读到关闭帧")
}

// TestConnSendDropsWhenPeerIsSlow 发件箱满了就返回 false，不能阻塞调用方：
// 对局协程要是卡在写上，整场都停住。
func TestConnSendDropsWhenPeerIsSlow(t *testing.T) {
	options := testConnOptions()
	options.SendBuffer = 1
	results := make(chan bool, 4)

	// 这里故意不启动 WriteLoop：没人消费发件箱，第二条必然进不去。
	dialTestConnWith(t, options, func(conn *Conn) {
		results <- conn.Send(Envelope{Type: "first"})
		results <- conn.Send(Envelope{Type: "second"})
	})

	if !<-results {
		t.Fatal("第一条应当进队列")
	}
	if <-results {
		t.Fatal("发件箱满了应当返回 false")
	}
}

// TestConnSendSurvivesUnmarshalableData 序列化失败是服务端自己的 bug，
// 不该因此断掉玩家连接：Send 返回 true，连接继续可用。
func TestConnSendSurvivesUnmarshalableData(t *testing.T) {
	results := make(chan bool, 1)
	dialTestConn(t, func(conn *Conn) {
		results <- conn.Send(Envelope{Type: "bad", Data: math.Inf(1)})
	})

	if !<-results {
		t.Fatal("序列化失败时应当返回 true，保住连接")
	}
}

// TestConnWriteLoopSendsHeartbeat 心跳跟着 ping 一起下发：
// websocket 的 ping 是控制帧，页面里的 JS 看不到，前端只能靠这条数据帧判断连接死活。
func TestConnWriteLoopSendsHeartbeat(t *testing.T) {
	options := testConnOptions()
	options.PingPeriod = 20 * time.Millisecond
	options.Heartbeat = []byte(`{"type":"ping","data":{}}`)

	client := dialTestConnWith(t, options, func(conn *Conn) {
		go conn.WriteLoop()
		// 占住连接：handler 一返回，defer 会把连接关掉。
		conn.ReadLoop(func(ClientMessage) {})
	})

	_ = client.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, data, err := client.ReadMessage()
	if err != nil {
		t.Fatalf("没收到心跳：%v", err)
	}
	if !strings.Contains(string(data), `"type":"ping"`) {
		t.Fatalf("心跳内容不对：%s", data)
	}
}
