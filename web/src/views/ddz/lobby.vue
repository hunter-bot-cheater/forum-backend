<template>
  <div class="dl">
    <header class="dl__head">
      <h1 class="dl__title">斗地主对战</h1>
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
      <button class="dl__join-btn" type="submit" :disabled="joining || codeInput.length !== 6">
        {{ joining ? '进入中…' : '进入' }}
      </button>
    </form>

    <!-- 等待对方接受邀请。位置与台球大厅一致（输房号之下、牌桌卡之上）：
         发出邀请后最想知道的是「他到底看没看到」，而牌桌卡一直在那儿，
         早两秒晚两秒没关系。 -->
    <section v-if="outgoing" class="dl__waiting">
      <span class="dl__waiting-label">已邀请 {{ outgoing.name }}，等对方接受</span>
      <div class="dl__waiting-side">
        <span class="dl__waiting-tip">{{ waitLeft }} 秒后失效</span>
        <button class="dl__cancel" type="button" @click="onCancelInvite">取消邀请</button>
      </div>
    </section>

    <!-- 两栏骨架与台球大厅一致：自己的牌桌在左，在线名单在右。
         换页时标题、按钮、卡片的位置都不动，只是内容换了一套。 -->
    <div class="dl__body">
      <div class="dl__main">
        <section class="dl__room">
          <!-- 标题右边直接挂人数标签：它既表示「开几人的房」，进桌之后也是
               切换人数的入口。没有桌的时候下面照样是同一张座位图（全是空位），
               不再单独占一块「开一桌」的版面。 -->
          <div class="dl__room-head">
            <div class="dl__room-left">
              <h2 class="dl__room-title">我的牌桌</h2>
              <div class="dl__modes" role="group" aria-label="几人房">
                <button
                  v-for="option in SEAT_OPTIONS"
                  :key="option.seats"
                  class="dl__mode"
                  :class="{ 'is-active': currentSeats === option.seats }"
                  type="button"
                  :disabled="!canPickSeats(option.seats)"
                  :title="seatTitle(option.seats)"
                  @click="onPickSeats(option.seats)"
                >
                  {{ option.title }}
                </button>
              </div>
            </div>
            <div v-if="table" class="dl__code">
              <span class="dl__code-label">房号</span>
              <span class="dl__code-value">{{ table.code }}</span>
              <button class="dl__copy" type="button" @click="copyCode">
                {{ copiedCode ? '已复制' : '复制' }}
              </button>
            </div>
          </div>

          <!-- 分享条只在有桌、且还坐得下人时出现，
               人满了点开只会得到一句「人满」，等于发了一条坏链接。 -->
          <button v-if="table && hasEmptySeat" class="dl__share" type="button" @click="onShare">
            <span class="dl__share-mark" aria-hidden="true">♠</span>
            <span class="dl__share-text">
              <strong>把这张牌桌发给朋友</strong>
              <span>发到群里，谁先点开谁上桌</span>
            </span>
            <span class="dl__share-go">{{ mobileClient ? '发链接' : '复制链接' }}</span>
          </button>

          <!-- 座位图两种状态共用：有桌画真实座位，没桌按选中人数画一排空位。
               没有桌时也画座位，是为了让「开一桌」看起来是在开这张桌子，
               而不是跳到一个另外的界面。 -->
          <div class="dl__seats">
            <article
              v-for="slot in seatTiles"
              :key="slot.seat"
              class="dl__seat"
              :class="{ 'is-empty': !slot.taken, 'is-ready': slot.ready, 'is-me': slot.me }"
            >
              <div class="dl__seat-tag">{{ slot.tag }}</div>
              <el-avatar
                v-if="slot.taken"
                :size="52"
                :style="{ backgroundColor: avatarColor(slot.name) }"
              >
                {{ slot.initial }}
              </el-avatar>
              <div v-else class="dl__seat-ghost">+</div>
              <!-- 空位卡只留上方「空位」标签和虚线加号，和台球的空位卡一致：
                   再补一行「空位」是同一句话说两遍，字还压在加号下面。 -->
              <template v-if="slot.taken">
                <span class="dl__seat-name">{{ slot.name }}</span>
                <span class="dl__seat-state">{{ slot.state }}</span>
              </template>
            </article>
          </div>

          <div class="dl__actions">
            <button v-if="table" class="dl__primary" type="button" @click="enterTable">
              进入牌桌
            </button>
            <button v-else class="dl__primary" type="button" :disabled="creating" @click="onCreate">
              {{ creating ? '开桌中…' : '开一桌' }}
            </button>
            <template v-if="table">
              <button class="dl__second" type="button" @click="inviteOpen = true">邀请</button>
              <button class="dl__second" type="button" :disabled="leaving" @click="onLeave">
                {{ leaving ? '退出中…' : '退出' }}
              </button>
            </template>
          </div>
        </section>

        <!-- 正在进行的对局。没有人在打时整块不出现：
             一块永远空着的「现在没有对局」比不显示更占地方。 -->
        <section v-if="live.length > 0" class="dl__live">
          <div class="dl__panel-head">
            <h2 class="dl__panel-title">正在进行的对局</h2>
            <span class="dl__panel-count">{{ live.length }} 桌</span>
          </div>

          <ul class="dl__list">
            <li v-for="item in live" :key="item.table_id" class="dl__row">
              <div class="dl__who">
                <span class="dl__name">{{ namesOf(item) }}</span>
                <span class="dl__handle">{{ detailOf(item) }}</span>
              </div>
              <!-- 自己正在打的那一桌不能给「观战」：观战连接会以观众身份接进去，
                   反而把自己的对局连接顶掉。 -->
              <button v-if="isMine(item)" class="dl__watch" type="button" @click="enterTable">
                回到牌桌
              </button>
              <button v-else class="dl__watch" type="button" @click="watch(item)">观战</button>
            </li>
          </ul>
        </section>
      </div>

      <!-- 在线名单竖在右边并单独滚动：人多的时候页面不该被这张名单拉着一起变长。 -->
      <aside class="dl__side">
        <div class="dl__panel-head">
          <h2 class="dl__panel-title">在线</h2>
          <span v-if="online.length > 0" class="dl__panel-count">{{ online.length }}</span>
        </div>

        <div class="dl__side-body">
          <p v-if="onlineError" class="dl__empty">{{ onlineError }}</p>
          <p v-else-if="online.length === 0" class="dl__empty">暂无其他人在线</p>

          <ul v-else class="dl__list">
            <li v-for="person in online" :key="person.user_id" class="dl__row">
              <el-avatar
                :size="36"
                :src="person.avatar || undefined"
                :style="{ backgroundColor: avatarColor(person.nickname) }"
              >
                {{ initials(person.nickname) }}
              </el-avatar>
              <span class="dl__name">{{ person.nickname || '有人' }}</span>
              <!-- 已经邀请过的人按钮变「已发送」并禁用，与台球大厅一致：
                   这条邀请在服务端挂一分钟，连点只会拿到 409 和一句看不懂的说明。 -->
              <button
                class="dl__invite"
                type="button"
                :disabled="inviting === person.user_id || sentIds.includes(person.user_id)"
                @click="onInvite(person)"
              >
                {{
                  sentIds.includes(person.user_id)
                    ? '已发送'
                    : inviting === person.user_id
                      ? '发送中…'
                      : '邀请'
                }}
              </button>
            </li>
          </ul>
        </div>
      </aside>
    </div>

    <!-- 邀请面板：与牌桌里的是同一个组件，弹在大厅上顺手把人叫齐再进去。 -->
    <DdzInviteSheet
      v-if="inviteOpen && table"
      :table-id="table.table_id"
      :code="table.code"
      @close="inviteOpen = false"
    />
  </div>
