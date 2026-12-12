<template>
  <div class="fs-container boards">
    <div class="fs-page-head boards__head">
      <div>
        <h1 class="fs-page-title">资料</h1>
        <!-- 副标题说清楚这块地方是干什么的：课件、试卷、实验报告。
             只写「资料」两个字的话，新用户不知道这里和「文章」有什么区别。 -->
        <p class="boards__sub">课件、试卷、实验报告。谁都能开板块，谁都能传，谁都能下载。</p>
      </div>
      <!-- 未登录不显示建板块按钮：点开表单填完才发现要登录，
           是最容易被放弃的一步。这里直接不给入口，游客先看别人传的东西。 -->
      <el-button v-if="user.token" type="primary" :icon="Plus" @click="openCreate">
        新建板块
      </el-button>
      <el-button v-else @click="goLogin">登录后建板块</el-button>
    </div>

    <!-- 跨板块搜索。
         板块里的搜索解决的是「我知道在这门课里，找那份课件」；
         这里解决的是「我记得传过、但忘了放在哪个板块」——后者才是常态，
         一个学期的资料会散在五六个板块里，逐个点进去搜是最累的用法。 -->
    <div class="boards__tools">
      <el-input
        v-model="draft"
        class="boards__search"
        :prefix-icon="Search"
        placeholder="在所有板块里搜资料标题"
        clearable
        @keyup.enter="applyNow"
        @clear="clearSearch"
      />
      <span v-if="keyword" class="boards__hint">
        找到 {{ searchTotal }} 份
      </span>
    </div>

    <!-- 搜索态与浏览态互斥：搜到东西时还摊着一张板块网格，
         用户会不知道下面列的是板块还是资料。 -->
    <template v-if="keyword">
      <div v-if="searching && results.length === 0" class="fs-card boards__loading">
        <el-skeleton :rows="4" animated />
      </div>

      <el-empty
        v-else-if="results.length === 0"
        class="fs-card boards__empty"
        :description="'没有标题含「' + keyword + '」的资料'"
        :image-size="96"
      >
        <p class="boards__empty-tip">搜索只匹配标题，试试更短的关键词</p>
        <el-button @click="clearSearch">返回全部板块</el-button>
      </el-empty>

      <template v-else>
        <div class="fs-card hits">
          <div v-for="r in results" :key="r.id" class="hit">
            <span class="hit__ext" :class="'is-' + extTone(r.ext)">{{ extLabel(r.ext) }}</span>
            <div class="hit__main">
              <router-link :to="'/resources/item/' + String(r.id)" class="hit__title">
                {{ r.title }}
              </router-link>
              <div class="hit__meta">
                <!-- 板块名做成链接：搜到之后最常接的下一步就是「进这个板块看看还有啥」，
                     不用再回上一层去找。 -->
                <router-link :to="'/resources/' + String(r.board_id)" class="hit__board">
                  {{ r.board_name || '未知板块' }}
                </router-link>
                <span class="hit__dot">·</span>
                <span>{{ r.uploader.name }}</span>
                <span class="hit__dot">·</span>
                <span>{{ formatBytes(r.size) }}</span>
                <span class="hit__dot">·</span>
                <span>{{ formatRelativeTime(r.created_at) }}</span>
              </div>
            </div>
            <a class="hit__dl" :href="resourceFileUrl(r.id, true)">下载</a>
          </div>
        </div>

        <div v-if="searchTotal > searchPageSize" class="boards__pager">
          <el-pagination
            background
            layout="prev, pager, next"
            :current-page="searchPage"
            :page-size="searchPageSize"
            :total="searchTotal"
            @current-change="onSearchPage"
          />
        </div>
      </template>
    </template>

    <template v-else>
      <!-- 首屏用骨架：板块卡片的轮廓和真实卡片一致，加载完不会有高度跳变。 -->
      <div v-if="loading && boards.length === 0" class="boards__grid">
        <el-card v-for="n in 6" :key="n" shadow="never" class="board-card" :body-style="{ padding: '18px 20px' }">
          <el-skeleton :rows="2" animated />
        </el-card>
      </div>

      <el-empty
        v-else-if="boards.length === 0"
        class="fs-card boards__empty"
        description="还没有板块，为你这门课开第一个吧"
        :image-size="96"
      >
        <el-button v-if="user.token" type="primary" @click="openCreate">新建板块</el-button>
        <el-button v-else @click="goLogin">登录后新建</el-button>
      </el-empty>

      <div v-else class="boards__grid">
        <router-link
          v-for="b in boards"
          :key="b.id"
          :to="'/resources/' + String(b.id)"
          class="board-card"
        >
          <div class="board-card__top">
            <span class="board-card__name">{{ b.name }}</span>
            <span class="board-card__count">{{ b.resource_count }} 份</span>
          </div>
          <!-- 说明最多两行：板块卡片的目的是「认出这是哪门课」，
               不是把课程简介全文摊开。 -->
          <p class="board-card__desc">{{ b.description || '还没有说明' }}</p>
          <div class="board-card__foot">
            <el-avatar :size="20" :src="b.owner.avatar_url || undefined" :style="{ backgroundColor: avatarColor(b.owner.name) }">
              {{ initials(b.owner.name) }}
            </el-avatar>
            <span class="board-card__owner">{{ b.owner.name }}</span>
            <span class="board-card__time">{{ formatRelativeTime(b.created_at) }}</span>
          </div>
        </router-link>
      </div>
    </template>

    <!-- 建板块弹窗。表单只收两个字段：名字和一句话说明。
         权限、可见性都不在这里选——当前规则是全站公开、登录可传，
         多一个下拉框只会让人以为「我设成私密别人就真看不到」。 -->
    <el-dialog
      v-model="createVisible"
      title="新建板块"
      :width="dialogWidth"
      :close-on-click-modal="false"
      @closed="resetForm"
    >
      <el-form label-position="top" @submit.prevent>
        <el-form-item label="板块名">
          <el-input
            v-model="form.name"
            maxlength="32"
            show-word-limit
            placeholder="例如：软件安全"
            @keyup.enter="submitCreate"
          />
        </el-form-item>
        <el-form-item label="一句话说明（选填）">
          <el-input
            v-model="form.description"
            type="textarea"
            :autosize="{ minRows: 2, maxRows: 4 }"
            maxlength="300"
            show-word-limit
            resize="none"
            placeholder="例如：课件、实验报告与往年试卷"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createVisible = false">取消</el-button>
        <el-button type="primary" :loading="creating" :disabled="form.name.trim() === ''" @click="submitCreate">
          创建
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Plus, Search } from '@element-plus/icons-vue'
import {
  createBoard,
  listBoards,
  resourceFileUrl,
  searchResources,
  type Board,
  type Resource,
} from '@/api/resource'
import { useUserStore } from '@/store/modules/user'
import { avatarColor } from '@/utils/avatar'
import { formatBytes, formatRelativeTime, initials } from '@/utils/format'
import { extLabel, extTone } from './filetype'

