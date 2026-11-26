<template>
  <!-- 一个座位：头像 + 名字 + 剩几张 + 地主标记 + 读秒 + 聊天气泡。
       对手与自己在用同一个组件，靠 is-me 只改尺寸，不改结构：
       两种结构会让「剩几张」在两处各写一遍，早晚对不上。 -->
  <div
    class="ds"
    :class="{
      'is-active': active,
      'is-me': isMe,
      'is-empty': !taken,
      'is-offline': offline,
      'is-from-left': from === 'left',
      'is-from-right': from === 'right',
      'is-from-top': from === 'top',
    }"
    :style="{ '--ds-hue': hue }"
  >
    <div class="ds__avatar">
      <span class="ds__initial">{{ initial }}</span>

      <!-- 读秒环压在头像外面，从 12 点顺时针走完一圈。
           用 SVG 而不是 conic-gradient：圆环要描边露出来才有「计时」的感觉，
           conic-gradient 只能画实心扇形。 -->
      <svg v-if="active && totalMs > 0" class="ds__ring" viewBox="0 0 100 100" aria-hidden="true">
        <circle class="ds__ring-bg" cx="50" cy="50" r="46" />
        <circle
          class="ds__ring-fg"
          cx="50"
          cy="50"
          r="46"
          :stroke-dasharray="CIRCUMFERENCE"
          :stroke-dashoffset="offset"
        />
      </svg>

      <span v-if="active && totalMs > 0" class="ds__secs">{{ secs }}</span>
    </div>

    <div class="ds__info">
      <span class="ds__name">{{ name }}</span>
      <span class="ds__meta">
        <!-- 只标地主。另外两家按规则必然都是农民，多贴一个「农民」不区分任何东西，
             反而在叫地主之前就把身份写死了（那会儿谁都还不是）。 -->
        <span v-if="landlord" class="ds__badge ds__badge--landlord">地主</span>
        <!-- 发牌之前张数是 0，「剩 0 张」这种字只会让人以为出错了。 -->
        <span v-if="player && player.count > 0" class="ds__count">剩 {{ player.count }} 张</span>
        <span v-if="player && player.bot" class="ds__flag">机器人</span>
        <span v-if="offline" class="ds__flag ds__flag--warn">离线</span>
      </span>
    </div>

    <!-- 牌背：对手还剩多少张，用一叠牌画出来。
         张数越多叠得越紧（17 张时只露一条边，看着就是厚厚一把），
         牌少的时候自动摊开，最后几张能一张一张数清——排布由 backStack 算。
         张数文字保留在左边：它给的是精确值，这一叠给的是「大概多少」的直觉。
         自己的座位不画：手牌就在下面摊着，再画一叠纯属占地方。 -->
    <div v-if="deck.width > 0 && !isMe" class="ds__deck" :style="{ width: deck.width + 'px' }" aria-hidden="true">
      <DdzCard
        v-for="index in (player?.count ?? 0)"
        :key="index"
        class="ds__back"
        back
        size="xs"
        :style="{ left: (index - 1) * deck.step + 'px', '--dc-w': BACK_WIDTH + 'px' }"
      />
    </div>

    <Transition name="ds-pop">
      <div v-if="note" class="ds__note">{{ note }}</div>
    </Transition>

    <Transition name="ds-bubble-pop">
      <div v-if="bubble" class="ds__bubble" :class="{ 'is-emoji': emojiOnly }">{{ bubble }}</div>
    </Transition>
  </div>
</template>

<script setup lang="ts">
// 座位卡。只做展示，不发任何请求：
// 「你能不能准备、能不能出牌」由牌桌页按阶段判断，组件不该知道规则。
import { computed } from 'vue'
import DdzCard from '@/components/ddz/DdzCard.vue'
import { backStack } from '@/game/ddz/cards'
import type { DdzPlayer } from '@/game/ddz/types'

// 牌背宽度：20px 的牌 28 高，正好压在座位右侧不抢视线。
const BACK_WIDTH = 20

