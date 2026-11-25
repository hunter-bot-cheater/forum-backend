<template>
  <!-- 一张牌。牌面全部用 CSS 画，不引图片：
       整套 54 张要是做成雪碧图，改一个字号就得重新导一遍，
       而这里只靠一个 --dc-w 就能整副牌一起缩放。 -->
  <div
    class="dc"
    :class="[
      'dc--' + size,
      {
        'is-red': red,
        'is-selected': selected,
        'is-dim': dim,
        'is-back': back,
      },
    ]"
  >
    <template v-if="back">
      <div class="dc__back">
        <span class="dc__back-mark">斗</span>
      </div>
    </template>

    <template v-else-if="card">
      <!-- 大小王没有花色，画法与普通牌不同：角上是大小，中间一个大「王」。
           中间只留一个字，不叠英文与圆环——牌宽只有几十像素，
           每多一层装饰就多一层糊在一起的字。 -->
      <template v-if="joker">
        <span class="dc__corner">
          {{ label }}
          <i>王</i>
        </span>
        <span class="dc__joker">
          <span class="dc__joker-word">王</span>
        </span>
      </template>

      <template v-else>
        <span class="dc__corner">
          {{ label }}
          <i>{{ mark }}</i>
        </span>
        <span class="dc__pip">{{ mark }}</span>
      </template>
    </template>
  </div>
</template>

<script setup lang="ts">
// 牌面组件。只负责「长什么样」，选中与否由外部传进来：
// 选牌是一组下标，放在组件内部会让父组件拿不到当前选了哪几张。
import { computed } from 'vue'
import type { DdzCard } from '@/game/ddz/types'
import { isJoker, isRed, rankLabel, suitMark } from '@/game/ddz/cards'

const props = withDefaults(
  defineProps<{
    card?: DdzCard | null
    // back 画牌背。对手的手牌与叫分阶段的底牌都用它。
    back?: boolean
    size?: 'xs' | 'sm' | 'md' | 'lg'
    selected?: boolean
    // dim 用于「选中了别的牌」时把没选中的压暗一点，以及结算后置灰。
    dim?: boolean
  }>(),
  { card: null, back: false, size: 'md', selected: false, dim: false },
)

const label = computed(() => (props.card ? rankLabel(props.card.rank) : '?'))
const mark = computed(() => (props.card ? suitMark(props.card.suit) : ''))
const joker = computed(() => (props.card ? isJoker(props.card) : false))
const red = computed(() => (props.card ? isRed(props.card) : false))
</script>

<style scoped>
.dc {
  /* 整副牌的缩放只有一个旋钮：宽度。高度、圆角、字号全部按它推。 */
  --dc-w: 72px;
  position: relative;
  flex: none;
  width: var(--dc-w);
  height: calc(var(--dc-w) * 1.4);
  border-radius: calc(var(--dc-w) * 0.095);
  background: linear-gradient(160deg, #ffffff 0%, #f7f7f4 100%);
  box-shadow:
    0 1px 2px rgba(0, 0, 0, 0.35),
    0 3px 8px rgba(0, 0, 0, 0.18),
    inset 0 0 0 1px rgba(0, 0, 0, 0.08);
  color: #23272e;
  font-size: calc(var(--dc-w) * 0.3);
  line-height: 1;
  user-select: none;
  transition:
    transform 0.12s ease,
    box-shadow 0.12s ease,
    filter 0.12s ease;
}

.dc--xs {
  --dc-w: 30px;
}

.dc--sm {
  --dc-w: 50px;
}

.dc--lg {
  --dc-w: 96px;
}

.is-red {
  color: #d3382f;
}

/* 角上的点数与花色。竖排而不是横排：横排占了宽度，两副牌叠起来就看不清了。 */
.dc__corner {
  position: absolute;
  top: 5%;
  left: 7%;
  display: flex;
  flex-direction: column;
  align-items: center;
  font-size: 0.95em;
  font-weight: 700;
  letter-spacing: -0.02em;
}

.dc__corner i {
  margin-top: 0.06em;
  font-size: 0.8em;
  font-style: normal;
  font-weight: 400;
}

/* 中央的大花色压在右下：左上角留白给点数，中间给一眼认牌的花色。 */
.dc__pip {
  position: absolute;
  right: 8%;
  bottom: 5%;
  font-size: 1.55em;
  opacity: 0.92;
  line-height: 1;
}

/* 王：中央一个大字，后面垫一圈很淡的金光。
   没有图片可用，靠这一个字与背后的一点暖色把「这张牌不一样」说出来。 */
.dc__joker {
  position: absolute;
  inset: 11% 8% 8% 8%;
  display: flex;
  align-items: center;
  justify-content: center;
}

.dc__joker-word {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 1.85em;
  height: 1.85em;
  border-radius: 50%;
  background: radial-gradient(circle at 50% 42%, rgba(243, 227, 182, 0.95) 0%, rgba(243, 227, 182, 0.35) 62%, rgba(243, 227, 182, 0) 72%);
  font-size: 1.35em;
  font-weight: 700;
  line-height: 1;
}

/* 牌背：深红底 + 金色菱形暗纹，与桌布的墨绿形成对比。
   用 repeating-linear-gradient 画斜纹，不用图片也不用 SVG。 */
.dc__back {
  position: absolute;
  inset: 3%;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: calc(var(--dc-w) * 0.06);
  border: 1px solid rgba(255, 226, 168, 0.65);
  background-color: #8d1c1c;
  background-image:
    repeating-linear-gradient(45deg, rgba(255, 214, 143, 0.14) 0 2px, transparent 2px 7px),
    repeating-linear-gradient(-45deg, rgba(255, 214, 143, 0.14) 0 2px, transparent 2px 7px),
    radial-gradient(circle at 50% 45%, #b63030 0%, #7d1717 70%, #5c1010 100%);
}

.dc__back-mark {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 1.5em;
  height: 1.5em;
  border-radius: 50%;
  border: 0.06em solid rgba(255, 226, 168, 0.75);
  background: rgba(0, 0, 0, 0.18);
  color: #ffe2a8;
  font-size: 0.78em;
  font-weight: 700;
}

/* 选中：整张牌抬起来，抬得足够狠才一眼看得出来。
   父级会给一个负的左右间距，抬起来才不会被上下的牌挡住。
   抬 0.32 倍宽度：64 宽的牌抬 20 像素，牌桌上比 14 像素（0.22）明显得多；
   手牌区的盒子高度要按 1.4 + 0.32 倍宽留（见 table.vue 的 .dt__hand）。 */
.is-selected {
  transform: translateY(calc(var(--dc-w) * -0.32));
  box-shadow:
    0 2px 4px rgba(0, 0, 0, 0.3),
    0 10px 18px rgba(0, 0, 0, 0.3),
    0 0 0 2px #ffd67a,
    0 0 14px rgba(255, 214, 122, 0.55);
}

.is-dim {
  filter: brightness(0.82);
}

.is-back {
  background: #5c1010;
  box-shadow:
    0 1px 2px rgba(0, 0, 0, 0.4),
    0 3px 8px rgba(0, 0, 0, 0.22);
}
</style>