</template>

<script setup lang="ts">
// 斗地主大厅，结构与台球大厅逐块对齐：标题条、可折叠的输房号、
// 「我的牌桌」卡 + 在线名单两栏、下面一张「正在进行的对局」。
//
// 大厅不连 WS：牌桌里的推流只有坐下打牌时才需要，为了一张卡开一条连接
// 不划算。这里靠两个轮询——自己的桌 3 秒一次（要看见谁进来了），
// 在线与对局列表 8 秒一次（只是入口，慢一点没关系）。
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import DdzInviteSheet from '@/components/ddz/DdzInviteSheet.vue'
import {
  cancelDdzInvite,
  createDdzInvite,
  createDdzTable,
  getMyDdzTable,
  joinDdzTable,
  leaveDdzTable,
  listDdzLive,
  listDdzOnline,
  setDdzTableCapacity,
  type DdzLiveTable,
  type DdzMyTable,
  type DdzOnlineUser,
} from '@/api/ddz'
import { avatarColor } from '@/utils/avatar'
import { initials } from '@/utils/format'
import { seatTilesOf, type DdzSeatTile } from '@/game/ddz/seats'

const route = useRoute()
const router = useRouter()

// 人数选项。2 人是单挑（一副牌各 17 张、底牌 3 张、余 17 张作废），
// 3 人是标准局，4 人是两副牌的四人局。
const SEAT_OPTIONS = [
  { seats: 2, title: '2 人' },
  { seats: 3, title: '3 人' },
  { seats: 4, title: '4 人' },
]

// 轮询节奏：自己的桌要快，因为它会决定卡上画「开一桌」还是座位图。
const ROOM_POLL_MS = 3000
const LIST_POLL_MS = 8000

const seats = ref(3)
const codeInput = ref('')
const joinOpen = ref(false)

const creating = ref(false)
const joining = ref(false)
const leaving = ref(false)
const switching = ref(false)
const copiedCode = ref(false)
const inviteOpen = ref(false)

// table 是「我此刻坐着的那张桌」。null 表示没坐，卡片显示「开一桌」。
const table = ref<DdzMyTable | null>(null)
const online = ref<DdzOnlineUser[]>([])
const live = ref<DdzLiveTable[]>([])
const onlineError = ref('')

// currentSeats 是标签上高亮的那个人数。
// 有桌时是房间容量，没桌时是本地选择。
const currentSeats = computed(() => {
  const current = table.value
  if (current) {
    return current.capacity
  }
  return seats.value
})

