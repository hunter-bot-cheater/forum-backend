// 论坛读接口压测（k6）。
//
// 用法：
//   k6 run -e BASE_URL=https://你的域名 scripts/loadtest/api.js
//   k6 run -e BASE_URL=http://127.0.0.1:8080 scripts/loadtest/api.js   # 本机联调
//
// 只压读接口，不写库。写接口会给生产留脏数据，而读接口是绝大部分流量所在；
// 写路径的容量靠「单条手工请求 + 慢查询分析」评估，不靠压测刷出来。
//
// 两个必须知道的背景：
//   1. /api 全组挂着一个按 IP 的令牌桶（生产 capacity 40、每秒补 8）。
//      单 IP 打到 8 QPS 以上一定出现 429，那是限流生效，不是服务变慢。
//   2. /healthz、/readyz 在根路径，不进这个桶，所以冒烟阶段可以随便打。

import http from 'k6/http'
import { check, sleep } from 'k6'
import { Rate, Trend } from 'k6/metrics'

const BASE = __ENV.BASE_URL || 'http://127.0.0.1:8080'

// 三个自定义指标。k6 自带的 http_req_failed 把 4xx 和 5xx 一起算失败，
// 而 429 与 5xx 在这里是完全不同的两件事，必须分开：
// 429 说明压测打过了限流线，5xx 说明服务真的坏了。
const hit429 = new Rate('api_429')
const hit5xx = new Rate('api_5xx')
const latency = new Trend('api_ok_ms', true)

// setup 在每个场景开始前跑一次，用来取一条真实存在的文章 id。
// 详情接口拿不到真实 id 会全 404，那压出来的延迟数字没有意义。
// 用正则从响应里捞 id，而不是 JSON 解析：外层包装字段改名时这个脚本不用跟着改。
export function setup() {
  const res = http.get(BASE + '/api/articles?page=1&page_size=10', { tags: { api: 'setup' } })
  let id = 1
  if (res.status === 200 && res.body) {
    const found = res.body.match(/"id"\s*:\s*(\d+)/)
    if (found) {
      id = Number(found[1])
    }
  }
  return { articleId: id }
}

export const options = {
  scenarios: {
    // 冒烟：1 个虚拟用户把每个接口按顺序打一遍。
    // 它的作用是「先证明链路通」，任何一条不是 200 就在报告里一眼看到，
    // 不用等到加压之后从 5xx 里猜是哪个接口挂了。
    smoke: {
      executor: 'constant-vus',
      vus: 1,
      duration: '15s',
      exec: 'smoke',
      tags: { layer: 'smoke' },
    },

    // 稳态读：按「每秒 N 个请求」加压，而不是按虚拟用户数。
    // 用 arrival-rate 的理由：固定 VU 时，服务越慢每 VU 的发请求速度越慢，
    // 总 QPS 会自己降下来，你看到的「稳定」其实是压测端在等。
    // 固定到达率则会一直往服务里灌，服务撑不住就直接体现在延迟与错误率上。
    //
    // 阶梯按 2 → 8 → 20 → 50 QPS 走：
    // 8 是限流线，20 与 50 只有在临时放开限流之后才有意义（见 docs/15）。
    read: {
      executor: 'ramping-arrival-rate',
      startTime: '20s',
      startRate: 1,
      timeUnit: '1s',
      preAllocatedVUs: 30,
      maxVUs: 300,
      stages: [
        { target: 2, duration: '20s' },
        { target: 8, duration: '40s' },
        { target: 20, duration: '60s' },
        { target: 50, duration: '60s' },
        { target: 0, duration: '20s' },
      ],
      exec: 'read',
      tags: { layer: 'read' },
    },
  },

  // 阈值就是验收标准，不满足时 k6 退出码非 0。
  // 5xx 一条都不许有：任何 5xx 都是代码缺陷，跟容量无关。
  // P95 800ms 是「用户还能忍」的上限，按自己的体感改。
  thresholds: {
    'api_5xx': ['rate==0'],
    'http_req_duration{layer:read}': ['p(95)<800'],
  },

  // 默认只给 avg/p95，看不出长尾。补上 p99 与 max，长尾问题在压测里最容易被吃掉。
  summaryTrendStats: ['avg', 'min', 'med', 'p(90)', 'p(95)', 'p(99)', 'max'],
}

// 冒烟：逐个接口确认 200。
export function smoke(data) {
  const urls = [
    BASE + '/healthz',
    BASE + '/readyz',
    BASE + '/api/articles?page=1&page_size=10',
    BASE + '/api/tags',
    BASE + '/api/articles/hot',
    BASE + '/api/articles/' + data.articleId,
  ]
  for (let i = 0; i < urls.length; i++) {
    const res = http.get(urls[i], { tags: { api: 'smoke' } })
    check(res, {
      '冒烟返回 200': function (r) {
        return r.status === 200
      },
    })
  }
  sleep(1)
}

// 稳态读：按接近真实的访问比例分配请求。
// 列表 55%、详情 25%、标签云 12%、热榜 8%。
// 这个比例不是拍的，是按页面实际会打的接口估的：每次进首页打列表，
// 点进文章打详情，标签云与热榜是附属入口。
export function read(data) {
  const roll = Math.random()
  let res
  if (roll < 0.55) {
    res = http.get(BASE + '/api/articles?page=1&page_size=10', { tags: { api: 'list' } })
  } else if (roll < 0.8) {
    res = http.get(BASE + '/api/articles/' + data.articleId, { tags: { api: 'detail' } })
  } else if (roll < 0.92) {
    res = http.get(BASE + '/api/tags', { tags: { api: 'tags' } })
  } else {
    res = http.get(BASE + '/api/articles/hot', { tags: { api: 'hot' } })
  }

  // 429 单独记，并且直接返回：被限流的请求没有进业务层，
  // 把它的耗时算进延迟分布会把 P95 拉得好看得离谱（限流器 2ms 就返回了）。
  if (res.status === 429) {
    hit429.add(1)
    return
  }
  hit429.add(0)

  if (res.status >= 500) {
    hit5xx.add(1)
  } else {
    hit5xx.add(0)
  }

  // 延迟只统计 200：404 是 id 取错了，不代表服务慢。
  if (res.status === 200) {
    latency.add(res.timings.duration)
  }

  check(res, {
    '没有出现 5xx': function (r) {
      return r.status < 500
    },
  })
}
