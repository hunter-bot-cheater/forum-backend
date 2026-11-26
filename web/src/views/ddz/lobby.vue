<template>
  <div class="dl">
    <header class="dl__head">
      <h1 class="dl__title">斗地主</h1>
      <div class="dl__tools">
        <button class="dl__tool" type="button" @click="toggleJoin">
          {{ joinOpen ? '收起' : '输入房号' }}
        </button>
      </div>
    </header>

    <!-- 输房号是「偶尔用一次」的入口，收进按钮后面：常驻一行输入框
         会一直占着页面最显眼的位置，而大部分人是从在线名单里点人。
         与台球大厅同一套做法。 -->
    <form v-if="joinOpen" class="dl__join" @submit.prevent="onJoin">
      <input
        v-model="codeInput"
        class="dl__join-input"
        type="text"
        inputmode="numeric"
        autocomplete="off"
        maxlength="6"
        placeholder="六位房号"
        @input="onCodeInput"
      />
      <button class="dl__join-btn" type="submit" :disabled="busy || codeInput.length !== 6">
        {{ busy ? '进入中…' : '进入' }}
      </button>
    </form>

    <div class="dl__grid">
      <section class="dl__card fs-card">
        <h2 class="dl__card-title">开一桌</h2>

        <!-- 人数：两块并排。2 人在前、3 人在后——先坐下两个人是最常见的开局，
             第三个人随时会被补成机器人。 -->
        <div class="dl__seats">
          <button
            v-for="option in SEAT_OPTIONS"
            :key="option.seats"
            class="dl__seat"
            :class="{ 'is-active': seats === option.seats }"
            type="button"
            @click="seats = option.seats"
          >
            <span class="dl__seat-name">{{ option.title }}</span>
            <span class="dl__seat-desc">{{ option.desc }}</span>
          </button>
        </div>

        <button class="dl__primary" type="button" :disabled="busy" @click="onCreate">
          {{ busy ? '开桌中…' : '开一桌' }}
        </button>
      </section>

      <section class="dl__card fs-card">
        <div class="dl__row-head">
          <h2 class="dl__card-title">在线的玩家</h2>
          <span class="dl__count">{{ online.length }} 人</span>
        </div>

        <p v-if="onlineError" class="dl__empty">{{ onlineError }}</p>
        <p v-else-if="online.length === 0" class="dl__empty">现在没有别人在线。</p>
        <ul v-else class="dl__list">
          <li v-for="user in online" :key="user.user_id" class="dl__row">
            <img v-if="user.avatar" class="dl__avatar" :src="user.avatar" alt="" />
            <span v-else class="dl__avatar dl__avatar--text">{{ initial(user.nickname) }}</span>
            <span class="dl__row-name">{{ user.nickname || '玩家 ' + user.user_id }}</span>
            <button class="dl__pill" type="button" :disabled="inviting !== 0" @click="onInvite(user)">
              {{ inviting === user.user_id ? '邀请中…' : '邀请' }}
            </button>
          </li>
        </ul>
      </section>
    </div>

    <!-- 正在打的桌：坐不进去也能进去看，牌是盖着的。 -->
    <section class="dl__card fs-card dl__live">
      <div class="dl__row-head">
        <h2 class="dl__card-title">正在打的桌</h2>
        <span class="dl__count">{{ live.length }} 桌</span>
      </div>

      <p v-if="live.length === 0" class="dl__empty">现在没有进行中的牌局。</p>
      <ul v-else class="dl__list">
        <li v-for="table in live" :key="table.table_id" class="dl__row">
          <span class="dl__live-code">{{ table.code }}</span>
          <span class="dl__live-phase">{{ phaseText(table.phase) }}</span>
          <span class="dl__live-seats">{{ table.occupied }}/{{ table.capacity }}</span>
          <!-- 围观数只在有人看的时候出现：0 是一个没用的信息。 -->
          <span v-if="table.watchers > 0" class="dl__live-watch">{{ table.watchers }} 人围观</span>
          <button class="dl__pill" type="button" @click="watch(table)">观战</button>
        </li>
      </ul>
    </section>
  </div>