// occupied 是现在坐着几个人（含机器人）。人数不能改到比它更小：
// 已经有 3 个人在等，就没法把房间改成 2 人房。
const occupied = computed(() => {
  const current = table.value
  if (!current) {
    return 0
  }
  let count = 0
  for (const player of current.players) {
    if (player.user_id > 0 || player.bot) {
      count += 1
    }
  }
  return count
})

// canPickSeats 决定这一颗人数标签能不能点：
// 没桌时随便选；有桌时得是房主，并且目标人数不能小于在座人数。
function canPickSeats(target: number) {
  if (target < occupied.value) {
    return false
  }
  const current = table.value
  if (!current) {
    return true
  }
  return current.host === true
}

// seatTitle 是标签上的悬停说明。点不动的时候必须说清为什么，
// 否则玩家只会觉得界面坏了。
function seatTitle(target: number) {
  if (target < occupied.value) {
    return '在座 ' + occupied.value + ' 人，不能再少'
  }
  const current = table.value
  if (current && !current.host) {
    return '只有房主能改人数'
  }
  return '改成 ' + target + ' 人房'
}

// onPickSeats 点人数标签：没桌就是改本地选择，有桌就是真的改房间容量。
async function onPickSeats(target: number) {
  const current = table.value
  if (!current) {
    seats.value = target
    return
  }
  if (target === current.capacity) {
    return
  }
  switching.value = true
  try {
    await setDdzTableCapacity(current.table_id, target)
    // 改完立刻拉一次：不等 3 秒那一轮，否则标签会「点了没反应」一下。
    await refreshTable()
  } catch {
    // 服务端拒掉的情况（不是房主、在座的人比目标人数多）由请求拦截器统一弹说明，
    // 这里只需要把按钮恢复。
  } finally {
    switching.value = false
  }
}

// inviting 是正在发邀请的那个人；sentIds 是本页已经邀请过的人。
const inviting = ref(0)
const sentIds = ref<number[]>([])

// outgoing 是我发出、还在等对方回应的那条邀请。
//
// 名单里那一行只能说「已发送」：它既说不出对方看没看到，也不能撤回。
// 台球大厅为这件事在页面上单开了一条等待条，这里照做，位置也一样。
interface DdzOutgoing {
  inviteId: string
  userID: number
  name: string
  expiresAt: number
}

const outgoing = ref<DdzOutgoing | null>(null)
// waitLeft 是等待条上的剩余秒数，按本地截止时刻每秒重算。
const waitLeft = ref(0)

// 服务端的一条邀请只活 60 秒。本页的「已发送」也要跟着到期：
// 对方拒绝、或者邀请过期之后，这一行否则永远点不动，只能刷新页面。
const INVITE_TTL_MS = 60 * 1000
const sentTimers = new Map<number, ReturnType<typeof setTimeout>>()

let roomTimer: ReturnType<typeof setInterval> | null = null
let listTimer: ReturnType<typeof setInterval> | null = null
let copyTimer: ReturnType<typeof setTimeout> | null = null
let waitTimer: ReturnType<typeof setInterval> | null = null

// shareCode 是分享链接 /ddz/join/123456 里的房号。挂载那一刻直接进桌。
const shareCode = computed(() => {
  const value = route.params.code
  if (typeof value === 'string' && /^\d{6}$/.test(value)) {
    return value
  }
  return ''
})

// hasEmptySeat 看还有没有空位。有桌时按座位图算：空位是服务端给的零值座位。
const hasEmptySeat = computed(() => seatTiles.value.some((slot) => !slot.taken))

