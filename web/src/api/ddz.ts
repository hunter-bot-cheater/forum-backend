import request from '@/utils/request'

// 本文件是后端 internal/ddz/rest.go 的镜像，字段名保持 snake_case。
//
// 斗地主只有「把人送到桌边」这三件事走 HTTP：开桌、按房号进桌、离开。
// 准备、叫分、出牌、聊天全在 /api/ws/ddz 上——那些是回合制的即时动作，
// 走 HTTP 每一下都要一次往返，读秒那一秒里能卡掉半秒。

// DdzTable 是建桌与进桌的返回。table_id 拿去连 WS，房号只是给人念的。
export interface DdzTable {
  table_id: number
  code: string
  capacity: number
}

// createDdzTable 开一张新牌桌，自己先占 0 号位。
//
// seats 是房间容量：3 人是标准局，4 人两副牌，2 人开局会自动补一个机器人
// （两个真人各 26 张没有配合可言，补一位才是能玩的斗地主）。
// 不静默失败：点了「开一桌」什么都没有发生是最难查的那种。
export function createDdzTable(seats = 3) {
  return request<DdzTable>({
    url: '/ddz/tables',
    method: 'post',
    data: { seats },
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
