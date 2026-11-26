<template>
  <!-- 牌桌禁用浏览器右键菜单：这里没有一处需要「另存为 / 检查 / 重新加载」，
       出牌时手一抖弹出来只会挡住桌面。 -->
  <div class="dt" @contextmenu.prevent>
    <!-- 顶栏：返回与退出、房号、底牌、倍数。
         底牌放在顶栏而不是桌面上：桌子中间要留给「谁出了什么」，
         三张牌长期挂在那里会一直挡着出牌区。 -->
    <header class="dt__bar">
      <button class="dt__back" type="button" aria-label="离开牌桌" @click="leave">
        <el-icon :size="20"><ArrowLeft /></el-icon>
      </button>

      <div class="dt__meta">
        <span class="dt__code">
          <span class="dt__code-label">房号</span>{{ code || '牌桌 ' + id }}
        </span>
        <span v-if="round > 0" class="dt__round">第 {{ round }} 局</span>
      </div>

      <div class="dt__bottom">
        <span class="dt__bottom-label">底牌</span>
        <div class="dt__bottom-cards" :class="{ 'is-many': bottomSlots > 3 }">
          <!-- 底牌：叫地主结束前一律画背面，之后翻开。
               张数按人数走（3 人 3 张、4 人两副牌 8 张），拿不到实际张数时
               用 seats 推——公式在 engine/deal.go 的 Distribute 里。 -->
          <template v-for="slot in bottomSlots" :key="slot">
            <DdzCard
              v-if="bottomCards[slot - 1]"
              :card="bottomCards[slot - 1]"
              :style="{ '--dc-w': bottomWidth + 'px' }"
            />
            <DdzCard v-else :style="{ '--dc-w': bottomWidth + 'px' }" back />
          </template>
        </div>
      </div>

      <div class="dt__right">
        <!-- 人数切换只在准备阶段、并且只有房主看得到：牌发下去之后人数就定死了，
             给一个按不动的按钮只会让人以为是卡了。 -->
        <div v-if="canSwitchSeats" class="dt__seats" role="group" aria-label="房间人数">
          <button
            v-for="option in SEAT_CHOICES"
            :key="option"
            class="dt__seat-btn"
            :class="{ 'is-active': capacity === option }"
            type="button"
            :disabled="option < occupied"
            :title="option < occupied ? '在座 ' + occupied + ' 人，不能再少' : '改成 ' + option + ' 人房'"
            @click="onPickSeats(option)"
          >
            {{ option }} 人
          </button>
        </div>
        <!-- 全屏只在真支持的时候出现：iOS Safari 没有 requestFullscreen，
             给它一个点了没反应的按钮等于骗人（竖屏遮罩里另有一条说明）。 -->
        <button v-if="canFullscreen" class="dt__chatbtn" type="button" @click="toggleFullscreen">
          {{ isFullscreen ? '退出全屏' : '全屏' }}
        </button>
        <!-- 声音开关从这一版起放在顶栏：背景音乐默认是开的，
             没有开关的 BGM 就是「关不掉的声音」。 -->
        <button class="dt__chatbtn" type="button" @click="toggleSound">
          {{ soundOn ? '声音开' : '声音关' }}
        </button>
      </div>
    </header>

    <!-- 连接状态：只在真的有问题时出现，正常时不占位置。 -->
    <div v-if="connTip" class="dt__conn">{{ connTip }}</div>

    <!-- 桌面：三家座位贴着左右上三个角，各家出的牌落在自己与桌心之间。
         位置全用绝对定位给百分比，而不是网格：出牌区要落在「座位里侧、
         比座位低一点」那块空地上，用网格切的话会被行高推来推去，
         一换人数（三人/四人）就跑到别处。 -->
    <main class="dt__arena" :class="{ 'is-quad': topSeat >= 0 }">
      <div class="dt__cell dt__cell--left">
        <DdzSeat
          v-if="leftSeat >= 0"
          :player="seatAt(leftSeat)"
          :seat="leftSeat"
          :active="activeSeat === leftSeat"
          :remain-ms="activeSeat === leftSeat ? remainMs : 0"
          :total-ms="turnTotal"
          :note="noteOf(leftSeat)"
          :bubble="bubbles[leftSeat] || ''"
          from="left"
        />
      </div>

      <div class="dt__cell dt__cell--top">
        <DdzSeat
          v-if="topSeat >= 0"
          :player="seatAt(topSeat)"
          :seat="topSeat"
          :active="activeSeat === topSeat"
          :remain-ms="activeSeat === topSeat ? remainMs : 0"
          :total-ms="turnTotal"
          :note="noteOf(topSeat)"
          :bubble="bubbles[topSeat] || ''"
          from="top"
        />
      </div>

      <div class="dt__cell dt__cell--right">
        <DdzSeat
          :player="seatAt(rightSeat)"
          :seat="rightSeat"
          :active="activeSeat === rightSeat"
          :remain-ms="activeSeat === rightSeat ? remainMs : 0"
          :total-ms="turnTotal"
          :note="noteOf(rightSeat)"
          :bubble="bubbles[rightSeat] || ''"
          from="right"
        />
      </div>

      <!-- 左右两家的出牌：各占半屏正中，落在座位里侧那块空地上。 -->
      <div v-if="leftSeat >= 0" class="dt__play dt__play--left">
        <span v-if="passed.includes(leftSeat) && !playedOf(leftSeat).length" class="dt__pass">不要</span>
        <div v-else class="dt__played">
          <DdzCard
            v-for="(card, i) in playedOf(leftSeat)"
            :key="i"
            :card="card"
            size="sm"
            :style="{ zIndex: i }"
          />
        </div>
      </div>

      <div class="dt__play dt__play--right">
        <span v-if="passed.includes(rightSeat) && !playedOf(rightSeat).length" class="dt__pass">不要</span>
        <div v-else class="dt__played">
          <DdzCard
            v-for="(card, i) in playedOf(rightSeat)"
            :key="i"
            :card="card"
            size="sm"
            :style="{ zIndex: i }"
          />
        </div>
      </div>

      <!-- 四人的对家：他出的牌挂在正中偏上，不与左右两家挤在同一条线上。 -->
      <div v-if="topSeat >= 0" class="dt__play dt__play--top">
        <span v-if="passed.includes(topSeat) && !playedOf(topSeat).length" class="dt__pass">不要</span>
        <div v-else class="dt__played">
          <DdzCard
            v-for="(card, i) in playedOf(topSeat)"
            :key="i"
            :card="card"
            size="xs"
            :style="{ zIndex: i }"
          />
        </div>
      </div>

      <!-- 自己出的牌 + 一行状态：状态钉在屏幕正中，自己出的牌落在正中偏下，
           两者一上一下错开，也不会碰到左右两家那两条牌带。 -->
      <div class="dt__play dt__play--me">
        <span v-if="passed.includes(me) && !playedOf(me).length" class="dt__pass">不要</span>
        <div v-else class="dt__played">
          <DdzCard
            v-for="(card, i) in playedOf(me)"
            :key="i"
            :card="card"
            size="sm"
            :style="{ zIndex: i }"
          />
        </div>
      </div>

      <div class="dt__status">
        <p class="dt__tip">{{ statusText }}</p>
        <Transition name="dt-fade">
          <p v-if="notice" class="dt__notice">{{ notice }}</p>
        </Transition>
      </div>
    </main>

    <!-- 自己这一块：操作行在上、手牌独占一行在下。
         自己的头像钉在操作行最左边（屏幕左下角），不占按钮的位置——
         占一列的话按钮会跟着往右偏，永远差半个头像的宽度居中不了。 -->
    <section class="dt__mine" :class="{ 'is-watch': me < 0 }">
      <!-- 等待阶段把邀请做成台球那条桌布绿的横条：
           等人时最想干的事就是把链接发出去，埋在两个按钮里没人找得到。
           开局之后它自己消失，牌桌上不再需要这条。 -->
      <button v-if="code && phase === 'waiting'" class="dt__share" type="button" @click="copyInvite">
        <span class="dt__share-mark" aria-hidden="true">♠</span>
        <span class="dt__share-text">
          <strong>把这张牌桌发给朋友</strong>
          <span>发到群里，谁先点开谁上桌</span>
        </span>
        <span class="dt__share-go">复制链接</span>
      </button>

      <footer class="dt__actions">
        <div v-if="me >= 0" class="dt__mine-seat">
          <DdzSeat
            :player="seatAt(me)"
            :seat="me"
            :active="activeSeat === me"
            :remain-ms="activeSeat === me ? remainMs : 0"
            :total-ms="turnTotal"
            is-me
            :note="noteOf(me)"
            :bubble="bubbles[me] || ''"
          />
        </div>

        <!-- 操作区。按阶段换一套按钮，不把两套都渲染出来再藏起来：
             藏起来的那套仍然能被 Tab 键和读屏软件碰到。
             外面这层 .dt__btns 是读秒的锚：按钮的个数按阶段变（叫分四个、出牌三个），
             读秒得贴着「最后一颗按钮」的右边，不能按屏幕宽度算死。 -->
        <div class="dt__btns">
          <template v-if="!canAct">
            <span class="dt__wait">{{ hintLine }}</span>
          </template>

          <template v-else-if="phase === 'waiting'">
            <!-- 准备按钮是切换：已经准备了再点就是取消。
                 原来它一直是「已准备」的灰按钮，点了没反应——想等人齐了再开
                 只能退出重进，而重进之后座位还是他的、准备状态也还在。 -->
            <button
              class="dt__btn"
              :class="{ 'dt__btn--primary': !myReady }"
              type="button"
              @click="onReady"
            >
              {{ myReady ? '取消准备' : '准备' }}
            </button>
            <button v-if="code" class="dt__btn" type="button" @click="inviteOpen = true">邀请</button>
          </template>

          <template v-else-if="phase === 'bidding' && activeSeat === me">
            <button
              v-for="score in choices"
              :key="score"
              class="dt__btn"
              :class="{ 'dt__btn--primary': score === 3 }"
              type="button"
              @click="onBid(score)"
            >
              {{ score === 0 ? '不叫' : score + ' 分' }}
            </button>
          </template>

          <!-- 只在轮到自己出牌时出现：不是自己的回合，这三个按钮一个也点不动，
               摆着只会让人以为界面卡住了。 -->
          <template v-else-if="phase === 'playing' && myTurn">
            <button class="dt__btn" type="button" @click="onHint">提示</button>
            <button class="dt__btn" type="button" :disabled="!canPass" @click="onPass">不要</button>
            <button
              class="dt__btn dt__btn--primary"
              type="button"
              :disabled="selected.length === 0"
              @click="onPlay"
            >
              出牌
            </button>
          </template>

          <template v-else-if="phase === 'settled'">
            <button class="dt__btn dt__btn--primary" type="button" @click="onRestart">再来一局</button>
            <button class="dt__btn" type="button" @click="leave">离开</button>
          </template>

          <!-- 自己的读秒挂在按钮右边：头像在左下角，数字挂在头像角上既挤又看不清；
               按钮这一行的右边正好空着，与自己回合的按钮同高，一眼能看到。 -->
          <div v-if="me >= 0 && activeSeat === me && remainMs > 0" class="dt__clock">
            <DdzClock :remain-ms="remainMs" :total-ms="turnTotal" :size="46" />
          </div>
        </div>

        <!-- 右下角：倍数在左、聊天在右，与牌桌上的习惯一致。
             倍数从顶栏挪下来之后，顶栏只剩房号与底牌，窄屏也不挤。 -->
        <div v-if="me >= 0" class="dt__hud">
          <span class="dt__mult">倍 <b>×{{ multiplier }}</b></span>
          <button
            ref="chatFabEl"
            class="dt__chatfab"
            type="button"
            :aria-label="chatOpen ? '收起聊天' : '打开聊天'"
            :aria-expanded="chatOpen"
            @click="chatOpen = !chatOpen"
          >
            <span class="dt__chatfab-icon" aria-hidden="true">💬</span>
            <span class="dt__chatfab-text">聊天</span>
          </button>
        </div>
      </footer>

      <div
        v-if="me >= 0"
        ref="handEl"
        class="dt__hand"
        :style="{ height: handBoxHeight + 'px' }"
        @pointerdown="onHandDown"
        @pointermove="onHandMove"
      >
        <div
          v-for="(card, i) in hand"
          :key="i"
          class="dt__hand-card"
          :data-card-index="i"
          :style="{ zIndex: i, marginLeft: i === 0 ? '0px' : layout.margin + 'px' }"
        >
          <DdzCard
            :card="card"
            :selected="selected.includes(i)"
            :style="{ '--dc-w': layout.width + 'px' }"
          />
        </div>
        <span v-if="hand.length === 0" class="dt__hand-empty">等待发牌</span>
      </div>
    </section>

    <!-- 聊天面板：表情一行、经典语录一片、手打一行。
         回合制里没有语音，全靠这几句顶住「你怎么还不出」。
         表情与台球那边同一套：系统字库里的 emoji，不引图片素材。 -->
    <Transition name="dt-fade">
      <div v-if="chatOpen" ref="chatPanelEl" class="dt__chat">
        <div class="dt__chat-emojis">
          <button
            v-for="emoji in CHAT_EMOJIS"
            :key="emoji"
            class="dt__chat-emoji"
            type="button"
            :disabled="chatLeft > 0"
            :aria-label="'发送表情 ' + emoji"
            @click="sendEmoji(emoji)"
          >
            {{ emoji }}
          </button>
        </div>

        <div class="dt__chat-quick">
          <button
            v-for="phrase in QUICK_PHRASES"
            :key="phrase"
            class="dt__chat-quickbtn"
            type="button"
            :disabled="chatLeft > 0"
            @click="sendChat(phrase)"
          >
            {{ phrase }}
          </button>
        </div>

        <form class="dt__chat-form" @submit.prevent="sendChat(chatText)">
          <input v-model="chatText" class="dt__chat-input" maxlength="120" placeholder="说点什么…" />
          <!-- 发出去之后锁两秒：按钮上直接把剩余秒数写出来，
               比「点不动」更能说明为什么要等。 -->
          <button
            class="dt__btn dt__btn--small"
            type="submit"
            :disabled="chatLeft > 0 || !chatText.trim()"
          >
            {{ chatLeft > 0 ? chatLeft + '秒' : '发送' }}
          </button>
        </form>
      </div>
    </Transition>

    <!-- 结算：盖住桌面但保留牌局，方便回看最后那一手。 -->
    <Transition name="dt-fade">
      <div v-if="settlement" class="dt__mask">
        <div class="dt__sheet">
          <p class="dt__sheet-kind">{{ settlement.landlord_win ? '地主胜' : '农民胜' }}</p>
          <p class="dt__sheet-result" :class="iWon ? 'is-win' : 'is-lose'">
            {{ iWon ? '你赢了' : '你输了' }}
            <span class="dt__sheet-delta">{{ signed(myDelta) }}</span>
          </p>

          <ul class="dt__sheet-facts">
            <li>底分 {{ settlement.base }}</li>
            <li>炸弹 {{ settlement.bombs }}</li>
            <li v-if="settlement.spring">春天</li>
            <li v-if="settlement.anti_spring">反春天</li>
            <li class="is-strong">倍数 ×{{ settlement.multiplier }}</li>
          </ul>

          <div class="dt__sheet-rows">
            <div v-for="(player, index) in view?.players || []" :key="index" class="dt__sheet-row">
              <span class="dt__sheet-name">
                {{ player.nickname || '玩家' }}
                <em v-if="player.landlord">地主</em>
                <em v-if="index === me" class="is-me">你</em>
              </span>
              <span
                class="dt__sheet-change"
                :class="(settlement.changes[index] || 0) >= 0 ? 'is-win' : 'is-lose'"
              >
                {{ signed(settlement.changes[index] || 0) }}
              </span>
            </div>
          </div>

          <div class="dt__sheet-actions">
            <button class="dt__btn dt__btn--primary" type="button" @click="onRestart">再来一局</button>
            <button class="dt__btn" type="button" @click="leave">离开</button>
          </div>
        </div>
      </div>
    </Transition>

    <!-- 竖屏遮罩：手机上竖着打看不清手牌，也让按钮把牌挤到屏幕外。
         浏览器的方向锁只在用户手势里申请全屏后才有效（而且 iOS 根本不支持），
         所以这里给一层提示 + 一个「全屏并锁定横屏」的按钮，转过来遮罩自己就消失。 -->
    <Transition name="dt-fade">
      <div v-if="portrait" class="dt__rotate">
        <div class="dt__rotate-phone" aria-hidden="true">
          <span class="dt__rotate-screen"></span>
        </div>
        <p class="dt__rotate-title">请把手机横过来</p>
        <p class="dt__rotate-tip">竖屏时手牌要叠成一条缝，按钮也会把牌挤到屏幕外。</p>
        <button class="dt__btn dt__btn--primary" type="button" @click="enterLandscape">
          全屏并锁定横屏
        </button>
        <p class="dt__rotate-sub">iPhone 需要先在控制中心关掉竖屏锁定，再横过来</p>
      </div>
    </Transition>

    <!-- 进不来 / 桌没了这类「再等等也没用」的说明。 -->
    <Transition name="dt-fade">
      <div v-if="fatalText" class="dt__mask">
        <div class="dt__sheet dt__sheet--slim">
          <p class="dt__sheet-result is-lose">{{ fatalText }}</p>
          <div class="dt__sheet-actions">
            <button class="dt__btn dt__btn--primary" type="button" @click="leave">回大厅</button>
          </div>
        </div>
      </div>
    </Transition>

    <!-- 邀请面板：等人时最需要它，所以在牌桌里就能拉人，不用退回大厅。 -->
    <DdzInviteSheet
      v-if="inviteOpen && code"
      :table-id="Number(id)"
      :code="code"
      @close="inviteOpen = false"
    />
  </div>