// seatTiles 是座位图上的一格。推导规则见 game/ddz/seats.ts：
// 标签、昵称、状态三段文字全部由 my-table 快照算出来，空位只留标签。
//
// 没有桌的时候也要画一排空位：这样「开一桌」看起来是在开这张桌子，
// 与有桌时是同一张卡，不会突然换一整套版面。
const seatTiles = computed(() => {
  const current = table.value
  if (current) {
    return seatTilesOf(current)
  }
  const tiles: DdzSeatTile[] = []
  for (let index = 0; index < seats.value; index += 1) {
    tiles.push({
      seat: index,
      taken: false,
      me: false,
      tag: '空位',
      name: '',
      initial: '',
      ready: false,
      state: '',
    })
  }
  return tiles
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

// goTable 把 table_id 与房号一起带过去。房号只用于牌桌顶栏显示，
// 服务端认的是 table_id。
function goTable(tableId: number, code: string) {
  void router.push({ path: '/ddz/table/' + tableId, query: { code } })
}

// flashCopied 是「已复制」那两秒的回显。按钮要自己复位，
// 否则下一次看房号时会以为它一直卡在已复制。
function flashCopied() {
  copiedCode.value = true
  if (copyTimer) {
    clearTimeout(copyTimer)
  }
  copyTimer = setTimeout(() => {
    copiedCode.value = false
  }, 2000)
}

async function copyCode() {
  const current = table.value
  if (!current) {
    return
  }
  try {
    await navigator.clipboard.writeText(current.code)
    flashCopied()
  } catch {
    // 没有剪贴板权限（http 页面、部分内嵌浏览器）就念给用户听：
    // 房号本来就写在卡片上，手抄一遍也能用。
    ElMessage.info('房号 ' + current.code + '，手动记一下')
  }
}

// shareLink 是发给别人的那条地址。origin 取当前页面的，不走配置：
// 本地是 5173、线上是域名，两边都能直接点开。
const shareLink = computed(() => {
  if (!table.value) {
    return ''
  }
  return window.location.origin + '/ddz/join/' + table.value.code
})

// shareIntro 是随链接一起发出去的那句话。
//
// 链接本身只有一串房号，落到群里看不出是什么东西；带上「斗地主」和
// 「先到先得」的说明，收链接的人才知道点开是去坐下，也才明白为什么慢一步就进不去。
const SHARE_INTRO = '🃏 我在打斗地主，点开这条链接就能坐进我的牌桌（先到先得）：'

// mobileClient 在挂载时算一次：UA 与触点数不会在会话中途变。
const mobileClient = isMobileClient()

// onShare 把「点开就能坐进来」的链接发出去，规则与台球大厅完全一致。
//
// 手机走系统分享面板（微信、QQ 直接可选），桌面复制到剪贴板后弹一句提示。
// 连说明一起复制：只给一条网址，粘到群里就是一串光秃秃的字符。
async function onShare() {
  const link = shareLink.value
  if (!link) {
    return
  }
  const text = SHARE_INTRO + '\n' + link

  if (mobileClient && typeof navigator.share === 'function') {
    try {
      await navigator.share({ title: '🃏 斗地主邀请', text: SHARE_INTRO, url: link })
      return
    } catch (error) {
      // 用户自己关掉分享面板不算失败，也不该顺手复制一次：
      // 他可能只是不想发出去。其它错误（浏览器不给权限）继续往下走剪贴板。
      if (error instanceof DOMException && error.name === 'AbortError') {
        return
      }
    }
  }

  try {
    await navigator.clipboard.writeText(text)
    ElMessage.success('链接已复制，粘贴给对方就行')
    return
  } catch {
    // clipboard API 要 https + 权限，老版本浏览器和 WebView 里会直接拒绝，
    // 这种时候还有一条老路：临时塞进 textarea 交给 execCommand。
  }
  if (copyByExecCommand(text)) {
    ElMessage.success('链接已复制，粘贴给对方就行')
    return
  }

  // 两条路都不通，就把链接原样摆出来让人手动选中，
  // 比只报一句「复制失败」有用。
  try {
    await ElMessageBox.alert(link, '复制失败，手动选中这条链接发给对方', {
      confirmButtonText: '知道了',
    })
  } catch {
    // 直接关掉弹窗，不是异常。
  }
}

// isMobileClient 判断当前是不是手机 / 平板。桌面上的 navigator.share
// 接的是系统分享，基本走不通，只在触屏设备上试。
function isMobileClient(): boolean {
  const ua = navigator.userAgent
  if (/Android|iPhone|iPad|iPod|HarmonyOS|Mobile/i.test(ua)) {
    return true
  }
  return /Macintosh/.test(ua) && navigator.maxTouchPoints > 1
}

// copyByExecCommand 用老的 execCommand 路径写剪贴板，返回是否成功。
//
// 只在 clipboard API 被拒时兜底：textarea 得先挂进文档、选中，
// copy 才会作用到它身上；透明 + 固定定位是为了不让页面跟着跳一下。
function copyByExecCommand(text: string): boolean {
  const area = document.createElement('textarea')
  area.value = text
  area.setAttribute('readonly', '')
  area.style.position = 'fixed'
  area.style.top = '0'
  area.style.opacity = '0'
  document.body.appendChild(area)
  area.select()
  let ok = false
  try {
    ok = document.execCommand('copy')
  } catch {
    // 浏览器已经没有这个命令了（jsdom、部分新内核），当成失败。
    ok = false
  }
  document.body.removeChild(area)
  return ok
}

async function onCreate() {
  if (creating.value) {
    return
  }
  creating.value = true
  try {
    const created = await createDdzTable(seats.value)
    goTable(created.table_id, created.code)
  } catch {
    // 失败的提示由请求拦截器统一弹，这里只需要把按钮恢复。
  } finally {
    creating.value = false
  }
}

async function onJoin() {
  if (joining.value || codeInput.value.length !== 6) {
    return
  }
  joining.value = true
  try {
    const joined = await joinDdzTable(codeInput.value)
    goTable(joined.table_id, joined.code)
  } catch {
    // 房号不对 / 桌子散了，服务端给的中文说明已经弹出来了。
  } finally {
    joining.value = false
  }
}

// enterTable 回到自己那张桌。
function enterTable() {
  const current = table.value
  if (!current) {
    return
  }
  goTable(current.table_id, current.code)
}

// onLeave 退出牌桌。开局之后退出等于把座位交给机器人，
// 所以先问一句——不打招呼就把一局人交给 AI 是会被骂的。
async function onLeave() {
  const current = table.value
  if (!current || leaving.value) {
    return
  }
  if (current.phase !== 'waiting') {
    try {
      await ElMessageBox.confirm('这一局还没打完，退出后会由机器人替你出牌。', '确定退出？', {
        confirmButtonText: '退出',
        cancelButtonText: '再打一会',
        type: 'warning',
      })
    } catch {
      return
    }
  }
  leaving.value = true
  try {
    await leaveDdzTable(current.table_id)
    table.value = null
    void refreshLists()
  } catch {
    // 桌子早就散了也算退出成功，下一次轮询会把卡片刷回「开一桌」。
  } finally {
    leaving.value = false
  }
}

// onInvite 邀请一个在线的人。邀请必须指向一张具体的桌：
// 还没开桌就先开一张（用的是当前选的人数）。
//
// 开完不跳走：与台球大厅一致，人留在这一页看等待条和座位卡，
// 对方一接受就能从卡上看见他坐进来；想进桌再点「进入牌桌」。
async function onInvite(person: DdzOnlineUser) {
  if (inviting.value !== 0 || sentIds.value.includes(person.user_id)) {
    return
  }
  inviting.value = person.user_id
  try {
    let tableId = 0
    if (table.value) {
      tableId = table.value.table_id
    } else {
      const created = await createDdzTable(seats.value)
      tableId = created.table_id
      // 桌子刚开出来，卡片还画着「开一张牌桌」。先刷新一次，
      // 否则等待条已经出现，下面却还是开桌表单，看着像邀请发到别处去了。
      await refreshTable()
    }

    const invite = await createDdzInvite(person.user_id, tableId)
    rememberInvite(person, invite.invite_id)
  } catch {
    // 对方已经不在线、或者我有一条待接受的邀请，拦截器会给中文说明。
  } finally {
    inviting.value = 0
  }
}

// rememberInvite 记下刚发出的那条邀请：名单里那一行变「已发送」，
// 页面上出现等待条，两者都按服务端的 60 秒有效期自己到期。
//
// 服务端限制一个人同时只有一条待回应的邀请，本地也只留一条：
// 旧的先收掉，否则等待条会一直显示上一个被邀请人。
function rememberInvite(person: DdzOnlineUser, inviteID: string) {
  if (outgoing.value) {
    releaseSent(outgoing.value.userID)
  }
  outgoing.value = {
    inviteId: inviteID,
    userID: person.user_id,
    name: person.nickname || '对方',
    expiresAt: Date.now() + INVITE_TTL_MS,
  }
  waitLeft.value = Math.ceil(INVITE_TTL_MS / 1000)
  markSent(person.user_id)
}

// markSent 把一个人标成「已发送」，并按邀请的有效期自动解禁。
//
// 60 秒后服务端那条邀请已失效（接受/拒绝/过期），这里必须放行，
// 否则对方拒绝之后发起人只能刷新页面才能再邀请一次。
function markSent(userID: number) {
  sentIds.value = [...sentIds.value, userID]
  const timer = setTimeout(() => releaseSent(userID), INVITE_TTL_MS)
  sentTimers.set(userID, timer)
}

// releaseSent 解除一行「已发送」并清掉它的定时器。
function releaseSent(userID: number) {
  sentIds.value = sentIds.value.filter((id) => id !== userID)
  const timer = sentTimers.get(userID)
  if (timer) {
    clearTimeout(timer)
    sentTimers.delete(userID)
  }
}

// tickOutgoing 每秒给等待条续一次倒计时。
//
// 到点就当作对方没回应：本地收起这一条，并按有效期解禁名单里那一行。
// 服务端此时已经把邀请标成 expired，不必再发撤回。
function tickOutgoing() {
  const current = outgoing.value
  if (!current) {
    waitLeft.value = 0
    return
  }
  const left = Math.max(0, Math.ceil((current.expiresAt - Date.now()) / 1000))
  waitLeft.value = left
  if (left === 0) {
    clearOutgoing(current.userID)
  }
}

// clearOutgoing 收起等待条并放行名单里那一行。
//
// userID 用来防串号：旧邀请到期时不能把新发出的那条一起清掉。
function clearOutgoing(userID: number) {
  if (outgoing.value && outgoing.value.userID === userID) {
    outgoing.value = null
    waitLeft.value = 0
  }
  releaseSent(userID)
}

// onCancelInvite 撤回等待中的邀请。
//
// 先清本地再通知服务端：请求慢的时候卡片要立刻有反应，
// 反过来的话用户会以为没点上（与台球大厅同一套顺序）。
// 失败咽掉：最坏情况是服务端那条多活几十秒，本地已经收起来了。
async function onCancelInvite() {
  const current = outgoing.value
  if (!current) {
    return
  }
  clearOutgoing(current.userID)
  try {
    await cancelDdzInvite(current.inviteId)
  } catch {
    // 已被接受、已过期、网络抖动都在这里咽掉。
  }
}

// watch 进一桌观战：直接跳过去，坐不上就自动观战。
function watch(item: DdzLiveTable) {
  goTable(item.table_id, item.code)
}

// isMine 判断列表里这一桌是不是我坐着的。
function isMine(item: DdzLiveTable): boolean {
  return table.value !== null && table.value.table_id === item.table_id
}

// namesOf 把一桌人的昵称拼起来。机器人不参与：
// 「机器人在等」这种话没有信息量，反而会让人以为这桌还缺人。
function namesOf(item: DdzLiveTable): string {
  const names: string[] = []
  for (const player of item.players) {
    if (player.bot || player.user_id === 0) {
      continue
    }
    names.push(player.nickname || '玩家')
  }
  if (names.length === 0) {
    return '一桌人'
  }
  return names.join('、')
}

// detailOf 是列表里的第二行：房号、阶段、人数，有人围观时补一段。
function detailOf(item: DdzLiveTable): string {
  const parts = [
    '房号 ' + item.code,
    phaseText(item.phase),
    item.occupied + '/' + item.capacity + ' 人',
  ]
  if (item.watchers > 0) {
    parts.push(item.watchers + ' 人围观')
  }
  return parts.join(' · ')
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

// refreshTable 拉自己那张桌。失败时沿用上一份：网络抖一下不该把座位图清空。
async function refreshTable() {
  try {
    table.value = await getMyDdzTable()
  } catch {
    // 忽略：下一次轮询再补。
    return
  }

  // 对方接受邀请后，服务端不会给大厅推消息（大厅没有 WS），
  // 但座位卡每 3 秒拉一次：人已经坐在我桌上，等待条就该收掉，
  // 不必等满 60 秒。台球那边是 WS 推送负责这件事。
  const current = outgoing.value
  if (current === null || table.value === null) {
    return
  }
  for (const player of table.value.players) {
    if (player.user_id === current.userID) {
      clearOutgoing(current.userID)
      return
    }
  }
}

// refreshLists 拉在线名单与正在进行的对局。两者都是入口，失败不弹提示。
async function refreshLists() {
  try {
    online.value = await listDdzOnline()
    onlineError.value = ''
  } catch {
    onlineError.value = '在线名单暂时拉不到，稍后自动重试。'
  }
  try {
    live.value = await listDdzLive()
  } catch {
    // 列表只是入口，拉不到不影响开桌与进桌。
  }
}

// refreshOnFocus 在页面重新可见、或窗口重新拿到焦点时立刻刷一次名单。
//
// 在线与对局是 8 秒一轮询。切到另一个窗口用别的号登录，再切回来时
// 看到的还是离开前那份名单，会一直写着「暂无其他人在线」直到下一轮；
// 这两下是用户最想要「已经有人了」的时刻，不能等。
function refreshOnFocus() {
  if (document.visibilityState !== 'visible') {
    return
  }
  void refreshLists()
}

onMounted(() => {
  void refreshTable()
  void refreshLists()
  roomTimer = setInterval(() => void refreshTable(), ROOM_POLL_MS)
  listTimer = setInterval(() => void refreshLists(), LIST_POLL_MS)
  waitTimer = setInterval(tickOutgoing, 1000)
  document.addEventListener('visibilitychange', refreshOnFocus)
  window.addEventListener('focus', refreshOnFocus)

  // 分享链接落在大厅上：自动填房号并进桌。
  if (shareCode.value) {
    codeInput.value = shareCode.value
    joinOpen.value = true
    void onJoin()
  }
})

onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', refreshOnFocus)
  window.removeEventListener('focus', refreshOnFocus)
  for (const timer of sentTimers.values()) {
    clearTimeout(timer)
  }
  sentTimers.clear()
  if (roomTimer) {
    clearInterval(roomTimer)
    roomTimer = null
  }
  if (listTimer) {
    clearInterval(listTimer)
    listTimer = null
  }
  if (waitTimer) {
    clearInterval(waitTimer)
    waitTimer = null
  }
  if (copyTimer) {
    clearTimeout(copyTimer)
    copyTimer = null
  }
})
</script>

<style scoped>
/* 1000px 与台球大厅的 .pl 完全一致：两个大厅共用一个容器宽度，
   切换「台球 / 斗地主」时返回箭头和标题才会停在原地。
   这里不跟全站的 --fs-content-max（1120px），否则斗地主会比台球宽 120px，
   一换页整块内容横向跳 60px。 */
.dl {
  max-width: 1000px;
  margin: 0 auto;
}

/* 标题条与台球大厅逐字一致：换页时这一行不动，只有下面的卡片换内容。 */
.dl__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
}

