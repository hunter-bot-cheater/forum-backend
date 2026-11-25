<template>
  <div class="dl">
    <header class="dl__head">
      <h1 class="dl__title">斗地主</h1>
      <p class="dl__sub">三个人一副牌：叫地主、亮底牌、先出完手牌的一方赢。人不够会自动补机器人。</p>
    </header>

    <div class="dl__grid">
      <!-- 开桌。人数是唯一要选的东西：座位不满就补机器人，
           所以这里不需要「要不要 AI」这个开关。 -->
      <section class="dl__card fs-card">
        <h2 class="dl__card-title">开一桌</h2>
        <p class="dl__hint">选人数，开好之后把房号发给朋友，进来点准备就能开局。</p>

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
        <h2 class="dl__card-title">进别人的桌</h2>
        <p class="dl__hint">输入朋友发来的六位房号，或者直接点他发的链接。</p>

        <form class="dl__join" @submit.prevent="onJoin">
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
            进入
          </button>
        </form>

        <p class="dl__tip">坐满了也能进去看：观战不占座位，牌是盖着的。</p>
      </section>
    </div>

    <section class="dl__rules fs-card">
      <h2 class="dl__card-title">规则速览</h2>
      <ul class="dl__rules-list">
        <li>叫分 1~3，必须一次比一次高；叫到 3 分直接坐庄，三个人都不叫就重新发牌。</li>
        <li>地主拿到底下三张牌并先出牌；手牌先出完的一方获胜，地主一个人对两个农民。</li>
        <li>每出一个炸弹或王炸翻一倍，春天（地主赢且两个农民一张没出）再翻一倍。</li>
        <li>每手 20 秒叫分、30 秒出牌，超时自动替你叫「不叫」或「不要」。</li>
      </ul>
    </section>
  </div>
</template>

<script setup lang="ts">
// 斗地主大厅：只有一个任务——把人送到牌桌边。
//
// 不做「在线列表邀请」：斗地主是三人局，从名单里逐个约人凑一桌，
// 比直接把房号发到群里慢得多。分享链接走 /ddz/join/:code，点开即进。
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { createDdzTable, joinDdzTable } from '@/api/ddz'

const route = useRoute()
const router = useRouter()

// 三个选项对应后端的 2/3/4 人房。2 人房开局会补一个机器人，
// 文案要说清楚，不然坐进来的人会以为自己掉进了一个 bug。
const SEAT_OPTIONS = [
  { seats: 3, title: '3 人', desc: '标准局' },
  { seats: 2, title: '2 人', desc: '补一个机器人' },
  { seats: 4, title: '4 人', desc: '两副牌' },
]

const seats = ref(3)
const codeInput = ref('')
const busy = ref(false)

// 分享链接里的房号。/ddz/join/123456 落在这个组件上，挂载时自动进桌。
const linkCode = computed(() => {
  const value = route.params.code
  if (typeof value === 'string') {
    return value
  }
  return ''
})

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

onMounted(() => {
  if (linkCode.value) {
    codeInput.value = linkCode.value
    void onJoin()
  }
})
</script>

<style scoped>
.dl {
  max-width: var(--fs-content-max);
  margin: 0 auto;
}

.dl__head {
  margin-bottom: 16px;
}

.dl__title {
  color: var(--fs-text-1);
  font-size: 20px;
  font-weight: 700;
  letter-spacing: 0.01em;
}

.dl__sub {
  margin-top: 4px;
  color: var(--fs-text-3);
  font-size: 13px;
}

.dl__grid {
  display: grid;
  grid-template-columns: minmax(0, 1.15fr) minmax(0, 1fr);
  gap: 16px;
  align-items: start;
}

.dl__card {
  padding: 18px 20px 20px;
}

.dl__card-title {
  color: var(--fs-text-1);
  font-size: 15px;
  font-weight: 600;
}

.dl__hint {
  margin-top: 4px;
  color: var(--fs-text-3);
  font-size: 12px;
}

/* 人数选择：三块等宽按钮，选中的一块用主色描边 + 浅底。
   不用 el-radio：这里每一项都有两行字，单选组撑不开。 */
.dl__seats {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
  margin: 14px 0 16px;
}

.dl__seat {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 10px 8px;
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
  font-size: 11px;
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

.dl__join {
  display: flex;
  gap: 8px;
  margin: 14px 0 10px;
}

.dl__join-input {
  flex: 1;
  min-width: 0;
  padding: 9px 12px;
  border: 1px solid var(--fs-line);
  border-radius: var(--fs-radius);
  color: var(--fs-text-1);
  font-size: 15px;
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

.dl__tip {
  color: var(--fs-text-3);
  font-size: 12px;
}

.dl__rules {
  margin-top: 16px;
  padding: 18px 20px 20px;
}

.dl__rules-list {
  margin: 10px 0 0;
  padding-left: 18px;
  color: var(--fs-text-2);
  font-size: 13px;
  line-height: 1.9;
}

/* 窄屏：两块卡片上下排，人数按钮不再挤成三列。 */
@media (max-width: 720px) {
  .dl__grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