</template>

<script setup lang="ts">
// 斗地主牌桌页。
//
// 整页只有一份权威状态：服务端推来的 View。本地只保存三类东西——
// 选中的牌（下标）、读秒的本地截止时刻、聊天气泡。
// 不自己算「谁该出牌、这手牌能不能压」：规则全在服务端，
// 前端算一份必然与它分叉，然后出现「按钮亮着但按下去报错」。
//
// 页面走的是裸路由（不套 Layout）：牌桌要占满整个视口，
// 顶栏与内容留白都会把桌子挤小。
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft } from '@element-plus/icons-vue'
import DdzCard from '@/components/ddz/DdzCard.vue'
import DdzClock from '@/components/ddz/DdzClock.vue'
import DdzSeat from '@/components/ddz/DdzSeat.vue'
import DdzInviteSheet from '@/components/ddz/DdzInviteSheet.vue'
import { leaveDdzTable } from '@/api/ddz'
import { bidChoices, handLayout, matchIndices, passedSeats, seatSlots, selectedCards, sortHand } from '@/game/ddz/cards'
import { CHAT_GAP_MS, chatBlocked, chatWaitSeconds } from '@/game/ddz/chat'
import { readyTallyOf } from '@/game/ddz/seats'
import { CLOSE_DDZ_SPECTATOR_FULL, CLOSE_DDZ_TABLE_GONE, DdzSocket } from '@/game/ddz/socket'
import { sfx } from '@/game/audio'
import type { DdzCard as Card, DdzDownMessage, DdzPlayer, DdzView } from '@/game/ddz/types'
import type { SocketState } from '@/utils/reconnecting-socket'
import { usePoolStore } from '@/store/modules/pool'
import { getToken } from '@/utils/auth'
import { connectWS } from '@/utils/ws'

const props = defineProps<{
  id: string
}>()

const route = useRoute()
const router = useRouter()
// 全局推送（邀请、私聊、通知）挂在 pool store 的帧处理上，这一页只负责把连接建起来。
const pool = usePoolStore()

// 房号只在从大厅跳过来时才有（路由 query 里带）。
// 直接打开 /ddz/table/12 的人看不到房号，但牌桌照样能玩。
const code = computed(() => {
  const value = route.query.code
  if (typeof value === 'string') {
    return value
  }
  return ''
})

const view = ref<DdzView | null>(null)
const connState = ref<SocketState>('connecting')
// fatalText 有值表示「这条路走不通了」，盖一层说明并只留回大厅。
const fatalText = ref('')
// notice 是错误帧的中文说明，几秒后自己消失。
const notice = ref('')
// selected 是选中的手牌下标。用下标而不是牌本身：两副牌里有完全相同的两张。
const selected = ref<number[]>([])
// bubbles 是座位上方的聊天气泡，按座位存。
const bubbles = reactive<Record<number, string>>({})