.dl__title {
  margin: 0;
  font-size: 22px;
  font-weight: 700;
  color: var(--fs-text-1);
}

.dl__tools {
  display: flex;
  align-items: center;
  gap: 8px;
}

.dl__tool {
  height: 32px;
  padding: 0 14px;
  font-size: 13px;
  line-height: 30px;
  color: var(--fs-text-2);
  text-decoration: none;
  background: var(--fs-surface);
  border: 1px solid var(--fs-line);
  border-radius: var(--fs-radius-sm);
  cursor: pointer;
}

.dl__tool:hover {
  border-color: var(--fs-primary);
  color: var(--fs-primary);
}

/* ── 输房号 ── */

.dl__join {
  display: flex;
  gap: 10px;
  margin-bottom: 16px;
}

.dl__join-input {
  flex: 1;
  height: 40px;
  padding: 0 12px;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 16px;
  letter-spacing: 3px;
  color: var(--fs-text-1);
  background: var(--fs-surface);
  border: 1px solid var(--fs-line);
  border-radius: var(--fs-radius-sm);
}

.dl__join-input:focus {
  border-color: var(--fs-primary);
  outline: none;
}

.dl__join-btn {
  flex: none;
  height: 40px;
  padding: 0 20px;
  font-size: 14px;
  font-weight: 600;
  color: var(--fs-primary);
  background: var(--fs-primary-weak);
  border: none;
  border-radius: var(--fs-radius-sm);
  cursor: pointer;
}