</template>

<script setup lang="ts">
// 斗地主大厅：只有一个任务——把人送到牌桌边。
//
// 三块内容：开一桌、在线的玩家（点一下就把自己这张桌推给他）、
// 正在打的桌（点观战进去看）。与台球大厅是同一套结构，
// 区别只是斗地主要凑三个人，所以邀请比「报房号」更常用。
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  createDdzInvite,
  createDdzTable,
  joinDdzTable,
  listDdzLive,
  listDdzOnline,
  type DdzLiveTable,
  type DdzOnlineUser,
} from '@/api/ddz'

const route = useRoute()
const router = useRouter()

// 两个选项对应后端的 2/3 人房。2 人房开局会补一个机器人，
// 所以文案要说清楚，不然坐进来的人会以为自己掉进了一个 bug。
const SEAT_OPTIONS = [
  { seats: 2, title: '2 人', desc: '补一个机器人' },
  { seats: 3, title: '3 人', desc: '标准局' },
]

const seats = ref(3)
const codeInput = ref('')
const joinOpen = ref(false)
const busy = ref(false)

// 在线名单与正在打的桌。两块都靠轮询：大厅没有 WS 连接，
// 为它们单独建一条连接不划算，而 8 秒一次、失败静默的请求足够了。
const online = ref<DdzOnlineUser[]>([])
const live = ref<DdzLiveTable[]>([])
const onlineError = ref('')
const inviting = ref(0)
let pollTimer: ReturnType<typeof setInterval> | null = null

// myTable 是「我这一屏开好的桌」。邀请要用它的编号；
// 没有的话点邀请会先开一张（见 onInvite），所以这里只记最近开的那张。
const myTable = ref<{ id: number; code: string } | null>(null)

// 分享链接里的房号。/ddz/join/123456 落在这个组件上，挂载时自动进桌。
const linkCode = computed(() => {
  const value = route.params.code
  if (typeof value === 'string') {
    return value
  }
  return ''
})

// toggleJoin 展开/收起输房号。收起时清掉没输完的数字，
// 免得下次展开还挂着一个半截房号。
function toggleJoin() {
  joinOpen.value = !joinOpen.value
  if (!joinOpen.value) {
    codeInput.value = ''
  }
}

// onCodeInput 只留数字：房号是六位数字，让人打出字母再报错没有意义。
function onCodeInput() {
  codeInput.value = codeInput.value.replace(/\D/g, '').slice(0, 6)
}

// goTable 把 table_id 与房号一起带过去。
// 房号只用于页面顶栏显示与「复制邀请」：服务端认的是 table_id。
function goTable(tableId: number, code: string) {
  void router.push({ path: '/ddz/table/' + tableId, query: { code } })
}

async function onCreate() {
  if (busy.value) {
    return
  }
  busy.value = true
  try {
    const table = await createDdzTable(seats.value)
    myTable.value = { id: table.table_id, code: table.code }
    goTable(table.table_id, table.code)
  } catch {
    // 失败的提示由请求拦截器统一弹，这里只需要把按钮恢复。
  } finally {
    busy.value = false
  }
}

async function onJoin() {
  if (busy.value || codeInput.value.length !== 6) {
    return
  }
  busy.value = true
  try {
    const table = await joinDdzTable(codeInput.value)
    goTable(table.table_id, table.code)
  } catch {
    // 房号不对 / 桌子散了，服务端给的中文说明已经弹出来了。
  } finally {
    busy.value = false
  }
}

// initial 取昵称首字符做头像占位。
function initial(name: string): string {
  return (name || '?').slice(0, 1)
}

// phaseText 把阶段翻成人话。
function phaseText(phase: DdzLiveTable['phase']): string {
  if (phase === 'bidding') {
    return '叫地主'
  }
  if (phase === 'playing') {
    return '出牌中'
  }
  if (phase === 'settled') {
    return '结算中'
  }
  return '等人'
}

