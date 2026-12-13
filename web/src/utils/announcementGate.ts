// 「进站要不要自动弹公告」的唯一判断，单独拆出来是为了能直接测。
//
// 两条否定条件：
//   - 没登录（公告是站内通知，游客没有可执行的事）；
//   - 当前是登录页 / 注册页（人还没进站，先挡一层公告是注册流程里最多余的一步）。
//
// routeName 为空表示首条路由还没解析完（App 挂载在 router.isReady 之前），
// 这时返回 false，等名字出来再判——不能把空名字当成「不是登录页」。
export const AUTH_ROUTE_NAMES = new Set(['Login', 'Register'])

export function shouldAutoShowAnnouncement(input: {
  token?: string | null
  // 路由名在 vue-router 里是 string | symbol，这里都收，内部统一转字符串比较。
  routeName?: string | symbol | null
}): boolean {
  if (!input.token || !input.routeName) {
    return false
  }
  return !AUTH_ROUTE_NAMES.has(String(input.routeName))
}