const router = useRouter()
const user = useUserStore()

const boards = ref<Board[]>([])
const loading = ref(false)
const createVisible = ref(false)
const creating = ref(false)
const form = reactive({ name: '', description: '' })

// 与上传弹窗同一套：min() 让窄屏自动收到视口宽度以内。
// 写死 440px 在 390px 手机上会溢出，关闭按钮直接跑到屏幕外。
const dialogWidth = 'min(440px, calc(100vw - 24px))'

// load 拉全部板块。失败时保留旧数据：拦截器已经弹过提示，
// 清空会让已经看到的板块突然消失，像被删了。
async function load() {
  loading.value = true
  try {
    const data = await listBoards()
    boards.value = data.list
  } catch {
    // 见上。
  } finally {
    loading.value = false
  }
}

/* ---------- 跨板块搜索 ---------- */

// draft 是输入框里的字，keyword 是「这一批结果对应哪个词」。
// 两个分开而不是直接拿 draft 去请求：用户还在打字时 draft 一直在变，
// 拿它当请求参数会让「结果」和「输入框」互相追着改，出现结果闪来闪去。
const draft = ref('')
const keyword = ref('')
const results = ref<Resource[]>([])
const searching = ref(false)
const searchPage = ref(1)
const searchTotal = ref(0)
const searchPageSize = 10

// 防抖 300ms：输入到一半就发请求不仅浪费，还会因为返回乱序把后面的结果盖掉。
// 按回车走 applyNow 立即触发，不用等这 300ms。
let debounceTimer = 0
// seq 只增不减，请求回来时对不上就丢掉。
// 删掉一个字再补上，两个请求同时在飞是常事，快的先回、慢的后回，
// 没有这个序号就会出现「显示的是上一个词的结果」。
let seq = 0