// refreshOnline 拉在线名单。失败时给一行内联说明，不再弹全局红条：
// 大厅是轮询，一次网络抖动不该把屏幕刷满。
async function refreshOnline() {
  try {
    online.value = await listDdzOnline()
    onlineError.value = ''
  } catch {
    onlineError.value = '在线名单暂时拉不到，稍后自动重试。'
  }
}

// refreshLive 拉正在打的桌。失败就沿用上一份，下一次轮询再补。
async function refreshLive() {
  try {
    live.value = await listDdzLive()
  } catch {
    // 列表只是入口，拉不到不影响开桌与进桌。
  }
}

function refreshAll() {
  void refreshOnline()
  void refreshLive()
}

// onInvite 邀请一个在线的人。
//
// 邀请必须指向一张具体的桌，所以还没开桌时先开一张，开完直接跳过去等人。
// 这次开桌用的是当前选的人数。
async function onInvite(user: DdzOnlineUser) {
  if (inviting.value !== 0) {
    return
  }
  inviting.value = user.user_id
  try {
    let target = myTable.value
    if (!target) {
      const table = await createDdzTable(seats.value)
      target = { id: table.table_id, code: table.code }
      myTable.value = target
    }
    await createDdzInvite(user.user_id, target.id)
    goTable(target.id, target.code)
  } catch {
    // 失败的说明由请求拦截器弹（对方不在线、你已有一条待接受邀请等）。
  } finally {
    inviting.value = 0
  }
}

// watch 进一桌观战：直接用 table_id 跳过去，坐不上就自动观战。
function watch(table: DdzLiveTable) {
  goTable(table.table_id, table.code)
}

onMounted(() => {
  refreshAll()
  // 8 秒一次：比台球的 3 秒慢，因为大厅列表只是入口，
  // 真正要即时的是牌桌里的状态（那条走 WS）。
  pollTimer = setInterval(refreshAll, 8000)

  if (linkCode.value) {
    codeInput.value = linkCode.value
    joinOpen.value = true
    void onJoin()
  }
})

onBeforeUnmount(() => {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
})
</script>

<style scoped>
.dl {
  max-width: var(--fs-content-max);
  margin: 0 auto;
}

.dl__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 14px;
}

.dl__title {
  color: var(--fs-text-1);
  font-size: 20px;
  font-weight: 700;
  letter-spacing: 0.01em;
}

.dl__tools {
  display: flex;
  align-items: center;
  gap: 8px;
}

.dl__tool {
  padding: 7px 14px;
  border: 1px solid var(--fs-line);
  border-radius: 999px;
  background: var(--fs-surface);
  color: var(--fs-text-2);
  font-size: 13px;
  cursor: pointer;
}

.dl__tool:hover {
  border-color: var(--fs-primary);
  color: var(--fs-primary);
}

.dl__join {
  display: flex;
  gap: 8px;
  margin-bottom: 14px;
}

.dl__join-input {
  flex: 1;
  min-width: 0;
  padding: 9px 12px;
  border: 1px solid var(--fs-line);
  border-radius: var(--fs-radius);
  color: var(--fs-text-1);
  font-size: 16px;
  letter-spacing: 0.28em;
  outline: none;
}

.dl__join-input:focus {
  border-color: var(--fs-primary);
}

.dl__join-btn {
  flex: none;
  padding: 9px 20px;
  border: 1px solid var(--fs-line);
  border-radius: var(--fs-radius);
  background: var(--fs-surface);
  color: var(--fs-text-1);
  font-size: 14px;
  cursor: pointer;
}

.dl__join-btn:hover:not(:disabled) {
  border-color: var(--fs-primary);
  color: var(--fs-primary);
}

.dl__join-btn:disabled {
  color: var(--fs-text-3);
  cursor: not-allowed;
}

.dl__grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 16px;
  align-items: start;
}

