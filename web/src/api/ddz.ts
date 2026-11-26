import request from '@/utils/request'

// 本文件是后端 internal/ddz/rest.go 的镜像，字段名保持 snake_case。
//
// 斗地主只有「把人送到桌边」这三件事走 HTTP：开桌、按房号进桌、离开。
// 准备、叫分、出牌、聊天全在 /api/ws/ddz 上——那些是回合制的即时动作，
// 走 HTTP 每一下都要一次往返，读秒那一秒里能卡掉半秒。

// DdzPhaseName 是牌桌阶段，与后端 Phase 的四个值一致。
export type DdzPhaseName = 'waiting' | 'bidding' | 'playing' | 'settled'

// DdzTable 是建桌与进桌的返回。table_id 拿去连 WS，房号只是给人念的。
export interface DdzTable {
  table_id: number
  code: string
  capacity: number
  // you 是我坐在几号位（进桌接口还没坐下时可能是 -1）。
  you: number
  // host 表示我是不是房主，改人数只有房主能做。
  host: boolean
}

// createDdzTable 开一张新牌桌，自己先占 0 号位。
//
// seats 是房间容量：2 人是单挑（一副牌各 17 张、底牌 3 张、余 17 张作废），
// 3 人是标准局，4 人两副牌。开桌的人就是房主。
// 不静默失败：点了「开一桌」什么都没有发生是最难查的那种。
export function createDdzTable(seats = 3) {
  return request<DdzTable>({
    url: '/ddz/tables',
    method: 'post',
    data: { seats },
  })
}

// setDdzTableCapacity 改房间人数。大厅里点人数标签走这条，牌桌里走 WS 命令。
//
// 服务端会再校验一遍（只有房主、只有准备阶段、不能比在座人数少），
// 前端禁用按钮只是少一次往返。
export function setDdzTableCapacity(tableId: number | string, capacity: number) {
  return request<DdzTable>({
    url: '/ddz/tables/' + String(tableId) + '/capacity',
    method: 'post',
    data: { capacity },
  })
}

// joinDdzTable 按六位房号进桌。房号不对或桌子已回收，服务端给同一句话。
//
// 拿到 table_id 就跳牌桌页，坐不坐得上由 WS 决定（坐满就观战）。
export function joinDdzTable(code: string) {
  return request<DdzTable>({
    url: '/ddz/tables/join',
    method: 'post',
    data: { code },
  })
}

// leaveDdzTable 主动离开牌桌。关页面也会走断线处理，但「点退出」要立刻生效：
// 等待阶段腾座位，开局之后转机器人。
export function leaveDdzTable(tableId: number | string) {
  return request<null>({
    url: '/ddz/tables/' + String(tableId) + '/leave',
    method: 'post',
    // 座位早就没了（比如牌桌被回收）也算退出成功，不需要红条。
    quiet: true,
  })
}

// ===== 在线邀请与观战 =====
//
// 与台球同一套语义：在线名单只排除「正在牌桌上打」的人，邀请一分钟过期，
// 一个人同时只能挂一条待接受的邀请。后端的规则在 internal/ddz/invite_rest.go。

// DdzOnlineUser 是「现在能邀请的人」里的一条。
export interface DdzOnlineUser {
  user_id: number
  nickname: string
  avatar: string
}

// DdzPlayerBrief 是邀请卡片上的发起人。
export interface DdzPlayerBrief {
  user_id: number
  nickname: string
  avatar: string
}

// DdzPendingInvite 是「我收到的邀请」。
export interface DdzPendingInvite {
  invite_id: string
  table_id: number
  code: string
  from: DdzPlayerBrief
  expires_in: number
}

// DdzInvite 是发出邀请后的返回。
export interface DdzInvite {
  invite_id: string
  table_id: number
  code: string
  expires_in: number
}

// DdzAcceptResult 是接受邀请后的返回，前端拿 table_id 直接跳牌桌页。
export interface DdzAcceptResult {
  table_id: number
  code: string
}

// DdzLiveTable 是大厅「正在打」列表里的一条。
export interface DdzLiveTable {
  table_id: number
  code: string
  phase: DdzPhaseName
  capacity: number
  occupied: number
  round: number
  watchers: number
  players: Array<{
    seat: number
    user_id: number
    nickname: string
    bot: boolean
    ready: boolean
    online: boolean
    landlord: boolean
    count: number
    bid: number
  }>
}

// DdzMyTable 是大厅里「我这一桌」的概况。字段与后端 tableInfo 一致。
//
// players 的长度是「容量与本局人数里大的那个」：2 人房开局会补到 3 人，
// 座位图要能跟着长大，否则第三个人看不见。
export interface DdzMyTable {
  table_id: number
  code: string
  // you 是我坐在几号位，没坐是 -1。
  you: number
  phase: DdzPhaseName
  capacity: number
  seats: number
  round: number
  // host 表示我是不是房主：只有房主能改人数。
  host: boolean
  players: DdzMyTablePlayer[]
}

// DdzMyTablePlayer 是座位图上的一个位子。空位只有 seat 与 bid=-1。
export interface DdzMyTablePlayer {
  seat: number
  user_id: number
  nickname: string
  bot: boolean
  ready: boolean
  online: boolean
  landlord: boolean
  count: number
  bid: number
}

// getMyDdzTable 问我此刻坐在哪张牌桌上，没坐返回 null。
//
// 大厅靠它画自己那张桌，也是「回到牌桌」入口的唯一来源：
// 开桌接口返回的编号只活在牌桌页的内存里，退回大厅就没了。
export function getMyDdzTable() {
  return request<DdzMyTable | null>({
    url: '/ddz/my-table',
    method: 'get',
    quiet: true,
  })
}

// listDdzOnline 拉在线名单。大厅与牌桌的邀请面板都轮询它。
export function listDdzOnline() {
  return request<DdzOnlineUser[]>({
    url: '/ddz/online',
    method: 'get',
    // 轮询接口：失败时面板自己有错误态，不要再弹全局红条。
    quiet: true,
  })
}

// listDdzLive 拉正在进行的牌桌，供大厅挑一桌观战。
export function listDdzLive() {
  return request<DdzLiveTable[]>({
    url: '/ddz/live',
    method: 'get',
    quiet: true,
  })
}

// listPendingDdzInvites 拉我收到的、还没处理的邀请。
export function listPendingDdzInvites() {
  return request<DdzPendingInvite[]>({
    url: '/ddz/invites/pending',
    method: 'get',
    quiet: true,
  })
}

// createDdzInvite 邀请一个人进我这一桌。
export function createDdzInvite(toUserId: number, tableId: number) {
  return request<DdzInvite>({
    url: '/ddz/invites',
    method: 'post',
    data: { to_user_id: toUserId, table_id: tableId },
  })
}

// acceptDdzInvite 接受邀请。不必先坐下：服务端会先把座位占下来。
export function acceptDdzInvite(inviteId: string) {
  return request<DdzAcceptResult>({
    url: '/ddz/invites/' + inviteId + '/accept',
    method: 'post',
  })
}

// declineDdzInvite 拒绝邀请。
export function declineDdzInvite(inviteId: string) {
  return request<null>({
    url: '/ddz/invites/' + inviteId + '/decline',
    method: 'post',
    quiet: true,
  })
}

// cancelDdzInvite 撤回我发出去的邀请。
export function cancelDdzInvite(inviteId: string) {
  return request<null>({
    url: '/ddz/invites/' + inviteId + '/cancel',
    method: 'post',
    quiet: true,
  })
}