watch(draft, (value) => {
  window.clearTimeout(debounceTimer)
  const kw = value.trim()
  if (kw === '') {
    // 清空输入就该回到板块列表，而不是留着一屏旧结果。
    if (keyword.value !== '') {
      clearSearch()
    }
    return
  }
  debounceTimer = window.setTimeout(() => {
    applySearch(kw)
  }, 300)
})

// applyNow 是回车：跳过防抖。
function applyNow() {
  window.clearTimeout(debounceTimer)
  const kw = draft.value.trim()
  if (kw === '') {
    clearSearch()
    return
  }
  applySearch(kw)
}

function applySearch(kw: string) {
  keyword.value = kw
  void runSearch(1)
}

async function runSearch(page: number) {
  const kw = keyword.value
  if (kw === '') {
    return
  }
  const mine = ++seq
  searching.value = true
  searchPage.value = page
  try {
    const data = await searchResources(page, searchPageSize, kw)
    if (mine !== seq) {
      return
    }
    results.value = data.list
    searchTotal.value = data.total
  } catch {
    // 失败时保留上一批结果：清空会让人以为自己搜错了词。
  } finally {
    if (mine === seq) {
      searching.value = false
    }
  }
}

function onSearchPage(page: number) {
  void runSearch(page)
}

// clearSearch 收掉搜索态。seq++ 让在途请求的结果作废，
// 否则「清空之后过 200ms 突然又冒出一屏结果」。
function clearSearch() {
  keyword.value = ''
  results.value = []
  searchTotal.value = 0
  seq++
  if (draft.value !== '') {
    draft.value = ''
  }
}

onBeforeUnmount(() => {
  window.clearTimeout(debounceTimer)
})

function openCreate() {
  if (!user.token) {
    goLogin()
    return
  }
  createVisible.value = true
}

function goLogin() {
  void router.push({ path: '/login', query: { redirect: '/resources' } })
}

// resetForm 在关闭动画结束后清空，否则下次打开会看到上次没提交的内容。
function resetForm() {
  form.name = ''
  form.description = ''
}

async function submitCreate() {
  const name = form.name.trim()
  if (name === '') {
    return
  }
  creating.value = true
  try {
    const board = await createBoard(name, form.description.trim())
    createVisible.value = false
    ElMessage.success('板块已创建')
    // 直接进新板块：刚建完的板块里什么都没有，停在列表页只能看到一个空卡片，
    // 进去之后「传第一份资料」的入口就在眼前。
    void router.push('/resources/' + String(board.id))
  } catch {
    // 失败提示已由拦截器弹出，这里只负责把按钮的 loading 收回去。
  } finally {
    creating.value = false
  }
}

onMounted(() => {
  void load()
})
</script>

<style scoped>
/* 资料页与文章、热榜共用同一个内容宽度（.fs-container 的 --fs-content-max）。
   以前这里是 max-width: 980px：比文章列表窄 140px，居中之后整块内容
   连标题一起往中间挪了 70px，切一次标签页面就横跳一次。
   每页要几列是网格自己的事，页面外壳不该各定一个宽度。 */

/* 标题、字号、外边距由全局 .fs-page-head / .fs-page-title 给出，
   这里只剩本页独有的副标题间距。 */

.boards__sub {
  margin: 4px 0 0;
  font-size: 13px;
  color: var(--fs-text-3);
}

.boards__tools {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 16px;
  padding: 0 2px;
}

/* 搜索框不铺满：它只做一件事，拉成整行会像个表单第一项。
   380px 在手机上会被父级压到 100%，此时 max-width 不生效、也不会溢出。 */
.boards__search {
  max-width: 380px;
}

.boards__hint {
  font-size: 13px;
  color: var(--fs-text-3);
}

.boards__loading {
  padding: 20px 18px;
  border-radius: var(--fs-radius-lg);
}

.boards__empty-tip {
  margin: -8px 0 12px;
  font-size: 13px;
  color: var(--fs-text-3);
}

.boards__pager {
  display: flex;
  justify-content: center;
  margin-top: 16px;
}

/* 搜索结果与板块页的资料行同一套骨架：左侧类型方块、中间标题与元信息。
   结果里多一个「所属板块」的小胶囊——跨板块搜的时候，
   用户最想知道的就是「它在哪个板块里」。 */
.hits {
  padding: 4px 0;
}

.hit {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 18px;
}

/* 行间分割线用 + 而不是给每行加 border：最后一行不会多出一条压住卡片圆角。 */
.hit + .hit {
  border-top: 1px solid var(--fs-line-soft);
}

