<template>
  <!-- 邀请卡片。挂在根组件上，任何页面收到 ddz_invite 都能看到。
       位置在左下角：牌桌页的右下角是聊天按钮，压在那儿会挡住它。 -->
  <div v-if="items.length > 0" class="dit">
    <div v-for="item in items" :key="item.invite_id" class="dit__card">
      <img v-if="item.from.avatar" class="dit__avatar" :src="item.from.avatar" alt="" />
      <span v-else class="dit__avatar dit__avatar--text">{{ initial(item.from.nickname) }}</span>

      <div class="dit__text">
        <p class="dit__name">{{ item.from.nickname || '有人' }} 邀你打牌</p>
        <p class="dit__meta">房号 {{ item.code }} · {{ left(item) }} 秒后失效</p>
      </div>

      <button class="dit__btn dit__btn--go" type="button" :disabled="busy" @click="onAccept(item)">
        {{ busy ? '进入中…' : '接受' }}
      </button>
      <button class="dit__btn" type="button" @click="onDecline(item)">拒绝</button>
    </div>
  </div>
</template>

<script setup lang="ts">
// 斗地主的邀请卡片。
//
// 两条到达路径都要有：
//   - 实时推送 ddz_invite（用户在别的页面时也能立刻弹出来）；
//   - 每 20 秒拉一次 pending（推送只在全局 WS 连着时有效，而牌桌页走的是
//     裸路由，那条连接不一定在）。
// 接受之后直接跳牌桌页：服务端已经把座位占好了，WS 连上去就是坐在那儿。
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import {
  acceptDdzInvite,
  declineDdzInvite,
  listPendingDdzInvites,
  type DdzPendingInvite,
} from '@/api/ddz'
import { onFrame, onReconnect } from '@/utils/ws'
import { getToken } from '@/utils/auth'

// Tracked 是带本地截止时刻的邀请：协议里的 expires_in 只在到手那一刻准。
type Tracked = DdzPendingInvite & { expires_at: number }

const router = useRouter()
const items = ref<Tracked[]>([])
const busy = ref(false)
let timer: ReturnType<typeof setInterval> | null = null
let clock: ReturnType<typeof setInterval> | null = null
const now = ref(Date.now())

// upsert 收一条邀请，重复的不再插一遍（推送与轮询可能同时到）。
function upsert(invite: DdzPendingInvite) {
  const exists = items.value.some((item) => item.invite_id === invite.invite_id)
  if (exists) {
    return
  }
  items.value = [...items.value, { ...invite, expires_at: Date.now() + invite.expires_in * 1000 }]
}

// drop 把一条从列表里摘掉。
function drop(inviteId: string) {
  items.value = items.value.filter((item) => item.invite_id !== inviteId)
}

// refresh 拉一次待接受邀请。已经过期的顺手清掉。
async function refresh() {
  // 没登录就别拉：这一发只会拿到 401，而拦截器对游客的 401 会弹一句
  // 「请先登录」。登录页上这句话每 20 秒冒出来一次，像在催人。
  if (!getToken()) {
    items.value = []
    return
  }
  try {
    const list = await listPendingDdzInvites()
    const alive: Tracked[] = []
    for (const invite of list) {
      const known = items.value.find((item) => item.invite_id === invite.invite_id)
      if (known) {
        alive.push(known)
        continue
      }
      alive.push({ ...invite, expires_at: Date.now() + invite.expires_in * 1000 })
    }
    items.value = alive
  } catch {
    // 拉不到就保持现状：卡片自己会按时失效，不需要额外报错。
  }
}

function initial(name: string): string {
  return (name || '?').slice(0, 1)
}

// left 返回还剩几秒，用来渲染倒计时。
function left(item: Tracked): number {
  return Math.max(0, Math.ceil((item.expires_at - now.value) / 1000))
}

async function onAccept(item: Tracked) {
  if (busy.value) {
    return
  }
  busy.value = true
  try {
    const result = await acceptDdzInvite(item.invite_id)
    drop(item.invite_id)
    void router.push({ path: '/ddz/table/' + result.table_id, query: { code: result.code } })
  } catch {
    // 「人满 / 已失效」的说明由拦截器弹；这张卡片也不再有用。
    drop(item.invite_id)
  } finally {
    busy.value = false
  }
}

async function onDecline(item: Tracked) {
  drop(item.invite_id)
  try {
    await declineDdzInvite(item.invite_id)
  } catch {
    // 拒绝失败无所谓：邀请会自然过期。
  }
}

let offFrame: (() => void) | null = null
let offCancel: (() => void) | null = null
let offReconnect: (() => void) | null = null

onMounted(() => {
  void refresh()

  // 回调拿到的是帧里的 data 本身（见 utils/ws.ts 的 FrameHandler）。
  offFrame = onFrame('ddz_invite', (data) => {
    upsert(data as DdzPendingInvite)
  })
  // 别人撤回之后把自己的卡片收掉，别让它挂到超时。
  offCancel = onFrame('ddz_invite_cancelled', (data) => {
    const payload = data as { invite_id?: string }
    if (payload.invite_id) {
      drop(payload.invite_id)
    }
  })
  offReconnect = onReconnect(() => {
    void refresh()
  })

  timer = setInterval(() => {
    void refresh()
  }, 20000)

  // 倒计时每秒刷一次；过期的直接摘掉。
  clock = setInterval(() => {
    now.value = Date.now()
    const alive = items.value.filter((item) => item.expires_at > now.value)
    if (alive.length !== items.value.length) {
      items.value = alive
    }
  }, 1000)
})

onBeforeUnmount(() => {
  offFrame?.()
  offCancel?.()
  offReconnect?.()
  if (timer) {
    clearInterval(timer)
    timer = null
  }
  if (clock) {
    clearInterval(clock)
    clock = null
  }
})
</script>

<style scoped>
.dit {
  position: fixed;
  left: 12px;
  bottom: 12px;
  z-index: 60;
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-width: min(360px, calc(100vw - 24px));
}

.dit__card {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  border: 1px solid rgba(255, 214, 143, 0.4);
  border-radius: 12px;
  background: linear-gradient(180deg, #0d4032 0%, #082a21 100%);
  box-shadow: 0 10px 26px rgba(0, 0, 0, 0.35);
  color: #f4f1e6;
}

.dit__avatar {
  width: 34px;
  height: 34px;
  flex: none;
  border-radius: 50%;
  object-fit: cover;
  background: rgba(255, 255, 255, 0.14);
}

.dit__avatar--text {
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 15px;
  font-weight: 600;
}

.dit__text {
  flex: 1;
  min-width: 0;
}

.dit__name {
  overflow: hidden;
  font-size: 14px;
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dit__meta {
  margin-top: 2px;
  color: rgba(244, 241, 230, 0.6);
  font-size: 12px;
}

.dit__btn {
  flex: none;
  padding: 6px 12px;
  border: 1px solid rgba(255, 255, 255, 0.2);
  border-radius: 999px;
  background: transparent;
  color: rgba(244, 241, 230, 0.85);
  font-size: 13px;
  cursor: pointer;
}

.dit__btn--go {
  border-color: #ffd67a;
  background: #ffd67a;
  color: #4a2d00;
  font-weight: 600;
}

.dit__btn:disabled {
  opacity: 0.7;
  cursor: default;
}
</style>