const props = withDefaults(
  defineProps<{
    player: DdzPlayer | null
    seat: number
    // active 表示轮到他，画读秒环。
    active?: boolean
    // remainMs / totalMs 是本手的剩余与总时长，用来算环的比例。
    remainMs?: number
    totalMs?: number
    isMe?: boolean
    // note 是座位旁的一行短标注：叫了几分、是否已准备。
    note?: string
    // bubble 是聊天气泡，几秒后由父级清掉。
    bubble?: string
    // from 是这张座位卡在牌桌上的位置。气泡按它决定朝哪边长：
    // 左家往右、右家往左、对家往下、自己往上，全都朝桌心说话。
    from?: 'left' | 'right' | 'top' | 'me'
  }>(),
  { active: false, remainMs: 0, totalMs: 0, isMe: false, note: '', bubble: '', from: 'me' },
)

// 圆周长按半径 46 算（viewBox 是 100×100），与模板里的 r 必须一致。
const CIRCUMFERENCE = 2 * Math.PI * 46

// 头像底色按座位号取色相：同一桌里三个人一眼能分开，
// 又不至于每次进入同一桌就换一套颜色。
const hue = computed(() => [8, 205, 145, 268][props.seat % 4])

// taken 表示这个座位真的坐了人。
//
// 服务端对空座位也发一条 PlayerView（只有 seat 与 bid=-1，user_id 为 0），
// 所以「player 不是 null」不等于「有人坐」。只判 null 的话空位会显示成
// 「玩家 / 离线」——看着像有人掉线走了，实际上是在等人进来。
const taken = computed(() => {
  if (!props.player) {
    return false
  }
  return props.player.user_id > 0 || props.player.bot
})

const name = computed(() => {
  if (!taken.value || !props.player) {
    return '空位'
  }
  return props.player.nickname || '玩家'
})

// 头像只放一个字：昵称可能很长，字号一缩就看不清了。
// 机器人用「机」，空位用问号。
const initial = computed(() => {
  if (!taken.value || !props.player) {
    return '?'
  }
  if (props.player.bot) {
    return '机'
  }
  return name.value.slice(0, 1)
})

const landlord = computed(() => props.player?.landlord === true)
const offline = computed(() => taken.value && !!props.player && !props.player.online && !props.player.bot)

// deck 是右侧那叠牌背的排布。没有手牌（准备阶段、观战）时宽度是 0，
// 模板用 width > 0 判断要不要画，不用再单独判一次阶段。
const deck = computed(() => backStack(props.player?.count ?? 0, BACK_WIDTH))

const secs = computed(() => Math.max(0, Math.ceil(props.remainMs / 1000)))

// emojiOnly 判断这条聊天是不是「只发了一个表情」。
// 表情也是文本，用同一套 17px 字号只有指甲盖大，放大成一张贴纸才看得见。
// 判据是「没有字母、数字、汉字」：表情与标点都不算字，一句话里只要有字就不放大。
const emojiOnly = computed(() => {
  const text = props.bubble
  if (!text) {
    return false
  }
  if (/[\p{L}\p{N}]/u.test(text)) {
    return false
  }
  return Array.from(text).length <= 4
})

// 剩余比例。夹在 0~1 之间：快照到得晚一点时 remainMs 可能比总时长还大，
// 不夹的话环会「倒着长」。
const ratio = computed(() => {
  if (props.totalMs <= 0) {
    return 0
  }
  const value = props.remainMs / props.totalMs
  if (value < 0) {
    return 0
  }
  if (value > 1) {
    return 1
  }
  return value
})

const offset = computed(() => CIRCUMFERENCE * (1 - ratio.value))
</script>

<style scoped>
.ds {
  position: relative;
  /* 抬一层：气泡会伸到出牌区上头，不抬的话会被后画的牌盖住半截。 */
  z-index: 3;
  display: flex;
  align-items: center;
  gap: 9px;
  min-width: 132px;
  padding: 6px 12px 6px 6px;
  border-radius: 999px;
  background: linear-gradient(180deg, rgba(9, 46, 38, 0.82) 0%, rgba(4, 28, 24, 0.9) 100%);
  border: 1px solid rgba(255, 214, 143, 0.18);
  box-shadow: 0 6px 16px rgba(0, 0, 0, 0.28);
  transition:
    border-color 0.18s ease,
    box-shadow 0.18s ease;
}