/* 滚动中由 scrollHover.ts 挂 is-hover 接管，见 utils/scrollHover.ts。 */
html:not(.is-scrolling) .hit:hover,
.hit.is-hover {
  background: var(--fs-surface-hover);
}

.hit__ext {
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 38px;
  height: 38px;
  border-radius: var(--fs-radius-sm);
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.02em;
  color: var(--fs-text-2);
  background: var(--fs-line-soft);
}

/* 三档色调与板块页保持一致，取的是全局变量（见 styles/index.css）。
   写死色值的话，改一处配色要翻两个页面。 */
.hit__ext.is-doc {
  color: var(--fs-ext-doc);
  background: var(--fs-ext-doc-bg);
}

.hit__ext.is-image {
  color: var(--fs-ext-image);
  background: var(--fs-ext-image-bg);
}

.hit__ext.is-zip {
  color: var(--fs-ext-zip);
  background: var(--fs-ext-zip-bg);
}

.hit__main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.hit__title {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 15px;
  color: var(--fs-text-1);
}

html:not(.is-scrolling) .hit:hover .hit__title,
.hit.is-hover .hit__title {
  color: var(--fs-primary);
}

.hit__meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--fs-text-3);
}

.hit__board {
  padding: 1px 8px;
  border-radius: 999px;
  background: var(--fs-primary-weak);
  color: var(--fs-primary);
  font-size: 12px;
}

.hit__board:hover {
  background: #dbe9ff;
}

.hit__dot {
  color: var(--fs-line);
}

.hit__dl {
  flex: none;
  font-size: 13px;
  color: var(--fs-primary);
}

.hit__dl:hover {
  color: var(--fs-primary-hover);
}

/* 固定三列 + 两档断点，而不是 auto-fill：
   auto-fill 的列数取决于容器宽度的小数计算，在不同缩放比下可能算出 3 列或 4 列，
   卡片宽度跟着跳，看起来像「同一页刷新两次排版变了」。
   minmax(0, 1fr) 的 0 是必需的：默认最小值是 auto，
   一个长板块名会把整列撑过容器宽度，页面出现横向滚动条。 */
.boards__grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
}

@media (max-width: 900px) {
  .boards__grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.board-card {
  display: flex;
  flex-direction: column;
  min-height: 132px;
  padding: 16px 18px;
  background: var(--fs-surface);
  border-radius: var(--fs-radius-lg);
  box-shadow: var(--fs-shadow-sm);
  transition: box-shadow 0.15s, transform 0.15s;
}

html:not(.is-scrolling) .board-card:hover,
.board-card.is-hover {
  box-shadow: var(--fs-shadow);
  transform: translateY(-1px);
}

.board-card__top {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 10px;
}

.board-card__name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 16px;
  font-weight: 600;
  color: var(--fs-text-1);
}

html:not(.is-scrolling) .board-card:hover .board-card__name,
.board-card.is-hover .board-card__name {
  color: var(--fs-primary);
}

/* 份数用弱色：它是辅助信息，和板块名抢注意力会让卡片看起来只有数字。 */
.board-card__count {
  flex: none;
  font-size: 12px;
  color: var(--fs-text-3);
}

.board-card__desc {
  flex: 1;
  margin: 8px 0 12px;
  font-size: 13px;
  line-height: 1.55;
  color: var(--fs-text-2);
  /* 两行截断：说明长短不一，不截的话卡片高度参差，
     网格的第二行会被最高的那张卡顶下去，整片看起来像没对齐。 */
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.board-card__foot {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  color: var(--fs-text-3);
}

.board-card__owner {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.board-card__time {
  margin-left: auto;
  flex: none;
}

.boards__empty {
  padding: 40px 0;
  border-radius: var(--fs-radius-lg);
}

@media (max-width: 720px) {
  .boards__head {
    align-items: center;
  }

  .boards__sub {
    /* 手机上副标题会占两行，把按钮挤到换行；直接只留标题。 */
    display: none;
  }

  .boards__grid {
    grid-template-columns: 1fr;
  }

  /* 手机上「找到 N 份」跟着搜索框走下一行，凑在一行会把输入框压到只剩一半。 */
  .boards__tools {
    flex-wrap: wrap;
    gap: 8px;
  }

  .hit {
    padding: 10px 14px;
    gap: 10px;
  }

  .hit__ext {
    width: 34px;
    height: 34px;
  }
}
</style>