.dl__join-btn:disabled {
  color: var(--fs-text-3);
  background: var(--fs-surface-hover);
  cursor: default;
}

/* ── 两栏骨架 ── */

.dl__body {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 264px;
  gap: 16px;
  align-items: start;
}

.dl__main {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
}

.dl__side {
  position: sticky;
  top: 16px;
  display: flex;
  flex-direction: column;
  max-height: calc(100vh - 32px);
  padding: 4px 14px 6px;
  background: var(--fs-surface);
  border: 1px solid var(--fs-line);
  border-radius: var(--fs-radius);
}

.dl__side-body {
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
}

/* ── 我的牌桌 ── */

.dl__room {
  padding: 16px;
  background: var(--fs-surface);
  border: 1px solid var(--fs-line);
  border-radius: var(--fs-radius);
}

.dl__room-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 14px;
}

/* 标题与人数标签同在一行：标签跟着标题走，
   不再是有桌就消失、没桌才出现。 */
.dl__room-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.dl__room-title {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--fs-text-1);
  white-space: nowrap;
}

.dl__code {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 6px;
}

.dl__code-label {
  font-size: 12px;
  color: var(--fs-text-3);
}

/* 房号要能被念出来：等宽字体 + 字距，0 与 6、1 与 7 才分得清。 */
.dl__code-value {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 20px;
  font-weight: 700;
  letter-spacing: 3px;
  color: var(--fs-text-1);
}