/* 轮到他：整张卡亮一圈金边。牌桌上「该谁了」是最重要的一条信息，
   只在头像上加环不够，眼睛离开头像那一块就漏掉了。 */
.ds.is-active {
  border-color: rgba(255, 214, 143, 0.85);
  box-shadow:
    0 0 0 1px rgba(255, 214, 143, 0.35),
    0 0 18px rgba(255, 194, 82, 0.35),
    0 6px 16px rgba(0, 0, 0, 0.28);
}

.ds.is-empty {
  opacity: 0.55;
  border-style: dashed;
}

.ds.is-offline {
  opacity: 0.72;
}

.ds__avatar {
  position: relative;
  display: flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 44px;
  height: 44px;
  border-radius: 50%;
  background: radial-gradient(circle at 35% 30%, hsl(var(--ds-hue) 62% 58%) 0%, hsl(var(--ds-hue) 58% 38%) 100%);
  color: #fff;
  font-size: 18px;
  font-weight: 700;
  box-shadow: inset 0 0 0 1px rgba(255, 255, 255, 0.28);
}

.ds.is-me .ds__avatar {
  width: 46px;
  height: 46px;
  font-size: 19px;
}

.ds__ring {
  position: absolute;
  inset: -4px;
  width: calc(100% + 8px);
  height: calc(100% + 8px);
  transform: rotate(-90deg);
  /* 从 12 点开始走：SVG 的起点在 3 点，整体转 -90 度。 */
}

.ds__ring-bg,
.ds__ring-fg {
  fill: none;
  stroke-width: 7;
}

.ds__ring-bg {
  stroke: rgba(255, 255, 255, 0.16);
}

.ds__ring-fg {
  stroke: #ffc452;
  stroke-linecap: round;
  /* 偏移量由脚本算，这里只给过渡：每收到一条快照会跳一次，
     补一个短过渡让圈走得顺一点，而不是一格一格跳。 */
  transition: stroke-dashoffset 0.25s linear;
}

.ds__secs {
  position: absolute;
  right: -5px;
  bottom: -3px;
  min-width: 20px;
  height: 20px;
  padding: 0 4px;
  border-radius: 10px;
  background: #ffc452;
  color: #3b2405;
  font-size: 12px;
  font-weight: 700;
  line-height: 20px;
  text-align: center;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.4);
}

.ds__info {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
}