// 读秒：服务端只给「还剩多少毫秒」，本地换算成截止时刻再自己走。
// 每 200ms 刷一次，比每秒刷更跟手，代价可以忽略。
const deadlineAt = ref(0)
const now = ref(Date.now())
const ticker = ref<ReturnType<typeof setInterval> | null>(null)

// 手牌宽度按容器宽度算：20 张牌在手机上必须叠得很紧，
// 固定宽度的话要么溢出、要么整排被压成一条缝。
const handEl = ref<HTMLElement | null>(null)
const handWidth = ref(0)

// portrait 是「手机竖着拿」。竖屏下手牌只能叠成一条缝，
// 按钮还会把牌挤到屏幕外，所以进来先提示横屏，不让人对着一个挤坏的牌桌出牌。
const portrait = ref(false)
// compact 是「窗口很矮」——横屏手机只有三百多像素高，
// 顶栏、手牌、按钮都要收一档，否则中间的桌子会被压没。
const compact = ref(false)

// layout 算手牌的宽度与叠压距离。
//
// 20 张牌在手机上必须叠得很紧，固定宽度的话要么溢出、要么整排被压成一条缝。
// 先按「每张露出 60%」算一个理想宽度，再用实际可用宽度反推每张能露出多少，
// 实在挤不下就继续压到 10px——宁可露出一条边，也不能溢出到屏幕外。
//
// compact 时上限降到 62：横屏手机扣掉顶栏、按钮与手牌区只剩一百多像素高，
// 牌高是宽度的 1.4 倍，再大的牌放不下。
// 上限必须从 handLayout 里进，否则间距按 118 算、宽度只有 64，
// 每张只露出二十几像素，整排手牌缩成一小撮。
// 上限 118 是桌面上的手感：这一排是整局里看得最多的东西，牌要大。
const layout = computed(() => handLayout(hand.value.length, handWidth.value, compact.value ? 64 : 118))

// handBoxHeight 是手牌区的高度：牌高（宽度 × 1.4）加上选中抬起的那 0.32 倍。
//
// 抬起的高度必须算进来。原来只留 1.4 倍，选中的牌抬起来就顶进上面那排按钮，
// 把「不要」遮掉半截——手牌区是这条列布局里唯一能让它伸进去的地方。
const handBoxHeight = computed(() => Math.round(layout.value.width * 1.72) + 10)

const chatOpen = ref(false)
const chatText = ref('')
// inviteOpen 是「邀请面板开着」。
const inviteOpen = ref(false)
// 面板与那个悬浮按钮的 DOM 引用：判断「点到外面了没有」要看它们。
const chatPanelEl = ref<HTMLElement | null>(null)
const chatFabEl = ref<HTMLElement | null>(null)

// 经典语录。前三条是斗地主圈子里的梗（腾讯那几款里也有）：
// 「17 张牌你能秒我」来自主播梗，「得得得得」是催人快点，
// 「你是 GG 还是 MM」是早年 QQ 游戏大厅的搭讪。后面几条是通用催场。
// 都只说一句、不带昵称：牌桌上念出来的东西越短越像人说的。
const QUICK_PHRASES = [
  '17 张牌你能秒我？',
  '得得得得得得得得得得得得',
  '你是 GG 还是 MM？',
  '快点吧，等的花儿都谢了',
  '不要走，决战到天亮',
  '你的牌打得也太好了吧',
  '别急，让我想想',
  '合作愉快',
]

// 表情与台球那边同一套：系统字库里的 emoji，不引图片素材，
// 也不用担心发出去在对面变成方块——同一个码点，同一张脸。
const CHAT_EMOJIS = ['😂', '👍', '🎯', '🔥', '😅', '😭', '🤝', '👏', '😱', '🙏', '💪', '😎']

// 叫分 20 秒、出牌 30 秒，与后端 DefaultBidTimeout / DefaultPlayTimeout 一致。
// 只用于画读秒环的比例，真正的超时由服务端判。
const BID_MS = 20_000
const PLAY_MS = 30_000

let socket: DdzSocket | null = null
// bubbleTimers 记着每个气泡的清除定时器：同一个人连发两条，
// 前一条的定时器不能把后一条也清掉，所以按座位覆盖。
const bubbleTimers: Record<number, ReturnType<typeof setTimeout>> = {}
// wantReady 用于「再来一局」：点完之后服务端会回到等待阶段，
// 那一帧到了再替他按准备，省得玩家在结算后还要再点一次。
const wantReady = ref(false)

// ===== 从快照派生的值 =====

const phase = computed(() => view.value?.phase ?? 'waiting')
const me = computed(() => view.value?.you ?? -1)
const round = computed(() => view.value?.round ?? 0)
const hand = computed<Card[]>(() => sortHand(view.value?.hand ?? []))
const bottomCards = computed<Card[]>(() => view.value?.bottom ?? [])
// seats 是这一局的实际人数（含机器人）。准备阶段是 0，按房间容量画座位。
const seats = computed(() => {
  const current = view.value
  if (!current) {
    return 3
  }
  if (current.seats > 0) {
    return current.seats
  }
  return current.capacity
})

// 顶栏那组人数按钮的候选值。与大厅共用同一套 2/3/4。
const SEAT_CHOICES = [2, 3, 4]

// capacity 是房间容量（不是本局人数）：改人数改的是它。
const capacity = computed(() => view.value?.capacity ?? 0)

// isHost 是「我是不是房主」。服务端在每个快照里带这个标记。
const isHost = computed(() => view.value?.host === true)

