// 时间与 id 的小工具，聊天界面专用。
// 不引 dayjs / date-fns：这里只需要两种固定格式，
// 为两行格式化代码加一个依赖包，包体积和升级成本都不划算。

// pad2 补零到两位：9 -> "09"。
function pad2(n: number): string {
  if (n < 10) {
    return '0' + String(n)
  }
  return String(n)
}

// isSameDay 判断两个时间是不是同一天（按本地时区）。
function isSameDay(a: Date, b: Date): boolean {
  return (
    a.getFullYear() === b.getFullYear() &&
    a.getMonth() === b.getMonth() &&
    a.getDate() === b.getDate()
  )
}

// formatChatTime 是聊天气泡上方/旁边的时间。
// 今天的消息只显示时分，昨天显示「昨天 HH:mm」，
// 更早的带上日期——聊天记录容易跨天，只给时分会让「这条是今天的还是上周的」分不清。
export function formatChatTime(input: string): string {
  const d = new Date(input)
  if (Number.isNaN(d.getTime())) {
    return ''
  }
  const now = new Date()
  const hm = pad2(d.getHours()) + ':' + pad2(d.getMinutes())

  if (isSameDay(d, now)) {
    return hm
  }
  const yesterday = new Date(now.getTime() - 24 * 60 * 60 * 1000)
  if (isSameDay(d, yesterday)) {
    return '昨天 ' + hm
  }
  if (d.getFullYear() === now.getFullYear()) {
    return d.getMonth() + 1 + '月' + d.getDate() + '日 ' + hm
  }
  return d.getFullYear() + '-' + pad2(d.getMonth() + 1) + '-' + pad2(d.getDate()) + ' ' + hm
}

// formatListTime 是会话列表右侧那一小列时间。
// 位置窄，只保留最粗的粒度：今天给时分，昨天给「昨天」，更早给月日。
export function formatListTime(input: string): string {
  const d = new Date(input)
  if (Number.isNaN(d.getTime())) {
    return ''
  }
  const now = new Date()
  if (isSameDay(d, now)) {
    return pad2(d.getHours()) + ':' + pad2(d.getMinutes())
  }
  const yesterday = new Date(now.getTime() - 24 * 60 * 60 * 1000)
  if (isSameDay(d, yesterday)) {
    return '昨天'
  }
  if (d.getFullYear() === now.getFullYear()) {
    return String(d.getMonth() + 1) + '/' + String(d.getDate())
  }
  return String(d.getFullYear()) + '/' + String(d.getMonth() + 1) + '/' + String(d.getDate())
}

// formatRelativeTime 是文章列表与详情里的时间。
//
// 论坛里读者关心的是「多久以前」而不是精确到分秒的时刻：
// 「3 小时前」比「2026-11-16 13:20」更容易判断新旧。
// 超过一天就退回日历日期：「49 天前」反而要心算。
//
// 和 formatListTime 的区别：那个是会话列表右侧的窄列，只用「昨天」「9/1」这种最短形式；
// 这里挂在文章标题下面，空间够，所以给「几分钟前 / 几小时前」这类更有信息量的说法。
export function formatRelativeTime(input: string): string {
  const d = new Date(input)
  if (Number.isNaN(d.getTime())) {
    return ''
  }
  const now = new Date()
  const diffMs = now.getTime() - d.getTime()

  // 服务端时钟可能比客户端快几秒，未来时间按「刚刚」处理，
  // 否则会显示成「-1 分钟前」。
  if (diffMs < 60 * 1000) {
    return '刚刚'
  }
  if (diffMs < 60 * 60 * 1000) {
    return String(Math.floor(diffMs / (60 * 1000))) + ' 分钟前'
  }
  // 小时数只在「同一个日历天」内使用。
  // 凌晨 1 点看昨晚 11 点的文章，按时间差是 2 小时，但这里会显示「昨天」：
  // 跨天之后读者想确认的是「哪天的」，不是「差几个钟头」。
  if (isSameDay(d, now)) {
    return String(Math.floor(diffMs / (60 * 60 * 1000))) + ' 小时前'
  }
  const yesterday = new Date(now.getTime() - 24 * 60 * 60 * 1000)
  if (isSameDay(d, yesterday)) {
    return '昨天'
  }
  if (d.getFullYear() === now.getFullYear()) {
    return String(d.getMonth() + 1) + '月' + String(d.getDate()) + '日'
  }
  return String(d.getFullYear()) + '-' + pad2(d.getMonth() + 1) + '-' + pad2(d.getDate())
}

// newClientMsgId 生成发送幂等键。
//
// 优先用 crypto.randomUUID：浏览器原生、碰撞概率可以忽略。
// 但它只在安全上下文（https 或 localhost）里存在，
// 用局域网 IP 走 http 调试时是 undefined，所以必须有兜底——
// 少了这个兜底，测试环境发送会直接抛异常，而生产环境却正常，最难查的那种。
export function newClientMsgId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  const rand = Math.random().toString(36).slice(2, 10)
  return Date.now().toString(36) + '-' + rand
}

// formatCount 把浏览数这类计数压成短形式。
//
// 四位以内原样显示：刚发布的文章是 0、十几个、几百，精确数字更有信息量。
// 上万之后改成「1.2 万」：卡片底部那一行很窄，五位数会把作者名挤掉，
// 而读者看阅读数只关心量级，不关心个位。
// 不用 k：中文社区里「1.2k」反而要多想一步。
export function formatCount(n: number): string {
  if (!Number.isFinite(n) || n < 0) {
    return '0'
  }
  if (n < 10000) {
    return String(n)
  }
  // 保留一位小数，末尾的 .0 去掉：10000 显示「1 万」而不是「1.0 万」。
  const wan = (n / 10000).toFixed(1)
  if (wan.endsWith('.0')) {
    return wan.slice(0, -2) + ' 万'
  }
  return wan + ' 万'
}

// initials 取昵称首字给头像兜底。
// 用户没上传头像时 el-avatar 会显示一片空白，放一个字至少能区分不同的人。
export function initials(name: string): string {
  if (!name) {
    return '?'
  }
  // 用 Array.from 而不是 name[0]：emoji 和部分生僻字是代理对，
  // 直接取下标会截出半个字符，渲染成乱码方块。
  return Array.from(name)[0]
}

// formatBytes 把字节数压成「1.2 MB」这种给人看的写法。
//
// 资料列表里每行都要显示文件大小，而 31457280 这种数字要数位数才知道是多大。
// 三档足够：一份课件是 KB 到 MB 量级，再往上是视频，本项目不收。
// 一档以内保留一位小数（1.4 MB 比 1 MB 有信息量），两位数之后取整——
// 「12.7 MB」的小数位没人看，反而让一列数字宽度不齐。
export function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n <= 0) {
    return '0 B'
  }
  if (n < 1024) {
    return String(Math.round(n)) + ' B'
  }
  const kb = n / 1024
  if (kb < 1024) {
    return (kb < 10 ? kb.toFixed(1) : String(Math.round(kb))) + ' KB'
  }
  const mb = kb / 1024
  return (mb < 10 ? mb.toFixed(1) : String(Math.round(mb))) + ' MB'
}