.ds__name {
  max-width: 88px;
  overflow: hidden;
  color: #f4f1e6;
  font-size: 13px;
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ds.is-me .ds__name {
  font-size: 14px;
}

.ds__meta {
  display: flex;
  align-items: center;
  gap: 4px;
  color: rgba(244, 241, 230, 0.62);
  font-size: 11px;
  white-space: nowrap;
}

.ds__badge {
  padding: 0 4px;
  border-radius: 4px;
  background: rgba(255, 255, 255, 0.12);
  color: rgba(244, 241, 230, 0.8);
  font-size: 10px;
  line-height: 15px;
}

.ds__badge--landlord {
  background: linear-gradient(180deg, #ffd67a 0%, #e8a93a 100%);
  color: #4a2c00;
  font-weight: 700;
}

.ds__flag {
  color: rgba(244, 241, 230, 0.5);
}

.ds__flag--warn {
  color: #ffb4a2;
}

/* 牌背那一叠。宽度由 backStack 算出来写在行内，这里只负责定位。 */
.ds__deck {
  position: relative;
  flex: none;
  height: 28px;
  margin-left: 1px;
}

.ds__back {
  position: absolute;
  top: 0;
}

/* 叫分 / 已准备这类短标注贴在座位右侧，不带箭头：
   它与聊天气泡的区别是「状态」和「说话」，混在一起会分不清哪句要回。 */
.ds__note {
  position: absolute;
  top: -9px;
  left: 50%;
  padding: 1px 7px;
  transform: translateX(-50%);
  border-radius: 999px;
  background: rgba(0, 0, 0, 0.55);
  color: #ffd67a;
  font-size: 12px;
  line-height: 18px;
  white-space: nowrap;
}

/* 气泡从座位左边缘往右长，不做水平居中。
   居中的话（left: 50% + translateX(-50%)）绝对定位的可用宽度只有
   「容器宽 - left」这几十像素，一句「17 张牌你能秒我？」会被折成三行。
   用 max-content 才能按内容撑开，再靠 max-width 兜住长句。
   字号与内边距这一版都放大了：原来 15px 缩在牌桌角上，一桌三个人
   各自一句，没人看得清说的是什么。 */
.ds__bubble {
  position: absolute;
  bottom: calc(100% + 10px);
  left: 0;
  width: max-content;
  max-width: min(320px, calc(100vw - 24px));
  padding: 11px 16px;
  border: 1px solid rgba(255, 214, 143, 0.9);
  border-radius: 12px;
  background: #fffdf5;
  color: #3d3222;
  font-size: 17px;
  font-weight: 600;
  line-height: 1.4;
  word-break: break-word;
  box-shadow:
    0 6px 20px rgba(0, 0, 0, 0.46),
    0 0 0 3px rgba(0, 0, 0, 0.16);
}

/* 只发一个表情时放大成贴纸。表情本身没有笔画粗细，
   跟一段话同字号会被当成一个错字。 */
.ds__bubble.is-emoji {
  padding: 6px 8px;
  font-size: 34px;
  line-height: 1.15;
}

/* 气泡的小尖角：用一个旋转的方块贴在底边左侧（对着头像），
   比 border 三角形好对齐。 */
.ds__bubble::after {
  position: absolute;
  top: 100%;
  left: 22px;
  width: 8px;
  height: 8px;
  margin-top: -4px;
  transform: rotate(45deg);
  background: #fffdf5;
  content: '';
}

/* 对手的气泡一律往「下」挂：三家都坐在牌桌的上半圈，
   往上长会顶进顶栏（实测右家的气泡正好压住全屏与退出两颗按钮，
   点都点不到）。往下长正好落在桌心，也就是视线本来就在的地方。 */

/* 右家：气泡从他座位右边往左长（朝桌心），尖角改到右边。
   默认的 left: 0 会让气泡一直伸到屏幕外去。 */
.ds.is-from-right .ds__bubble {
  right: 0;
  left: auto;
}

.ds.is-from-right .ds__bubble::after {
  right: 22px;
  left: auto;
}

.ds.is-from-left .ds__bubble,
.ds.is-from-right .ds__bubble,
.ds.is-from-top .ds__bubble {
  top: calc(100% + 8px);
  bottom: auto;
}

/* 尖角翻到上面，指着自己的头像。 */
.ds.is-from-left .ds__bubble::after,
.ds.is-from-right .ds__bubble::after,
.ds.is-from-top .ds__bubble::after {
  top: -4px;
  margin-top: 0;
}

.ds-pop-enter-active,
.ds-pop-leave-active,
.ds-bubble-pop-enter-active,
.ds-bubble-pop-leave-active {
  transition:
    opacity 0.16s ease,
    transform 0.16s ease;
}

/* 短标注是居中定位的（translateX(-50%)），气泡是左边定位的：
   两者的入场位移不一样，所以分成两个动画名，否则各自会跳一下。 */
.ds-pop-enter-from,
.ds-pop-leave-to {
  opacity: 0;
  transform: translateX(-50%) translateY(4px);
}

.ds-bubble-pop-enter-from,
.ds-bubble-pop-leave-to {
  opacity: 0;
  transform: translateY(4px);
}

/* 系统里关掉了动画的人不该看到任何过渡。 */
@media (prefers-reduced-motion: reduce) {
  .ds-pop-enter-active,
  .ds-pop-leave-active,
  .ds-bubble-pop-enter-active,
  .ds-bubble-pop-leave-active,
  .ds__ring-fg {
    transition: none;
  }
}
</style>