.dl__copy {
  padding: 2px 8px;
  font-size: 12px;
  color: var(--fs-text-2);
  background: var(--fs-surface-hover);
  border: none;
  border-radius: var(--fs-radius-sm);
  cursor: pointer;
}

/* 人数标签：三个小胶囊。有桌时禁用，只表示这张桌是几人房——
   这时改人数没有意义，桌子已经开出去了。 */
.dl__modes {
  display: flex;
  gap: 6px;
}

.dl__mode {
  padding: 3px 10px;
  font-size: 12px;
  font-weight: 600;
  color: var(--fs-text-2);
  background: var(--fs-surface-hover);
  border: 1px solid transparent;
  border-radius: 999px;
  cursor: pointer;
  transition:
    border-color 0.16s,
    background-color 0.16s,
    color 0.16s;
}

.dl__mode:hover:not(:disabled) {
  border-color: var(--fs-line);
}

.dl__mode.is-active {
  color: var(--fs-primary);
  background: var(--fs-primary-weak);
  border-color: var(--fs-primary);
}

.dl__mode:disabled {
  cursor: default;
}

/* 没桌时的那句说明：只在需要解释「2 人房会补机器人」时出现。 */
/* ── 等待邀请被接受 ──
   数值与台球大厅的 .pl__waiting 逐项相同：同一个位置、同一块浅色底，
   换游戏时这一条出现/消失都不会让下面的卡片跳位。 */
.dl__waiting {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 16px;
  padding: 14px 16px;
  background: var(--fs-primary-weak);
  border-radius: var(--fs-radius);
}

.dl__waiting-label {
  font-size: 13px;
  color: var(--fs-text-2);
}

.dl__waiting-side {
  display: flex;
  align-items: center;
  gap: 12px;
}

.dl__waiting-tip {
  font-size: 12px;
  color: var(--fs-text-3);
}

.dl__cancel {
  padding: 4px 10px;
  font-size: 12px;
  color: var(--fs-text-2);
  background: var(--fs-surface);
  border: 1px solid var(--fs-line);
  border-radius: var(--fs-radius-sm);
  cursor: pointer;
}

/* 分享条：一整块桌呢绿的台面，与台球大厅那条同款。
   它最终要出现在聊天窗口里，收链接的人得一眼看出这是一张牌桌。 */
.dl__share {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  margin: 0 0 14px;
  padding: 10px 12px;
  text-align: left;
  color: #f2f8f4;
  background: linear-gradient(135deg, #0f6242 0%, #0b4f36 100%);
  border: 1px solid rgba(255, 255, 255, 0.12);
  border-radius: var(--fs-radius);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.14), 0 2px 8px rgba(6, 42, 29, 0.18);
  cursor: pointer;
  transition: transform 0.15s, box-shadow 0.15s;
}

.dl__share:hover {
  transform: translateY(-1px);
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.18), 0 4px 12px rgba(6, 42, 29, 0.24);
}

.dl__share:active {
  transform: translateY(0);
}

/* 牌背方块：白底 + 一枚黑桃，纯 CSS 画，任何系统上都是同一个样子。 */
.dl__share-mark {
  display: flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  font-size: 18px;
  color: #b3222b;
  background: #fffdf5;
  border-radius: 5px;
  box-shadow: inset 0 0 0 1px rgba(0, 0, 0, 0.12), 0 1px 3px rgba(0, 0, 0, 0.35);
}

