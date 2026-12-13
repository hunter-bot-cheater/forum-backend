// 发版后，「已经开着的标签页」不会自己换包。
//
// 这不是理论问题：批量上传上线那天，浏览器里那页是发版前打开的，
// 一直是老代码（旧上传框写死 limit 1），用户拖了三个文件只进去一个，
// 看上去像新功能没生效。真实原因只是「页面没刷新」。
//
// 这里做一个很轻的版本探测：定时取一次首页 HTML（no-cache），
// 比对里面引用的入口脚本名。Vite 每次构建都会给入口换一个 hash 名，
// 名字一变就说明线上是新包了，于是提示用户刷新。
//
// 为什么比对「入口脚本名」而不是加一个 /api/version 接口：
//   - 前端包和后端进程是分开部署的，接口版本号说不了前端有没有换；
//   - 首页 HTML 本来就必须是 no-cache 的，取它不会有缓存陷阱；
//   - 一个静态请求，几十字节，比一次接口调用的成本还低。

// entryFromHtml 从首页 HTML 里取出入口脚本地址。
//
// 生产的 Vite 产物形如 <script type="module" crossorigin src="/assets/index-xxx.js">；
// 开发期是 <script type="module" src="/src/main.ts">，也照样能取到，
// 只是开发期不会启用探测（见 UpdateNotice.vue）。
export function entryFromHtml(html: string): string {
  const moduleTag = /<script[^>]*type=["']module["'][^>]*src=["']([^"']+)["']/i.exec(html)
  if (moduleTag) {
    return moduleTag[1]
  }
  // 兜底：万一哪天模板顺序变了，只要还有一段外链 js 就拿它当入口。
  const anyScript = /<script[^>]*src=["']([^"']+\.js)["']/i.exec(html)
  return anyScript ? anyScript[1] : ''
}

// entryOfDocument 取当前页面正在跑的入口脚本地址。
export function entryOfDocument(doc: Document): string {
  const el = doc.querySelector('script[type="module"]')
  return el?.getAttribute('src') ?? ''
}

// normalizeEntry 只保留路径部分再比较。
//
// 开发时是 "/src/main.ts"，生产是 "/assets/index-ByYf0wBT.js"，
// 而 <base>、反向代理前缀、绝对地址（https://host/assets/x.js）都可能让
// 两边写法不完全一致。比路径名足够判断「是不是同一个包」。
export function normalizeEntry(entry: string): string {
  if (entry === '') {
    return ''
  }
  try {
    return new URL(entry, 'http://local.invalid').pathname
  } catch {
    return entry
  }
}

// isStale 判断线上入口和页面里的入口是不是同一个。
// 任一侧取不到时返回 false：宁可漏报，也不要因为一次请求失败就催人刷新。
export function isStale(current: string, latest: string): boolean {
  const a = normalizeEntry(current)
  const b = normalizeEntry(latest)
  if (a === '' || b === '') {
    return false
  }
  return a !== b
}