// occupied 是现在坐着几个人（含机器人）。人数不能改到比它更小。
const occupied = computed(() => {
  const current = view.value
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

// canSwitchSeats：房主、并且还在等人。开局之后人数已经按旧容量发出去了，不给改。
const canSwitchSeats = computed(() => isHost.value && phase.value === 'waiting')

// onPickSeats 点人数按钮。比在座人数少的直接不发送，就地说明原因：
// 服务端也会拒，但让玩家看着按钮点不动、没有任何解释，比一次往返更糟。
function onPickSeats(target: number) {
  if (target < occupied.value) {
    showNotice('在座 ' + occupied.value + ' 人，不能再少')
    return
  }
  if (target === capacity.value) {
    return
  }
  socket?.capacity(target)
}

// bottomSlots 是顶栏画几张底牌。
//
// 叫地主结束前服务端不下发 bottom，但牌背的张数也应该与人数对得上：
// 2 人与 3 人一副牌各 3 张、4 人两副牌 8 张（公式在 engine/deal.go）。
const bottomSlots = computed(() => {
  if (bottomCards.value.length > 0) {
    return bottomCards.value.length
  }
  return seats.value >= 4 ? 8 : 3
})

// bottomWidth 是底牌的牌宽。三张的时候可以大方一点（电脑端要看清点数），
// 八张就得收窄并叠起来，否则会和两边的房号、按钮挤在一起。
const bottomWidth = computed(() => {
  if (compact.value) {
    return 34
  }
  return bottomSlots.value > 3 ? 34 : 58
})

// 座位在屏幕上的位置：自己在下，下家在右，上家在左，四人的对家在上。
// 具体落到哪个座位由 seatSlots 算——两人房里左右两侧会撞到同一个座位。
const slots = computed(() => seatSlots(me.value, seats.value))
const rightSeat = computed(() => slots.value.right)
const leftSeat = computed(() => slots.value.left)
const topSeat = computed(() => slots.value.top)

const trick = computed(() => view.value?.trick)
const bidding = computed(() => view.value?.bidding)
const settlement = computed(() => view.value?.settlement ?? null)

// activeSeat 是现在该谁动：叫分阶段看 bidding.current，出牌阶段看 trick.current。
const activeSeat = computed(() => {
  if (phase.value === 'bidding') {
    return bidding.value?.current ?? -1
  }
  if (phase.value === 'playing') {
    return trick.value?.current ?? -1
  }
  return -1
})

const myTurn = computed(() => me.value >= 0 && activeSeat.value === me.value && phase.value === 'playing')
const canPass = computed(() => myTurn.value && trick.value?.free === false)

// canAct 决定底部操作区画哪一套按钮。观战者永远没有可点的东西。
const canAct = computed(() => me.value >= 0 && !fatalText.value)

const myReady = computed(() => seatAt(me.value)?.ready === true)

const turnTotal = computed(() => (phase.value === 'bidding' ? BID_MS : PLAY_MS))
const remainMs = computed(() => Math.max(0, deadlineAt.value - now.value))

const choices = computed(() => bidChoices(bidding.value?.highest ?? 0))

// passed 是「这手牌之后说了不要」的座位。服务端不单独下发过牌标记，
// 由「lastSeat 之后连续 passes 家」推出来。
const passed = computed(() => passedSeats(trick.value, seats.value))

// multiplier 是打牌过程中的倍数（2 的炸弹次方）。春天只在结算时才算，
// 所以结算前显示的是「至少要乘到这里」。
const multiplier = computed(() => {
  if (settlement.value) {
    return settlement.value.multiplier
  }
  const bombs = trick.value?.bombs ?? 0
  return Math.pow(2, bombs)
})

const myDelta = computed(() => {
  const result = settlement.value
  if (!result || me.value < 0) {
    return 0
  }
  return result.changes[me.value] || 0
})

const iWon = computed(() => myDelta.value > 0)

const statusText = computed(() => {
  const current = view.value
  if (!current) {
    return '正在连接牌桌…'
  }
  if (phase.value === 'waiting') {
    if (me.value < 0) {
      return '观战中 · 等待开局'
    }
    // 分子是「已准备的人数」，不是「坐了几个人」：
    // 刚进桌时一个都没准备，写 0/3 才对；写成 1/3 会被读成「已经有一个人准备好了」。
    const tally = readyTallyOf(current.players, current.capacity)
    return '等待准备 ' + tally.ready + '/' + tally.capacity
  }
  if (phase.value === 'bidding') {
    const best = bidding.value?.highest ?? 0
    if (best > 0) {
      return '叫地主 · 当前 ' + best + ' 分'
    }
    return '叫地主'
  }
  if (phase.value === 'playing') {
    if (myTurn.value) {
      return '轮到你出牌'
    }
    const who = seatAt(activeSeat.value)
    return '等待 ' + (who?.nickname || '对手') + ' 出牌'
  }
  return '本局结束'
})

// hintLine 是「现在没得点」时操作区那一行说明。
const hintLine = computed(() => {
  if (fatalText.value) {
    return fatalText.value
  }
  if (me.value < 0) {
    return '观战中，坐下才能出牌'
  }
  if (connState.value !== 'open') {
    return '连接中断，正在重连…'
  }
  if (phase.value === 'waiting') {
    return myReady.value ? '已准备，等其他人' : '点准备开始'
  }
  if (phase.value === 'settled') {
    return '本局结束'
  }
  const who = seatAt(activeSeat.value)
  return '等待 ' + (who?.nickname || '对手') + '…'
})

const connTip = computed(() => {
  if (fatalText.value) {
    return ''
  }
  if (connState.value === 'closed') {
    return '连接中断，正在重连…'
  }
  if (connState.value === 'connecting' && view.value) {
    return '正在重连…'
  }
  return ''
})

// ===== 小工具 =====

// seatAt 按座位号取玩家。越界与空位都返回 null，模板里统一按空位画。
function seatAt(seat: number): DdzPlayer | null {
  if (seat < 0) {
    return null
  }
  const current = view.value
  if (!current || seat >= current.players.length) {
    return null
  }
  return current.players[seat]
}

// playedOf 取某家桌上那手牌。过牌的人服务端不清 played，
// 所以这里配合 passed 一起用：说过不要的人不再显示上一手牌。
function playedOf(seat: number): Card[] {
  if (seat < 0) {
    return []
  }
  const player = seatAt(seat)
  if (!player || !player.played) {
    return []
  }
  return player.played
}

// noteOf 是座位旁的短标注：叫了几分、是否已准备。
function noteOf(seat: number): string {
  const player = seatAt(seat)
  if (!player) {
    return ''
  }
  if (phase.value === 'bidding' && player.bid >= 0) {
    return player.bid === 0 ? '不叫' : player.bid + ' 分'
  }
  if (phase.value === 'waiting' && player.ready) {
    return '已准备'
  }
  return ''
}

function signed(value: number): string {
  if (value > 0) {
    return '+' + value
  }
  return String(value)
}

// ===== 连接与消息 =====

function connect() {
  socket = new DdzSocket({
    tableId: props.id,
    token: () => getToken(),
    onMessage: handleMessage,
    onState: (state) => {
      connState.value = state
    },
    onFatal: (closeCode) => {
      if (closeCode === CLOSE_DDZ_TABLE_GONE) {
        fatalText.value = '这桌已经散了'
        return
      }
      if (closeCode === CLOSE_DDZ_SPECTATOR_FULL) {
        fatalText.value = '这桌坐满了，观战名额也满了'
        return
      }
      fatalText.value = '进不去这桌，回大厅另开一桌吧'
    },
  })
  socket.connect()
}

function handleMessage(msg: DdzDownMessage) {
  switch (msg.type) {
    case 'state':
      applyState(msg.data)
      return
    case 'chat':
      showBubble(msg.data.seat, msg.data.text)
      // 别人说话给一声轻响：牌桌上不看座位卡的时候多，
      // 没有声音这一下，气泡 4 秒就过去了。
      sfx.chatIn()
      return
    case 'hint':
      applyHint(msg.data.cards)
      return
    case 'error':
      showNotice(msg.data.message)
      return
  }
}

// applyState 收一份新快照。
//
// 前端不合并增量：服务端每次给完整状态，本地直接替换。
// 两份状态一旦分叉，页面会一直显示错的「该谁了」。
function applyState(next: DdzView) {
  const prev = view.value
  view.value = next

  // 手牌张数变了就清空选中：出过一手之后那些下标已经指向别的牌了。
  if (!prev || (prev.hand?.length ?? 0) !== (next.hand?.length ?? 0)) {
    selected.value = []
  }

  // 读秒按「这一手还剩多久」重算，不自己累计：漏帧、切后台都会让
  // 本地累计漂移，重算才不会越走越偏。
  if (next.turn_ends_in > 0) {
    deadlineAt.value = Date.now() + next.turn_ends_in
    now.value = Date.now()
  } else {
    deadlineAt.value = 0
  }

  // 「再来一局」之后自动按准备：服务端重开时把所有人置为未准备，
  // 不自动按的话点完按钮看起来什么都没发生。
  if (wantReady.value && next.phase === 'waiting') {
    const mine = next.players[next.you]
    if (next.you >= 0 && mine && !mine.ready) {
      socket?.ready()
    }
    wantReady.value = false
  }
}

// applyHint 把提示的牌换成选中下标。空数组表示要不起。
function applyHint(cards: Card[]) {
  if (cards.length === 0) {
    selected.value = []
    showNotice('没有能压过的牌')
    return
  }
  const indices = matchIndices(hand.value, cards)
  if (indices.length === 0) {
    // 手牌刚变过、提示已经过期。静默忽略比选中一堆错牌好。
    return
  }
  selected.value = indices
}

function showNotice(text: string) {
  notice.value = text
  if (noticeTimer) {
    clearTimeout(noticeTimer)
  }
  noticeTimer = setTimeout(() => {
    notice.value = ''
    noticeTimer = null
  }, 2600)
}
let noticeTimer: ReturnType<typeof setTimeout> | null = null

// showBubble 在座位上挂一句聊天，4 秒后自己消失。
function showBubble(seat: number, text: string) {
  bubbles[seat] = text
  if (bubbleTimers[seat]) {
    clearTimeout(bubbleTimers[seat])
  }
  bubbleTimers[seat] = setTimeout(() => {
    delete bubbles[seat]
    delete bubbleTimers[seat]
  }, 4000)
}

// ===== 操作 =====

// onReady 是准备按钮：没准备就准备，已准备就取消。
//
// 服务端两个指令都是幂等的（重复准备、重复取消都不报错），所以这里不需要
// 先等状态回来再放开按钮——按一下发一条，界面跟着服务端推来的状态走。
function onReady() {
  if (myReady.value) {
    socket?.unready()
  } else {
    socket?.ready()
  }
}

function onBid(score: number) {
  socket?.bid(score)
}

function onPlay() {
  const cards = selectedCards(hand.value, selected.value)
  if (cards.length === 0) {
    return
  }
  socket?.play(cards)
}

function onPass() {
  socket?.pass()
}

function onHint() {
  socket?.hint()
}

function onRestart() {
  wantReady.value = true
  socket?.restart()
}

// 牌桌上一句话连着刷会把整块桌面盖住，服务端也对聊天有频率限制，
// 所以本地先卡两秒（见 game/ddz/chat）。
const chatLockedUntil = ref(0)
// chatLeft 是还要等几秒才能再发，按钮靠它置灰、顺带把秒数写出来。
const chatLeft = computed(() => chatWaitSeconds(chatLockedUntil.value, now.value))

function sendChat(text: string) {
  const trimmed = text.trim()
  if (trimmed === '') {
    return
  }
  // 还在冷却里：直接不做事。按钮本身也是灰的，这里兜住回车提交那条路。
  if (chatBlocked(chatLockedUntil.value, Date.now())) {
    return
  }
  socket?.chat(trimmed)
  // 服务端只转给别人，不回显给发送方，自己这条要在本地落一次。
  showBubble(me.value, trimmed)
  chatText.value = ''
  chatLockedUntil.value = Date.now() + CHAT_GAP_MS
  // 发完不关面板：一句话往往连着发两三句，每次重新点开太打断。
  // 收起来交给「点面板外面」（见 closeChatOnOutside）与右下角那个按钮。
  sfx.chatOut()
}

// sendEmoji 点表情直接发，不经过输入框：发表情图的就是快。
function sendEmoji(emoji: string) {
  sendChat(emoji)
}

// soundOn 是声音开关的界面态，与 sfx 内部那份设置保持同步。
// 关掉之后背景音乐立刻停，打开要等下一次手势才会响——这是浏览器的规矩，
// 但开关本身就在手势里，所以实际上是立刻响的。
const soundOn = ref(sfx.enabled)

function toggleSound() {
  soundOn.value = !soundOn.value
  sfx.setEnabled(soundOn.value)
  if (soundOn.value) {
    sfx.placeCue()
  }
}

// onFirstGesture 是页面上的第一次按下：解锁音频并起背景音乐。
//
// 浏览器不给没有手势的页面出声，这一层必须挂在 window 上。
// 只跑一次就够——context 建好之后一直是通的。
function onFirstGesture() {
  sfx.unlock()
}

// copyInvite 复制邀请链接。
//
// 链接里带房号，点开落到大厅的 /ddz/join/:code 上自动进桌。
// 用 clipboard API，失败就退回「把房号念给对方」——这是手机浏览器
// 非 https 场景下的常态，不该弹一条红条。
async function copyInvite() {
  if (!code.value) {
    return
  }
  const link = location.origin + '/ddz/join/' + code.value
  try {
    await navigator.clipboard.writeText(link)
    showNotice('邀请链接已复制')
  } catch {
    showNotice('房号 ' + code.value + '，发给朋友即可')
  }
}

async function leave() {
  if (socket) {
    socket.close()
    socket = null
  }
  // 主动退出要立刻生效：只关连接的话服务端要等读超时才腾座位，
  // 这段时间座位还占着，朋友进不来。
  if (me.value >= 0) {
    try {
      await leaveDdzTable(props.id)
    } catch {
      // 座位早就没了（牌桌被回收）也算退出成功，不需要提示。
    }
  }
  void router.replace('/ddz')
}

// ===== 手牌选择 =====
//
// 交互与腾讯那套一致：点一下是选/取消，按住横向滑过多张是批量选。
// 滑动用 elementFromPoint 找当前手指下面那张牌，而不是给每张牌挂
// pointerenter：触摸时指针会被隐式捕获在按下那张牌上，
// enter 根本不触发，手机上就只剩「一次只能点一张」。

const drag = { active: false, mode: 'add' as 'add' | 'remove' }

function indexOf(target: EventTarget | null): number {
  if (!(target instanceof Element)) {
    return -1
  }
  const holder = target.closest('[data-card-index]')
  if (!holder) {
    return -1
  }
  const raw = holder.getAttribute('data-card-index')
  if (raw === null) {
    return -1
  }
  const index = Number(raw)
  if (!Number.isInteger(index)) {
    return -1
  }
  return index
}

function setSelected(index: number, mode: 'add' | 'remove') {
  if (index < 0 || index >= hand.value.length) {
    return
  }
  const has = selected.value.includes(index)
  if (mode === 'add' && !has) {
    selected.value = [...selected.value, index].sort((a, b) => a - b)
    return
  }
  if (mode === 'remove' && has) {
    selected.value = selected.value.filter((item) => item !== index)
  }
}

function onHandDown(event: PointerEvent) {
  if (hand.value.length === 0) {
    return
  }
  const index = indexOf(event.target)
  if (index < 0) {
    return
  }
  // 抬起手指时不要顺手选中一整片：按下时决定这一轮是「加选」还是「取消」，
  // 整段滑动都沿用同一个方向。
  drag.active = true
  drag.mode = selected.value.includes(index) ? 'remove' : 'add'
  setSelected(index, drag.mode)
  // 阻止默认行为：不这么做的话手机上滑动会先触发页面滚动与文字选择。
  event.preventDefault()
}

function onHandMove(event: PointerEvent) {
  if (!drag.active) {
    return
  }
  const index = indexOf(document.elementFromPoint(event.clientX, event.clientY))
  if (index < 0) {
    return
  }
  setSelected(index, drag.mode)
}

function onPointerUp() {
  drag.active = false
}

// ===== 全屏 =====

// canFullscreen 判断这台设备能不能真的全屏。
//
// iOS Safari 没有 Element.requestFullscreen（只有 video 元素有），
// 所以 iPhone 上这个按钮注定点了没反应——与其给一个假的按钮，不如不渲染，
// 在竖屏遮罩里教用户「分享 → 添加到主屏幕」那条唯一可行的路。
const canFullscreen =
  typeof document !== 'undefined' && typeof document.documentElement.requestFullscreen === 'function'

const isFullscreen = ref(false)

// onFullscreenChange 跟着浏览器的真实状态走：用户按 Esc 或系统手势退出时，
// 按钮上的字也要跟着变回来。
function onFullscreenChange() {
  isFullscreen.value = document.fullscreenElement !== null
}

// toggleFullscreen 进出全屏。失败就忽略：非安全上下文、被 iframe 包着时会被拒，
// 而页面本身不依赖全屏也能玩。
async function toggleFullscreen() {
  try {
    if (document.fullscreenElement) {
      await document.exitFullscreen()
    } else {
      await document.documentElement.requestFullscreen()
    }
  } catch {
    // 浏览器拒绝时不弹提示：点了没反应比弹一条「你的浏览器不支持」更不打扰。
  }
}

// closeChatOnOutside 点到聊天面板与那个悬浮按钮之外时收起面板。
//
// 和台球那边同一套逻辑：点语录、点表情是「发一条」，面板要留着；
// 想收起来要么再点一次那个按钮，要么点桌面空白处。
function closeChatOnOutside(event: PointerEvent) {
  if (!chatOpen.value) {
    return
  }
  const target = event.target as Node | null
  if (target && (chatPanelEl.value?.contains(target) || chatFabEl.value?.contains(target))) {
    return
  }
  chatOpen.value = false
}

// ===== 生命周期 =====

onMounted(() => {
  const token = getToken()
  if (!token) {
    // 路由守卫已经拦过没登录的情况，走到这里说明 token 刚被清掉
    // （比如另一个标签页退出了登录）。没有令牌去连牌桌只会一直转圈。
    void router.replace('/login')
    return
  }

  // 这一页不套全局布局，布局里那套「建连 + 注册帧处理」不会跑。
  //
  // 少了它，直接打开或刷新牌桌页就收不到任何全局推送：斗地主的邀请卡片、
  // 台球的邀请、私聊与通知全都进不来（邀请只剩 20 秒一次的轮询兜着）。
  // 两个调用都是幂等的：从大厅过来（连接已经在了）什么都不会发生。
  pool.initWS()
  connectWS(token)

  connect()

  ticker.value = setInterval(() => {
    now.value = Date.now()
  }, 200)

  // 手指可能在手牌区域外松开，所以抬起要挂到 window 上。
  window.addEventListener('pointerup', onPointerUp)
  document.addEventListener('pointerdown', closeChatOnOutside, true)
  document.addEventListener('fullscreenchange', onFullscreenChange)
  window.addEventListener('pointercancel', onPointerUp)

  // 背景音乐：这一页放斗地主那首。真正出声要等第一次手势，
  // 这里只是登记「这一页要哪首」。
  sfx.setMusic('ddz')
  window.addEventListener('pointerdown', onFirstGesture, { once: true })

  // 手牌可用宽度跟着视口变（横竖屏切换、地址栏收起），
  // 牌宽要重算，否则旋转之后整排牌会溢出。
  if (handEl.value) {
    observeHand(handEl.value)
  }

  // 竖屏与矮屏都用 matchMedia 监听：转屏、分屏、地址栏收起都会改这两个值，
  // 靠在 resize 里读 innerHeight 也行，但那样还要自己防抖。
  //
  // 竖屏遮罩只对触摸屏生效（pointer: coarse）：桌面上把窗口拖成窄高条时，
  // 宽高比同样是竖的，但对着一只鼠标提示「请把手机横过来」纯属添乱。
  // 窄窗口本来就落进 max-width: 560px 那套竖排版面，能用。
  if (typeof window.matchMedia === 'function') {
    portraitQuery = window.matchMedia('(orientation: portrait) and (max-width: 900px) and (pointer: coarse)')
    portrait.value = portraitQuery.matches
    portraitQuery.addEventListener('change', onPortraitChange)

    compactQuery = window.matchMedia('(max-height: 520px)')
    compact.value = compactQuery.matches
    compactQuery.addEventListener('change', onCompactChange)
  }
})

let portraitQuery: MediaQueryList | null = null
let compactQuery: MediaQueryList | null = null

function onPortraitChange(event: MediaQueryListEvent) {
  portrait.value = event.matches
}

function onCompactChange(event: MediaQueryListEvent) {
  compact.value = event.matches
}

// enterLandscape 申请全屏并尝试锁定横屏。
//
// 两件事都必须在用户手势里做：浏览器不允许脚本自说自话进全屏，
// 方向锁又要求页面已经是全屏。iOS 没有 screen.orientation.lock，
// 那边只能靠用户自己关掉竖屏锁定——失败也不提示，遮罩照样会随转屏消失。
async function enterLandscape() {
  try {
    if (!document.fullscreenElement) {
      await document.documentElement.requestFullscreen()
    }
  } catch {
    // 部分浏览器在 iframe 或非安全上下文里会直接拒，忽略即可。
  }
  try {
    const orientation = screen.orientation as unknown as { lock?: (mode: string) => Promise<void> }
    await orientation.lock?.('landscape')
  } catch {
    // iOS 与部分安卓浏览器没有这个方法，用户手动横过来同样能继续。
  }
}

let handObserver: ResizeObserver | null = null

function observeHand(el: HTMLElement) {
  handWidth.value = el.clientWidth
  if (typeof ResizeObserver === 'undefined') {
    return
  }
  handObserver = new ResizeObserver((entries) => {
    for (const entry of entries) {
      handWidth.value = entry.contentRect.width
    }
  })
  handObserver.observe(el)
}

// 手牌容器只在 me >= 0 时渲染，挂载那一帧它可能还不存在，
// 所以等在第一次拿到「我」的座位之后再挂观察器。
watch(
  () => handEl.value,
  (el) => {
    if (!el || handObserver) {
      return
    }
    observeHand(el)
  },
)

onBeforeUnmount(() => {
  socket?.close()
  socket = null
  if (ticker.value) {
    clearInterval(ticker.value)
    ticker.value = null
  }
  if (noticeTimer) {
    clearTimeout(noticeTimer)
    noticeTimer = null
  }
  for (const seat of Object.keys(bubbleTimers)) {
    clearTimeout(bubbleTimers[Number(seat)])
  }
  window.removeEventListener('pointerup', onPointerUp)
  window.removeEventListener('pointercancel', onPointerUp)
  document.removeEventListener('pointerdown', closeChatOnOutside, true)
  document.removeEventListener('fullscreenchange', onFullscreenChange)
  // 音乐跟着页面走：不主动停的话，退回大厅那首还在响。
  // 先清掉「这一页的曲子」再 suspend，否则下次进牌桌 unlock 时会照旧接上。
  window.removeEventListener('pointerdown', onFirstGesture)
  sfx.setMusic(null)
  sfx.suspend()
  handObserver?.disconnect()
  handObserver = null

  portraitQuery?.removeEventListener('change', onPortraitChange)
  compactQuery?.removeEventListener('change', onCompactChange)
  portraitQuery = null
  compactQuery = null
})
</script>

<style scoped>
/* 牌桌整体：墨绿渐变桌布 + 一圈暗角。
   暗角用 radial-gradient 叠在中间亮、四周暗上，比加阴影便宜也更像绒布。 */
.dt {
  position: relative;
  display: flex;
  flex-direction: column;
  height: 100vh;
  height: 100dvh;
  /* 刘海与底部横条：viewport-fit=cover 之后页面会铺到它们下面，
     这里把内边距补回来，顶栏的返回键与底部手牌才不会被挖孔/横条吃掉。 */
  padding: env(safe-area-inset-top) env(safe-area-inset-right) env(safe-area-inset-bottom)
    env(safe-area-inset-left);
  color: #f4f1e6;
  background:
    radial-gradient(ellipse at 50% 38%, #12684f 0%, #0b4634 42%, #062a20 78%, #041c16 100%);
  /* 桌布上再铺一层极细的斜纹，屏幕上看起来才不是一块纯色塑料。 */
  background-blend-mode: normal;
  overflow: hidden;
  user-select: none;
}

.dt::before {
  position: absolute;
  inset: 0;
  background-image: repeating-linear-gradient(
    45deg,
    rgba(255, 255, 255, 0.014) 0 1px,
    transparent 1px 4px
  );
  content: '';
  pointer-events: none;
}

/* ===== 顶栏 ===== */

.dt__bar {
  position: relative;
  z-index: 3;
  display: flex;
  align-items: center;
  gap: 12px;
  flex: none;
  padding: 10px 16px;
  background: linear-gradient(180deg, rgba(0, 0, 0, 0.34) 0%, rgba(0, 0, 0, 0.06) 100%);
}

.dt__back {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 38px;
  height: 38px;
  border: 1px solid rgba(255, 214, 143, 0.28);
  border-radius: 50%;
  background: rgba(0, 0, 0, 0.22);
  color: #ffe2a8;
  cursor: pointer;
}

.dt__back:hover {
  border-color: rgba(255, 214, 143, 0.7);
}

.dt__meta {
  display: flex;
  flex-direction: column;
  gap: 1px;
  font-size: 14px;
  line-height: 1.3;
  white-space: nowrap;
}

.dt__code {
  color: rgba(244, 241, 230, 0.85);
  font-weight: 600;
  letter-spacing: 0.02em;
}

/* 「房号」与数字之间留一点缝，不然读起来像「房号448108」。 */
.dt__code-label {
  margin-right: 4px;
  color: rgba(244, 241, 230, 0.6);
  font-weight: 400;
}

.dt__round {
  color: rgba(244, 241, 230, 0.5);
  font-size: 12px;
}

/* 底牌组：三张小牌 + 一个标签，居中放在顶栏。 */
.dt__bottom {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0 auto;
}

.dt__bottom-label {
  color: rgba(255, 226, 168, 0.72);
  font-size: 12px;
  letter-spacing: 0.08em;
}

.dt__bottom-cards {
  display: flex;
  gap: 3px;
}

/* 四人局有 8 张底牌，横排会顶到两侧的房号与按钮：叠起来，
   每张只露一小条，正面翻开后仍然看得出点数。 */
.dt__bottom-cards.is-many {
  gap: 0;
}

.dt__bottom-cards.is-many :deep(.dc:not(:first-child)) {
  margin-left: -10px;
}

.dt__right {
  display: flex;
  align-items: center;
  gap: 8px;
}

.dt__chatbtn {
  padding: 5px 14px;
  white-space: nowrap;
  border: 1px solid rgba(255, 214, 143, 0.24);
  border-radius: 999px;
  background: rgba(0, 0, 0, 0.18);
  color: rgba(244, 241, 230, 0.82);
  font-size: 14px;
  cursor: pointer;
}

.dt__chatbtn:hover {
  border-color: rgba(255, 214, 143, 0.6);
  color: #ffe2a8;
}

/* 顶栏的人数切换：三颗小胶囊，与大厅那几个同款。
   当前人数高亮，改不动的（比在座人数少）压暗并禁用。 */
.dt__seats {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-right: 4px;
  padding: 2px;
  border-radius: 999px;
  background: rgba(0, 0, 0, 0.2);
}

.dt__seat-btn {
  padding: 3px 10px;
  border: 1px solid transparent;
  border-radius: 999px;
  background: transparent;
  color: rgba(244, 241, 230, 0.72);
  font-size: 13px;
  white-space: nowrap;
  cursor: pointer;
}

.dt__seat-btn:hover:not(:disabled) {
  color: #ffe2a8;
}

.dt__seat-btn.is-active {
  border-color: rgba(255, 214, 143, 0.7);
  background: rgba(255, 214, 143, 0.16);
  color: #ffe2a8;
  font-weight: 600;
}

.dt__seat-btn:disabled {
  opacity: 0.34;
  cursor: not-allowed;
}

/* 连接提示条：只在断线/重连时出现，正常时不占位。 */
.dt__conn {
  flex: none;
  padding: 3px 12px;
  background: rgba(255, 160, 60, 0.16);
  color: #ffd0a0;
  font-size: 12px;
  text-align: center;
}

/* ===== 桌面 ===== */

/* 桌面是一个定位容器，座位与出牌区都用绝对定位摆：
   三家的牌要各自落在「自己与桌心之间」那块空地上，
   用网格切会被行高推着走，换个屏幕尺寸就跑到别处。
   百分比全部相对这块区域算，横竖屏都跟着缩。 */
.dt__arena {
  position: relative;
  flex: 1;
  min-height: 0;
  padding: 0 12px;
  /* 出牌区唯一的缩放旋钮：牌宽。桌上打出来的牌要和手牌一样看得清，
     电脑端给到 76，四个人的牌带也不会在桌心撞在一起。 */
  --dt-play-w: 76px;
}

/* 桌布中央的椭圆。空场时中间是一大片绿，看不出「这是一张桌子」；
   一条极淡的金线把视线收在中间，出牌区也就有了落点。
   用背景而不是 border 画，避免 1px 描边在缩放时忽粗忽细。 */
.dt__arena::before {
  position: absolute;
  top: 50%;
  left: 50%;
  width: min(940px, 86%);
  height: min(360px, 66%);
  transform: translate(-50%, -50%);
  border-radius: 50%;
  background:
    radial-gradient(ellipse at 50% 45%, rgba(255, 255, 255, 0.055) 0%, rgba(255, 255, 255, 0) 72%);
  box-shadow: inset 0 0 0 1px rgba(255, 214, 143, 0.13);
  content: '';
  pointer-events: none;
}

/* 三家座位贴着上、左、右三个角。
   左右两家往下挪一截：紧贴顶栏时中间会空出一大块，
   视线全被吸到上面去，牌桌看着像只有半张。 */
.dt__cell {
  position: absolute;
  z-index: 3;
}

/* 左右两家坐在两侧的中段，不再挤在顶栏下面：
   四个人里只有对家该在顶上，左右两家跟着往上贴，整桌人会挤成一条横带，
   下面那块桌面就空着没人。放到垂直中段之后，四个座位围着桌心成了一圈。 */
.dt__cell--left {
  top: 50%;
  left: 8px;
  transform: translateY(-50%);
}

.dt__cell--right {
  top: 50%;
  right: 8px;
  transform: translateY(-50%);
}

/* 对家坐在正中上方，贴到桌面最顶：他上面没有别的东西了（顶栏在外层），
   留 4px 只会让他跟下面那手牌挤在一起。 */
.dt__cell--top {
  top: 0;
  left: 50%;
  transform: translateX(-50%);
}

/* 出牌区。每一家都有一块固定的落点，牌出在这里、也从这里消失，
   不会因为张数变化就在桌面上来回跳。 */
.dt__play {
  position: absolute;
  z-index: 2;
  display: flex;
  align-items: center;
}

/* 左右两家：牌落在自己座位内侧那块空地上——也就是「人往桌心看」的方向。
   不再横在屏幕 25%/75% 的上方：那样四家的牌全挤在上半屏，
   座位反而孤零零挂在下面。宽度收到 34% 并往中间让 14%，
   是为了给座位卡（含读秒圆）留出左边那一截。 */
.dt__play--left {
  top: 34%;
  left: 14%;
  width: 34%;
  justify-content: center;
}

.dt__play--right {
  top: 34%;
  right: 14%;
  width: 34%;
  justify-content: center;
}

/* 四人的对家：挂在正中偏上，与左右两家错开一条横带。 */
.dt__play--top {
  top: 24%;
  left: 50%;
  transform: translateX(-50%);
}

/* 自己出的牌：落在桌心偏下，给中间那行状态文字让出位置。
   再往上就压到状态文字，再往下就贴到手牌上沿。 */
.dt__play--me {
  position: absolute;
  top: 58%;
  left: 50%;
  transform: translateX(-50%);
  justify-content: center;
}

.dt__played {
  display: flex;
  align-items: center;
}

/* 出牌区自己把牌叠起来：一手 20 张的顺子也要塞进半屏宽。
   叠多少按牌宽算，牌变小之后间距跟着收，不会挤成一根竖条。 */
.dt__played :deep(.dc) {
  margin-left: calc(var(--dc-w, 50px) * -0.32);
  box-shadow:
    0 1px 2px rgba(0, 0, 0, 0.4),
    0 2px 6px rgba(0, 0, 0, 0.22);
}

.dt__played :deep(.dc:first-child) {
  margin-left: 0;
}

/* 四家出的牌走同一个旋钮：桌上打出来的牌也要看得清，
   对家那手不再单独用 xs（30 宽），否则四个人里就他的牌最小。 */
.dt__play :deep(.dc) {
  --dc-w: var(--dt-play-w);
}

/* 「不要」用一枚暗色小章，而不是一行字：
   桌上已经全是牌与金色描边，再加一行同样粗细的文本会看不出是状态。 */
.dt__pass {
  padding: 3px 12px;
  border: 1px solid rgba(244, 241, 230, 0.18);
  border-radius: 6px;
  background: rgba(0, 0, 0, 0.28);
  color: rgba(244, 241, 230, 0.6);
  font-size: 14px;
}

/* 状态文字钉在桌面正中：这是全局唯一的「现在等谁」，
   放在中间不用在屏幕上找。自己出的牌压在它下面（见 .dt__play--me），
   左右两家的牌带在上方 24%，三者不重叠。 */
.dt__status {
  position: absolute;
  z-index: 2;
  top: 50%;
  left: 50%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  text-align: center;
  transform: translate(-50%, -50%);
}

.dt__tip {
  color: rgba(255, 226, 168, 0.9);
  font-size: 16px;
  letter-spacing: 0.02em;
}

.dt__notice {
  padding: 2px 10px;
  border-radius: 999px;
  background: rgba(0, 0, 0, 0.42);
  color: #ffb4a2;
  font-size: 14px;
}

/* ===== 自己这一块 ===== */

/* 操作行在上、手牌独占一行在下。
   手牌必须整行：只占按钮旁边那一截的话它会偏到屏幕右边，
   牌一少就孤零零吊在中间偏右；整行之后才是「屏幕居中」。 */
.dt__mine {
  position: relative;
  z-index: 2;
  display: flex;
  flex: none;
  flex-direction: column;
  gap: 2px;
  /* 底部留 6px：手牌贴着屏幕底边会被系统手势条压住，
     但又不能像原来那样留 10px——那一截空出来能多露出一点牌面。 */
  padding: 0 16px calc(6px + env(safe-area-inset-bottom, 0px));
}

/* 观战：没有座位也没有手牌，按钮自己占一行，贴底。 */
.dt__mine.is-watch {
  padding-bottom: calc(12px + env(safe-area-inset-bottom, 0px));
}

/* 等待阶段的分享条：照台球大厅那条做——桌布绿的一整条，
   而不是又一颗和「邀请」长得一样的按钮。宽度收在 560：
   牌桌上横着铺满整屏会像一条横幅广告。 */
.dt__share {
  display: flex;
  align-items: center;
  gap: 10px;
  width: min(560px, 100%);
  margin: 0 auto 6px;
  padding: 9px 12px;
  text-align: left;
  color: #f2f8f4;
  background: linear-gradient(135deg, #0f6242 0%, #0b4f36 100%);
  border: 1px solid rgba(255, 255, 255, 0.12);
  border-radius: 12px;
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.14),
    0 2px 8px rgba(6, 42, 29, 0.18);
  cursor: pointer;
  transition:
    transform 0.15s,
    box-shadow 0.15s;
}

.dt__share:hover {
  transform: translateY(-1px);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.18),
    0 4px 12px rgba(6, 42, 29, 0.24);
}

.dt__share:active {
  transform: translateY(0);
}

/* 牌背方块：白底 + 一枚黑桃，和大厅那条同一个记号。 */
.dt__share-mark {
  display: flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  font-size: 17px;
  color: #b3222b;
  background: #fffdf5;
  border-radius: 5px;
  box-shadow:
    inset 0 0 0 1px rgba(0, 0, 0, 0.12),
    0 1px 3px rgba(0, 0, 0, 0.35);
}

.dt__share-text {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.dt__share-text strong {
  font-size: 14px;
  font-weight: 600;
}

.dt__share-text span {
  font-size: 12px;
  color: rgba(242, 248, 244, 0.72);
}

.dt__share-go {
  flex: none;
  padding: 5px 10px;
  font-size: 12px;
  font-weight: 600;
  color: #0b4f36;
  background: #f2f8f4;
  border-radius: 999px;
}

/* 自己的头像钉在操作行最左边，也就是屏幕左下角，比对手小一圈。
   用绝对定位而不是占一列：占一列会把中间那排按钮往右挤半个头像的宽度，
   永远做不到「屏幕正中」。
   底边对齐操作行底边（而不是垂直居中）：手牌紧贴着这一行，
   居中会让头像与名字压到最左边那张牌的点数上。 */
.dt__mine-seat {
  position: absolute;
  bottom: 0;
  left: 0;
}

.dt__hand {
  display: flex;
  align-items: flex-end;
  justify-content: center;
  min-width: 0;
  /* 高度由脚本按牌宽算（见 handBoxHeight），这里只留一个兜底值：
     首帧还没量到宽度时用它顶住，免得手牌把按钮顶上去。 */
  height: 156px;
  /* 不再额外留白：底部那块由 .dt__mine 统一收（4px），
     两处各留一点的话手牌会离屏幕底边空出一条明显的缝。 */
  padding-bottom: 0;
  /* 手牌区必须有这行：不然手机上横向滑选会先把页面滚起来。 */
  touch-action: none;
}

.dt__hand-card {
  display: flex;
  cursor: pointer;
}

.dt__hand-empty {
  color: rgba(244, 241, 230, 0.4);
  font-size: 14px;
}

/* ===== 操作区 ===== */

/* 按钮永远在屏幕正中：左右两侧不预留不对称的空白。
   左下角的头像与右下角的「倍数 + 聊天」都是绝对定位，
   它们不参与这一行的排布，也就不会把按钮挤偏。 */
.dt__actions {
  position: relative;
  /* 压在手牌之上：手牌的选中态会把牌抬起来，手牌区的高度已经为它留了位置，
     这一行再高一层是兜底——按钮永远不该被一张牌盖住。 */
  z-index: 3;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
  min-height: 54px;
  padding: 2px 8px;
}

/* 按钮组：读秒以它为锚（见 .dt__clock）。
   它自己仍然是居中的那一坨，绝对定位的读秒不参与排布，
   所以按钮永远不会因为多了个读秒而偏离屏幕中心。 */
.dt__btns {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
}

/* 自己的读秒：贴在最后一颗按钮右边 20px。
   按钮个数按阶段变（叫分四个、出牌三个），所以锚点必须是按钮组本身，
   不能按「屏幕中心 + 固定偏移」算——那样叫分那一排就会压上去。 */
.dt__clock {
  position: absolute;
  top: 50%;
  left: calc(100% + 20px);
  transform: translateY(-50%);
}

/* 右下角：倍数在左、聊天在右。倍数从顶栏挪下来之后，
   顶栏只剩房号与底牌，窄屏上不用再为它挤位置。
   这一层压在手牌上面：最右边那张被选中时会往上抬，
   抬起来的一个角会钻到倍数后面——牌是静态的，按钮不能动。 */
.dt__hud {
  position: absolute;
  right: 0;
  bottom: 0;
  z-index: 4;
  display: flex;
  align-items: center;
  gap: 8px;
}

.dt__mult {
  padding: 4px 10px;
  white-space: nowrap;
  border: 1px solid rgba(255, 214, 143, 0.3);
  border-radius: 999px;
  /* 实色底：半透明的话后面那张牌的白色会透出来，倍数看着像糊了。 */
  background: rgba(6, 32, 25, 0.94);
  color: rgba(255, 226, 168, 0.85);
  font-size: 12px;
}

.dt__mult b {
  margin-left: 2px;
  color: #ffd67a;
  font-size: 16px;
  font-weight: 700;
}

/* 聊天入口：一枚圆的「聊天」，钉在操作行最右端，也就是屏幕右下角。 */
.dt__chatfab {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  min-width: 46px;
  height: 38px;
  padding: 0 12px;
  border: 1px solid rgba(255, 214, 143, 0.38);
  border-radius: 999px;
  background: linear-gradient(180deg, rgba(255, 255, 255, 0.14) 0%, rgba(255, 255, 255, 0.05) 100%);
  color: #f4f1e6;
  font-size: 13px;
  cursor: pointer;
  transition:
    border-color 0.14s ease,
    transform 0.1s ease;
}

.dt__chatfab:hover {
  border-color: rgba(255, 214, 143, 0.85);
}

.dt__chatfab:active {
  transform: translateY(1px);
}

.dt__chatfab-icon {
  font-size: 15px;
  line-height: 1;
}

.dt__chatfab-text {
  line-height: 1;
}

.dt__btn {
  min-width: 104px;
  padding: 11px 24px;
  border: 1px solid rgba(255, 214, 143, 0.35);
  border-radius: 999px;
  background: linear-gradient(180deg, rgba(255, 255, 255, 0.1) 0%, rgba(255, 255, 255, 0.04) 100%);
  color: #f4f1e6;
  font-size: 16px;
  font-weight: 600;
  cursor: pointer;
  transition:
    transform 0.1s ease,
    border-color 0.14s ease,
    opacity 0.14s ease;
}

.dt__btn:hover:not(:disabled) {
  border-color: rgba(255, 214, 143, 0.85);
}

.dt__btn:active:not(:disabled) {
  transform: translateY(1px);
}

/* 主按钮：金色渐变 + 深棕字，整页唯一的高饱和块。
   牌桌上金色只用在「现在该按的那个」上，否则满屏都在抢视线。 */
.dt__btn--primary {
  border-color: #ffe2a8;
  background: linear-gradient(180deg, #ffe2a8 0%, #e8a93a 100%);
  color: #4a2c00;
}

.dt__btn--small {
  min-width: 0;
  padding: 6px 14px;
  font-size: 14px;
}

.dt__btn:disabled {
  border-color: rgba(255, 255, 255, 0.12);
  background: rgba(255, 255, 255, 0.05);
  color: rgba(244, 241, 230, 0.35);
  cursor: not-allowed;
}

.dt__wait {
  color: rgba(244, 241, 230, 0.6);
  font-size: 15px;
}

/* ===== 聊天 ===== */

.dt__chat {
  position: absolute;
  right: 12px;
  bottom: 62px;
  z-index: 5;
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: min(380px, calc(100vw - 20px));
  /* 横屏手机只有三百多像素高：面板必须有上限，否则表情 + 八条语录
     直接顶到屏幕外（实测 top 会跑到 -31）。上限之外那部分交给语录区滚动。
     高度按 dvh 算：iOS Safari 的 100vh 包含地址栏，用它当上限会多出一截。 */
  max-height: min(420px, calc(100dvh - 120px));
  padding: 12px;
  border: 1px solid rgba(255, 214, 143, 0.25);
  border-radius: 12px;
  background: rgba(6, 32, 25, 0.96);
  box-shadow: 0 12px 28px rgba(0, 0, 0, 0.45);
  transform: translateY(-8px);
}

/* 表情一行：十二个圆按钮，一行放不下就换行。
   尺寸按拇指算，比语录那几个胶囊稍大一点——表情是「随手戳」。 */
.dt__chat-emojis {
  display: flex;
  flex: none;
  flex-wrap: wrap;
  gap: 4px;
}

.dt__chat-emoji {
  width: 40px;
  height: 40px;
  padding: 0;
  border: 1px solid rgba(255, 214, 143, 0.16);
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.05);
  font-size: 23px;
  line-height: 1;
  cursor: pointer;
}

.dt__chat-emoji:hover {
  border-color: rgba(255, 214, 143, 0.6);
  background: rgba(255, 255, 255, 0.1);
}

/* 语录区：唯一可滚的一块。表情与输入框要一直看得见——
   滚走的输入框等于没有输入框。 */
.dt__chat-quick {
  display: flex;
  flex: 1;
  flex-wrap: wrap;
  align-content: flex-start;
  gap: 6px;
  min-height: 0;
  overflow-y: auto;
}

.dt__chat-quickbtn {
  padding: 7px 12px;
  border: 1px solid rgba(255, 214, 143, 0.2);
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.05);
  color: rgba(244, 241, 230, 0.88);
  font-size: 15px;
  line-height: 1.35;
  text-align: left;
  cursor: pointer;
}

.dt__chat-quickbtn:hover {
  border-color: rgba(255, 214, 143, 0.6);
  color: #ffe2a8;
}

.dt__chat-form {
  display: flex;
  gap: 6px;
}

.dt__chat-input {
  flex: 1;
  min-width: 0;
  padding: 9px 14px;
  border: 1px solid rgba(255, 214, 143, 0.2);
  border-radius: 999px;
  background: rgba(0, 0, 0, 0.28);
  color: #f4f1e6;
  /* 16px 是 iOS 的分水岭：小于它，聚焦输入框会被自动放大整页，
     键盘一收页面还停在放大状态，手牌就露不全了。 */
  font-size: 16px;
  outline: none;
}

.dt__chat-input:focus {
  border-color: rgba(255, 214, 143, 0.7);
}

/* ===== 结算与提示弹层 ===== */

.dt__mask {
  position: absolute;
  inset: 0;
  z-index: 8;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
  background: rgba(2, 14, 11, 0.74);
  backdrop-filter: blur(2px);
}

.dt__sheet {
  width: min(340px, 100%);
  padding: 18px 20px 16px;
  border: 1px solid rgba(255, 214, 143, 0.4);
  border-radius: 16px;
  background: linear-gradient(180deg, #0d4032 0%, #082a21 100%);
  box-shadow: 0 18px 40px rgba(0, 0, 0, 0.5);
  text-align: center;
}

.dt__sheet--slim {
  width: min(300px, 100%);
}

.dt__sheet-kind {
  color: rgba(255, 226, 168, 0.75);
  font-size: 13px;
  letter-spacing: 0.16em;
}

/* 胜负用国内习惯：赢红输绿。与台球结算、战绩列表是同一套。 */
.dt__sheet-result {
  margin-top: 6px;
  font-size: 26px;
  font-weight: 700;
  letter-spacing: 0.04em;
}

.dt__sheet-result.is-win {
  color: #ff7a5c;
}

.dt__sheet-result.is-lose {
  color: #6fd3a0;
}

.dt__sheet-delta {
  margin-left: 10px;
  font-size: 21px;
}

.dt__sheet-facts {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 6px;
  margin: 12px 0 10px;
  padding: 0;
  list-style: none;
}

.dt__sheet-facts li {
  padding: 2px 9px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.07);
  color: rgba(244, 241, 230, 0.8);
  font-size: 13px;
}

.dt__sheet-facts li.is-strong {
  background: rgba(255, 214, 143, 0.16);
  color: #ffd67a;
  font-weight: 700;
}

.dt__sheet-rows {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin-bottom: 14px;
  padding-top: 10px;
  border-top: 1px solid rgba(255, 255, 255, 0.08);
}

.dt__sheet-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 15px;
}

.dt__sheet-name {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  overflow: hidden;
  color: rgba(244, 241, 230, 0.86);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dt__sheet-name em {
  padding: 0 5px;
  border-radius: 4px;
  background: rgba(255, 214, 143, 0.18);
  color: #ffd67a;
  font-size: 11px;
  font-style: normal;
}

.dt__sheet-name em.is-me {
  background: rgba(255, 255, 255, 0.12);
  color: rgba(244, 241, 230, 0.8);
}

.dt__sheet-change.is-win {
  color: #ff7a5c;
  font-weight: 700;
}

.dt__sheet-change.is-lose {
  color: #6fd3a0;
  font-weight: 700;
}

.dt__sheet-actions {
  display: flex;
  justify-content: center;
  gap: 10px;
}

/* ===== 过渡 ===== */

.dt-fade-enter-active,
.dt-fade-leave-active {
  transition: opacity 0.16s ease;
}

.dt-fade-enter-from,
.dt-fade-leave-to {
  opacity: 0;
}

/* ===== 竖屏提示 ===== */

.dt__rotate {
  position: absolute;
  inset: 0;
  z-index: 9;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 24px;
  background: radial-gradient(circle at 50% 38%, #0d4b39 0%, #041c16 100%);
  text-align: center;
}

/* 一个会转过去的手机轮廓。比一张静态图更能说明「要横过来」。 */
.dt__rotate-phone {
  position: relative;
  width: 58px;
  height: 96px;
  border: 3px solid rgba(255, 214, 143, 0.85);
  border-radius: 12px;
  animation: dt-tilt 1.8s ease-in-out infinite;
}

.dt__rotate-screen {
  position: absolute;
  inset: 6px;
  border-radius: 6px;
  background: rgba(255, 214, 143, 0.16);
}

@keyframes dt-tilt {
  0%,
  24% {
    transform: rotate(0deg);
  }
  60%,
  100% {
    transform: rotate(-90deg);
  }
}

.dt__rotate-title {
  margin-top: 6px;
  color: #ffd67a;
  font-size: 19px;
  font-weight: 700;
}

.dt__rotate-tip {
  max-width: 280px;
  color: rgba(244, 241, 230, 0.72);
  font-size: 14px;
  line-height: 1.6;
}

.dt__rotate-sub {
  color: rgba(244, 241, 230, 0.42);
  font-size: 12px;
}

/* ===== 横屏手机 ===== */
/* 高度只有三百多像素：顶栏、手牌、按钮各收一档，
   否则中间的牌桌会被压成一条缝。座位也一起收小——
   头像 52 加两行字在这点高度里会占掉六成。 */
@media (max-height: 520px) and (orientation: landscape) {
  .dt__bar {
    padding: 6px 12px;
  }

  .dt__back {
    width: 32px;
    height: 32px;
  }

  .dt__meta {
    font-size: 12px;
  }

  /* 高度由脚本按牌宽算（见 handBoxHeight），这里只收底部留白。 */
  .dt__hand {
    padding-bottom: 0;
  }

  .dt__arena {
    --dt-play-w: 44px;
    padding: 0 8px;
  }

  /* 四人局：中间要同时放对家与自己两手牌，牌再小一档才塞得下。 */
  .dt__arena.is-quad {
    --dt-play-w: 34px;
  }

  /* 顶栏在这一档要同时放房号、底牌、人数胶囊与两颗按钮，收一档才不换行。 */
  .dt__seats {
    gap: 2px;
    margin-right: 0;
  }

  .dt__seat-btn {
    padding: 2px 7px;
    font-size: 12px;
  }

  /* 横屏（手机横过来）没有纵向余量：左右两家还贴回顶栏，
     要一起把基础样式里的垂直居中抵消掉，否则会被抬上去半截。 */
  .dt__cell--left,
  .dt__cell--right {
    top: 2%;
    transform: none;
  }

  .dt__cell--top {
    top: 0;
  }

  /* 横屏只收尺寸，不再给自己单独设更小的头像：三个人的头像要一样大，
     尺寸统一由这一处控制。 */
  .dt__arena :deep(.ds__avatar) {
    width: 44px;
    height: 44px;
    font-size: 19px;
  }

  .dt__arena :deep(.ds__count) {
    width: 26px;
    height: 36px;
    font-size: 16px;
  }

  .dt__arena :deep(.ds__top) {
    gap: 8px;
  }

  .dt__arena :deep(.ds__name) {
    font-size: 12px;
  }

  /* 横屏的桌面只有一百多像素高：左右两家的牌带还回到「半屏正中、
     贴到 24%」的老位置，否则会撞上自己出的那手。 */
  .dt__play--left,
  .dt__play--right {
    top: 24%;
    left: 2%;
    right: 2%;
    width: 46%;
  }

  /* 状态文字提到 26%：横屏没有「牌在下、字居中」的余量，
     字放中间会被左右两条牌带夹住。 */
  .dt__status {
    top: 26%;
    gap: 3px;
  }

  .dt__play--me {
    top: 58%;
  }

  /* 四人局对家那手与自己这手都在正中：一上一下错开。
     对家座位再收小一圈（它后面还要挂一手牌），
     36% 与 58% 是量出来的：844×390 下两条牌带各 1.4×30 高，正好不打架。 */
  .dt__arena.is-quad :deep(.ds__avatar) {
    width: 38px;
    height: 38px;
    font-size: 16px;
  }

  .dt__arena.is-quad :deep(.ds__count) {
    width: 24px;
    height: 32px;
    font-size: 14px;
  }

  .dt__arena.is-quad :deep(.ds__name) {
    font-size: 10px;
  }

  .dt__arena.is-quad .dt__play--top {
    top: 36%;
  }

  /* 四人局对家那手压在 36%，自己这手还是 58%，两者错开一条牌带。 */
  .dt__arena.is-quad .dt__play--me {
    top: 58%;
  }

  .dt__btn {
    min-width: 84px;
    padding: 7px 16px;
    font-size: 15px;
  }

  .dt__actions {
    min-height: 42px;
    padding: 2px 6px;
  }

  .dt__chatfab {
    height: 32px;
    min-width: 40px;
    padding: 0 10px;
  }

  .dt__mult {
    padding: 3px 8px;
    font-size: 11px;
  }

  .dt__mult b {
    font-size: 14px;
  }

  /* 面板在矮屏上要再收一档：三行表情、八条语录，不压下去就会顶到顶栏上。 */
  .dt__chat {
    bottom: 56px;
    max-height: calc(100vh - 118px);
    padding: 8px;
  }

  .dt__chat-emoji {
    width: 30px;
    height: 30px;
    font-size: 17px;
  }

  .dt__mine {
    padding: 0 10px 8px;
  }

  .dt__tip {
    font-size: 13px;
  }

  .dt__arena::before {
    height: 82%;
  }
}

/* ===== 窄屏 ===== */

@media (max-width: 560px) {
  .dt__bottom-label {
    display: none;
  }

  /* 窄屏顶栏挤不下「房号 448108」与「第 2 局」：
     房号只留数字，局数收起来。房号本来就能念，少两个字不影响。 */
  .dt__code-label,
  .dt__round {
    display: none;
  }

  .dt__chatbtn {
    padding: 5px 10px;
  }

  /* 三百多像素宽放不下「头像 + 名字 + 三个按钮」：
     自己的名字收起来，头像只留一个圆，按钮压在正中。 */
  .dt__mine-seat :deep(.ds__info) {
    display: none;
  }

  .dt__mine-seat {
    left: -4px;
  }

  /* 倍数与「聊天」两个字也收掉：留着就会压到「出牌」上。 */
  .dt__mult {
    display: none;
  }

  .dt__chatfab {
    min-width: 40px;
    padding: 0;
  }

  .dt__chatfab-text {
    display: none;
  }

  .dt__btn {
    min-width: 78px;
    padding: 9px 14px;
    font-size: 15px;
  }

  .dt__cell--left {
    left: 2px;
  }

  .dt__cell--right {
    right: 2px;
  }

  /* 窄屏的桌面更矮，两条牌带再往上收一点，别贴到自己的牌上。
     左右边距沿用基础样式的 14%，那点空间正好够座位卡。 */
  .dt__play--left,
  .dt__play--right {
    top: 28%;
  }

  /* 窄屏上按钮左右已经没有空位放读秒：挪到按钮行的正上方，
     居中对齐。不挡按钮，也不占两侧。 */
  .dt__clock {
    top: auto;
    bottom: 100%;
    left: 50%;
    margin-bottom: 4px;
    transform: translateX(-50%);
  }

  .dt__status {
    top: 48%;
  }

  .dt__play--me {
    top: 60%;
  }

  .dt__hand {
    width: 100%;
  }

  .dt__sheet {
    padding: 14px 16px 12px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .dt-fade-enter-active,
  .dt-fade-leave-active,
  .dt__btn {
    transition: none;
  }
}
</style>