.dl__share-text {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.dl__share-text strong {
  font-size: 14px;
  font-weight: 600;
}

.dl__share-text span {
  font-size: 12px;
  color: rgba(242, 248, 244, 0.72);
}

.dl__share-go {
  flex: none;
  padding: 5px 10px;
  font-size: 12px;
  font-weight: 600;
  color: #0b4f36;
  background: #f2f8f4;
  border-radius: 999px;
}

/* 座位图：与台球房间卡同一套卡片，最多四格横向排开。 */
.dl__seats {
  display: flex;
  align-items: stretch;
  gap: 10px;
}

.dl__seat {
  position: relative;
  display: flex;
  flex: 1 1 0;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  min-width: 0;
  padding: 16px 8px 12px;
  background: var(--fs-surface-hover);
  border: 1px solid transparent;
  border-radius: var(--fs-radius);
  transition: border-color 0.2s, background-color 0.2s;
}

.dl__seat.is-ready {
  border-color: var(--fs-primary);
  background: var(--fs-primary-weak);
}

.dl__seat.is-empty {
  background: transparent;
  border: 1px dashed var(--fs-line);
}

.dl__seat-tag {
  font-size: 11px;
  letter-spacing: 1px;
  color: var(--fs-text-3);
}

.dl__seat.is-me .dl__seat-tag {
  color: var(--fs-primary);
  font-weight: 600;
}

/* 空位的占位图形与头像同高，四张卡片的高度才对得齐。 */
.dl__seat-ghost {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 52px;
  height: 52px;
  margin: auto 0;
  font-size: 22px;
  color: var(--fs-text-3);
  background: var(--fs-surface);
  border-radius: 50%;
}

.dl__seat-name {
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
  font-weight: 600;
  color: var(--fs-text-1);
}

.dl__seat-state {
  font-size: 12px;
  color: var(--fs-text-3);
}

.dl__seat.is-ready .dl__seat-state {
  color: var(--fs-primary);
  font-weight: 600;
}

.dl__actions {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 14px;
}

.dl__primary {
  flex: 1;
  height: 44px;
  font-size: 15px;
  font-weight: 600;
  color: #fff;
  background: var(--fs-primary);
  border: none;
  border-radius: 12px;
  cursor: pointer;
  transition: opacity 0.15s;
}

.dl__primary:disabled {
  opacity: 0.45;
  cursor: default;
}

.dl__second {
  flex: none;
  height: 44px;
  padding: 0 16px;
  font-size: 14px;
  color: var(--fs-text-2);
  background: var(--fs-surface);
  border: 1px solid var(--fs-line);
  border-radius: 12px;
  cursor: pointer;
}

.dl__second:disabled {
  opacity: 0.5;
  cursor: default;
}

/* ── 列表 ── */

.dl__live {
  padding: 4px 16px 8px;
  background: var(--fs-surface);
  border: 1px solid var(--fs-line);
  border-radius: var(--fs-radius);
}

.dl__panel-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 46px;
}

.dl__panel-title {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--fs-text-1);
}

.dl__panel-count {
  font-size: 12px;
  color: var(--fs-text-3);
}

.dl__empty {
  margin: 0 0 16px;
  font-size: 13px;
  line-height: 1.8;
  color: var(--fs-text-3);
}

.dl__list {
  margin: 0;
  padding: 0;
  list-style: none;
}

.dl__row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 0;
}

.dl__row + .dl__row {
  border-top: 1px solid var(--fs-line);
}

.dl__who {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.dl__name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 14px;
  font-weight: 600;
  color: var(--fs-text-1);
}

.dl__handle {
  font-size: 12px;
  color: var(--fs-text-3);
}

/* 观战是实心小按钮，邀请是浅色描边：同一块面板里「邀请」是主动作。 */
.dl__watch {
  flex: none;
  height: 28px;
  padding: 0 12px;
  font-size: 12px;
  color: #fff;
  text-decoration: none;
  background: var(--fs-primary);
  border: none;
  border-radius: var(--fs-radius-sm);
  cursor: pointer;
}

.dl__invite {
  flex: none;
  height: 32px;
  padding: 0 14px;
  font-size: 13px;
  font-weight: 600;
  color: var(--fs-primary);
  background: var(--fs-primary-weak);
  border: none;
  border-radius: var(--fs-radius-sm);
  cursor: pointer;
}

.dl__invite:disabled {
  color: var(--fs-text-3);
  background: var(--fs-surface-hover);
  cursor: default;
}

@media (max-width: 860px) {
  /* 窄屏堆成一列：在线名单接在牌桌卡下面，仍然自己滚动。 */
  .dl__body {
    grid-template-columns: minmax(0, 1fr);
  }

  .dl__side {
    position: static;
    max-height: 320px;
  }
}

@media (max-width: 560px) {
  /* 手机上房号与标题挤一行会折成两截，让它单独占一行。 */
  .dl__room-head {
    flex-direction: column;
    align-items: flex-start;
    gap: 8px;
  }

  .dl__seats {
    gap: 6px;
    /* 四个人一桌时，390 宽一排四格只剩 79px，头像（52）一放就成了竖条。
       允许换行后两格一排，每格约 180px，名字与身份都放得下。 */
    flex-wrap: wrap;
  }

  .dl__seat {
    flex: 1 1 calc(50% - 3px);
    max-width: calc(50% - 3px);
    padding: 12px 4px 10px;
  }

  .dl__seat-name {
    font-size: 12px;
  }
}
</style>
