// WebSocket 在线连接压测（k6）。
//
// 用法：
//   k6 run -e BASE_URL=https://你的域名 -e TOKEN=<access_token> scripts/loadtest/ws.js
//
// 它压的是「同时挂着多少条长连接」，不是吞吐。
// /api/ws 单独一个限流桶（capacity 30、每秒补 5），所以：
//   - 50 条同时握手里会有一部分直接 429，那是限流，不是连接泄漏；
//   - 要看「能不能扛住 N 条常驻连接」，把 stages 的峰值压到 25 以内。
//
// 单 token 多连接在服务端是允许的（同一用户多标签页各算一条），
// 所以一个账号就能压出多条连接。要测「多用户」维度，得换成一组 token，
// 见 docs/15 的「多用户」一节。

import ws from 'k6/ws'
import { check } from 'k6'
import { Counter, Gauge } from 'k6/metrics'

const BASE = (__ENV.BASE_URL || 'http://127.0.0.1:8080').replace('http://', 'ws://').replace('https://', 'wss://')
const TOKEN = __ENV.TOKEN || ''
const HOLD_MS = Number(__ENV.HOLD_MS || 60000)

// 握手失败里要能区分「被限流」和「别的错」，所以 429 单列一个计数器。
const opened = new Counter('ws_open_ok')
const rejected = new Counter('ws_open_429')
const failed = new Counter('ws_open_other')
const received = new Counter('ws_messages_recv')
const liveConn = new Gauge('ws_live_conn')

export const options = {
  scenarios: {
    // 峰值 25，比限流桶容量 30 低一档，保证加压阶段不会大面积 429。
    online: {
      executor: 'ramping-vus',
      startVUs: 0,
      stages: [
        { target: 10, duration: '20s' },
        { target: 10, duration: '40s' },
        { target: 25, duration: '20s' },
        { target: 25, duration: '40s' },
        { target: 0, duration: '10s' },
      ],
      exec: 'connect',
    },
  },
  thresholds: {
    // 握手成功率要看得过去：被限流的不算进这一条，所以这里只要求「成功过」。
    'ws_open_ok': ['count>0'],
  },
}

export function connect() {
  const url = BASE + '/api/ws/notifications?token=' + encodeURIComponent(TOKEN)

  const res = ws.connect(url, { tags: { name: 'ws-notifications' } }, function (socket) {
    socket.on('open', function () {
      opened.add(1)
      liveConn.add(1)
    })

    // 服务端的 ping 与业务推送都会走到这里。只计数，不做处理：
    // 压测要的是「连接能不能一直活着」，消息内容与正确性由功能测试管。
    socket.on('message', function () {
      received.add(1)
    })

    socket.on('error', function () {
      liveConn.add(-1)
    })

    socket.on('close', function () {
      liveConn.add(-1)
    })

    // 挂着 HOLD_MS 后主动断开。不主动断的话，ramping-vus 降 VU 时
    // 连接会一直挂到服务端读超时，压测结束后服务端还有一堆僵尸连接。
    socket.setTimeout(function () {
      socket.close()
    }, HOLD_MS)
  })

  if (res && res.status === 101) {
    check(res, { '握手 101': function (r) { return r.status === 101 } })
  } else if (res && res.status === 429) {
    rejected.add(1)
  } else {
    failed.add(1)
    check(res, { '握手 101': function (r) { return false } })
  }
}
