import type { Router } from 'vue-router'

/* 路由分包预取。
 *
 * 所有页面都是 () => import('@/views/xxx.vue') 的动态导入，浏览器首次进站
 * 只会下载当前这一页的 chunk。点「资料」「热榜」时要先发一次请求把 chunk 取回来，
 * 这中间页面区域是空的——上一版还叠了 0.16s 淡入，观感就是「先白一帧、再浮出来」。
 *
 * 这里在首屏渲染完、浏览器空闲时把剩下的 chunk 全部拉一遍。
 * chunk 到了之后组件已经在内存里，点导航就是同步换组件，一帧内完成，即「无感」。
 *
 * 三点边界：
 *  1. 只在 idle 时跑，绝不抢首屏的带宽与主线程；
 *  2. 省流量模式或 2G/3G 网络直接跳过（import() 会真的下载，这里不能装看不见）；
 *  3. 失败一律吞掉。预取是纯优化，某一块 404 或超时不该在控制台留下红色报错，
 *     更不该影响后续真正的导航——那时浏览器会按正常流程重新请求。
 */

type ChunkLoader = () => Promise<unknown>

// requestIdleCallback 在 Safari 上直到 16.4 才可用，退回定时器。
const IDLE_TIMEOUT_MS = 3000
const FALLBACK_DELAY_MS = 800

function onIdle(task: () => void) {
  const idle = (window as Window & { requestIdleCallback?: (cb: () => void, opts?: { timeout: number }) => number })
    .requestIdleCallback
  if (typeof idle === 'function') {
    idle(task, { timeout: IDLE_TIMEOUT_MS })
    return
  }
  window.setTimeout(task, FALLBACK_DELAY_MS)
}

// 弱网下预取会把用户真正想看的页面挤在后面。
// NetworkInformation 是 Chromium 独有的，取不到就当作「网络未知、照常预取」。
function shouldPrefetch(): boolean {
  const nav = navigator as Navigator & {
    connection?: { saveData?: boolean; effectiveType?: string }
  }
  const conn = nav.connection
  if (!conn) {
    return true
  }
  if (conn.saveData === true) {
    return false
  }
  return conn.effectiveType !== 'slow-2g' && conn.effectiveType !== '2g' && conn.effectiveType !== '3g'
}

export function prefetchRouteChunks(router: Router) {
  if (!shouldPrefetch()) {
    return
  }

  // 惰性路由在路由表里的 component 就是这个 loader 函数本身。
  // 走 components（复数）而不是 component：vue-router 把每个记录统一存成
  // 「具名视图 → 组件」的表，默认视图叫 default。这样命名视图（如果以后用）
  // 也会被一并预取。
  const loaders: ChunkLoader[] = []
  for (const record of router.getRoutes()) {
    for (const view of Object.values(record.components ?? {})) {
      // 静态引入的（比如 Layout）是组件对象，不是函数，跳过。
      if (typeof view === 'function') {
        loaders.push(view as ChunkLoader)
      }
    }
  }

  const unique = Array.from(new Set(loaders))
  const started = new Set<ChunkLoader>()

  onIdle(() => {
    for (const load of unique) {
      // 同一个 loader 出现两次（比如 /pool 与 /pool/join/:code 共用大厅组件）会命中
      // 模块缓存，不发第二次请求；这里去重只是省掉一轮微任务。
      if (started.has(load)) {
        continue
      }
      started.add(load)
      // 不 await、不 Promise.all：一块失败不该拖住其它块。
      load().catch(() => undefined)
    }
  })
}