.dl__card {
  padding: 16px 18px 18px;
}

.dl__live {
  margin-top: 16px;
}

.dl__card-title {
  color: var(--fs-text-1);
  font-size: 15px;
  font-weight: 600;
}

.dl__row-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 10px;
}

.dl__count {
  color: var(--fs-text-3);
  font-size: 12px;
}

/* 人数选择：两块等宽按钮，选中的一块用主色描边 + 浅底。 */
.dl__seats {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  margin: 14px 0 16px;
}

.dl__seat {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 10px 12px;
  border: 1px solid var(--fs-line);
  border-radius: var(--fs-radius);
  background: var(--fs-surface);
  color: var(--fs-text-2);
  text-align: left;
  cursor: pointer;
  transition:
    border-color 0.14s ease,
    background 0.14s ease;
}

.dl__seat:hover {
  border-color: #b9d3ff;
}

.dl__seat.is-active {
  border-color: var(--fs-primary);
  background: var(--fs-primary-weak);
}

.dl__seat-name {
  color: var(--fs-text-1);
  font-size: 14px;
  font-weight: 600;
}

.dl__seat.is-active .dl__seat-name {
  color: var(--fs-primary);
}

.dl__seat-desc {
  color: var(--fs-text-3);
  font-size: 12px;
}

.dl__primary {
  width: 100%;
  padding: 10px 16px;
  border: none;
  border-radius: var(--fs-radius);
  background: var(--fs-primary);
  color: #fff;
  font-size: 14px;
  font-weight: 600;
  cursor: pointer;
}

.dl__primary:hover:not(:disabled) {
  background: var(--fs-primary-hover);
}

.dl__primary:disabled {
  background: #c9d8ee;
  cursor: not-allowed;
}

/* 名单：一行一个人，右侧一颗「邀请 / 观战」。
   最多八行就滚动，大厅不该被一张名单拉到页面底部。 */
.dl__list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-top: 12px;
  max-height: 260px;
  overflow-y: auto;
  list-style: none;
}

.dl__row {
  display: flex;
  flex: none;
  align-items: center;
  gap: 10px;
  padding: 7px 10px;
  border: 1px solid var(--fs-line);
  border-radius: var(--fs-radius);
  background: var(--fs-surface);
}

.dl__avatar {
  width: 30px;
  height: 30px;
  flex: none;
  border-radius: 50%;
  object-fit: cover;
  background: var(--fs-primary-weak);
}

.dl__avatar--text {
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--fs-primary);
  font-size: 14px;
  font-weight: 600;
}

.dl__row-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  color: var(--fs-text-1);
  font-size: 14px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dl__pill {
  flex: none;
  padding: 5px 14px;
  border: 1px solid var(--fs-primary);
  border-radius: 999px;
  background: var(--fs-primary-weak);
  color: var(--fs-primary);
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}

.dl__pill:disabled {
  border-color: var(--fs-line);
  background: var(--fs-surface);
  color: var(--fs-text-3);
  cursor: not-allowed;
}

.dl__empty {
  padding: 14px 2px;
  color: var(--fs-text-3);
  font-size: 13px;
}

.dl__live-code {
  flex: none;
  color: var(--fs-text-1);
  font-size: 14px;
  font-weight: 600;
  letter-spacing: 0.04em;
}

.dl__live-phase {
  flex: none;
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--fs-primary-weak);
  color: var(--fs-primary);
  font-size: 12px;
}

.dl__live-seats {
  color: var(--fs-text-2);
  font-size: 12px;
}

.dl__live-watch {
  flex: 1;
  color: var(--fs-text-3);
  font-size: 12px;
}

/* 没有围观人数时，「观战」要自己贴到右端：
   那一行少了 flex:1 的旁观数，按钮会紧跟在座位数后面，右边空一大块。 */
.dl__live .dl__pill {
  margin-left: auto;
}

/* 窄屏：两块卡片上下排，人数按钮保持两列。 */
@media (max-width: 720px) {
  .dl__grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
