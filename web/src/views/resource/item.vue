<template>
  <div class="fs-container item">
    <router-link v-if="item" :to="'/resources/' + String(item.board_id)" class="item__back">
      ← {{ item.board_name }}
    </router-link>
    <router-link v-else to="/resources" class="item__back">← 全部板块</router-link>

    <div v-if="loading && !item" class="item__skeleton">
      <el-skeleton :rows="4" animated />
    </div>

    <template v-else-if="item">
      <div class="item__head">
        <span class="item__ext" :class="'is-' + extTone(item.ext)">{{ extLabel(item.ext) }}</span>
        <div class="item__intro">
          <h1 class="item__title">{{ item.title }}</h1>
          <div class="item__meta">
            <span>{{ item.uploader.name }}</span>
            <span class="item__dot">·</span>
            <span>{{ formatBytes(item.size) }}</span>
            <span class="item__dot">·</span>
            <span>{{ formatRelativeTime(item.created_at) }}</span>
            <span class="item__dot">·</span>
            <span>{{ item.download_count }} 次下载</span>
          </div>
        </div>
        <div class="item__acts">
          <el-button type="primary" :icon="Download" @click="download">下载</el-button>
          <el-button v-if="canDelete" :icon="Delete" class="item__danger" @click="remove">删除</el-button>
        </div>
      </div>

      <p v-if="item.description" class="item__desc">{{ item.description }}</p>

      <!-- 预览区。
           图片、PDF、Office 直接在页面里看：课件大多数是 PDF/PPT，
           先下载再打开要多两步，而这里只是「扫一眼是不是我要的那份」。
           Office 走浏览器内解析（见 components/OfficePreview.vue），
           还原度是近似的，页面里已经写清楚了。
           其余格式（zip、xls、老版 doc/ppt）浏览器打不开，就给一个明确的说明
           + 下载按钮，不要留一块空白让人以为加载失败。 -->
      <el-card shadow="never" class="item__viewer" :body-style="{ padding: '0' }">
        <div v-if="kind === 'image'" class="item__image">
          <img :src="fileURL" :alt="item.title" />
        </div>

        <div v-else-if="kind === 'pdf'" class="item__pdf">
          <!-- 工具条放在 iframe 上面而不是下面：浏览器没有内置 PDF 阅读器时
               （部分企业版、精简版 Chrome、安卓上的某些定制浏览器），
               iframe 里是一整块灰底，底下的提示会被顶出首屏，
               人会以为文件坏了。放在上面就永远看得见。 -->
          <div class="item__pdf-bar">
            <span class="item__pdf-hint">浏览器内置预览加载不出来时，点这里：</span>
            <a :href="fileURL" target="_blank" rel="noopener">新窗口打开</a>
            <a :href="resourceFileUrl(item.id, true)">下载</a>
          </div>
          <iframe :src="fileURL" :title="item.title" />
        </div>

        <OfficePreview
          v-else-if="kind === 'office' && officeFlavor(item.ext)"
          :url="fileURL"
          :download-url="resourceFileUrl(item.id, true)"
          :ext="item.ext"
          :size="item.size"
        />

        <div v-else-if="kind === 'text'" class="item__text">
          <p v-if="textState === 'loading'" class="item__text-hint">正在读取…</p>
          <p v-else-if="textState === 'error'" class="item__text-hint">
            这份文本没能读出来，点上面的「下载」用记事本打开。
          </p>
          <template v-else>
            <pre class="item__text-body">{{ textBody }}</pre>
            <p v-if="textCut" class="item__text-hint">
              文件较长，只显示了前 20 万字符，完整内容请下载查看。
            </p>
          </template>
        </div>

        <el-empty v-else class="item__unsupported" :image-size="80" description="这个格式浏览器打不开，下载后查看">
          <el-button type="primary" :icon="Download" @click="download">下载文件</el-button>
        </el-empty>
      </el-card>
    </template>

    <el-empty v-else class="fs-card item__missing" description="这条资料不存在，可能已经被删除了" :image-size="96">
      <el-button @click="router.push('/resources')">返回全部板块</el-button>
    </el-empty>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, Download } from '@element-plus/icons-vue'
import {
  deleteResource,
  getBoard,
  getResource,
  resourceFileUrl,
  type Board,
  type Resource,
} from '@/api/resource'
import { useUserStore } from '@/store/modules/user'
import { formatBytes, formatRelativeTime } from '@/utils/format'
import OfficePreview from '@/components/OfficePreview.vue'
import { extLabel, extTone, officeFlavor, previewKind } from './filetype'

const props = defineProps<{ id: string }>()

const router = useRouter()
const user = useUserStore()

const item = ref<Resource | null>(null)
// board 只用来判断「我是不是板块创建者」以及给返回链接一个兜底。
// 资料详情里已经带了 board_name，但没带 board 的 owner。
const board = ref<Board | null>(null)
const loading = ref(false)

const itemID = computed(() => Number(props.id))
const kind = computed(() => previewKind(item.value?.preview ?? 'none'))
// 预览用直链，不带 dl：带 dl 会让服务端回 attachment，
// iframe 与 img 拿到 attachment 响应会直接触发下载，页面上什么都不显示。
const fileURL = computed(() => (item.value ? resourceFileUrl(item.value.id) : ''))

// 纯文本（txt / md）单独走一条：这两种文件不该为了「看一眼」触发下载。
// 200k 字符是显示上限——一份 30MB 的 txt 会把 <pre> 撑成一万多屏，
// 浏览器排版会直接卡住；超出部分提示下载。
const TEXT_LIMIT = 200_000
const textState = ref<'idle' | 'loading' | 'error' | 'done'>('idle')
const textBody = ref('')
const textCut = ref(false)
let textController: AbortController | null = null

async function loadText() {
  textController?.abort()
  textState.value = 'idle'
  textBody.value = ''
  textCut.value = false
  if (!item.value || kind.value !== 'text') {
    return
  }
  textController = new AbortController()
  textState.value = 'loading'
  try {
    const resp = await fetch(fileURL.value, { signal: textController.signal })
    if (!resp.ok) {
      throw new Error('读取失败：' + String(resp.status))
    }
    const raw = await resp.text()
    textCut.value = raw.length > TEXT_LIMIT
    textBody.value = textCut.value ? raw.slice(0, TEXT_LIMIT) : raw
    textState.value = 'done'
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') {
      return
    }
    textState.value = 'error'
  }
}

const canDelete = computed(() => {
  if (!item.value || !user.token) {
    return false
  }
  if (user.isAdmin) {
    return true
  }
  const me = user.profile?.id
  if (!me) {
    return false
  }
  return item.value.uploader.id === me || board.value?.owner.id === me
})

async function load() {
  if (!Number.isFinite(itemID.value) || itemID.value <= 0) {
    item.value = null
    return
  }
  loading.value = true
  try {
    item.value = await getResource(itemID.value)
    // 板块信息拿不到不该让整页失败：预览和下载都不需要它，
    // 只是「板块创建者能否删除」这个按钮会少一个分支。
    try {
      board.value = await getBoard(item.value.board_id)
    } catch {
      board.value = null
    }
  } catch {
    item.value = null
  } finally {
    loading.value = false
  }
  // 文本预览要再拉一次文件内容，跟着详情一起触发，但它失败不影响整页。
  void loadText()
}

function download() {
  if (!item.value) {
    return
  }
  // 用 location.assign 而不是 window.open：
  // 拦截弹窗的浏览器会把 window.open 当广告拦掉，而下载是用户主动点的。
  window.location.assign(resourceFileUrl(item.value.id, true))
  // 下载数加一由服务端记账，这里只把本地数字也加一，
  // 避免用户下载完立刻看到「0 次下载」以为自己没点到。
  item.value.download_count += 1
}

async function remove() {
  if (!item.value) {
    return
  }
  try {
    await ElMessageBox.confirm('删除后这条资料就不再出现在板块里了，确定删除吗？', '删除资料', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  const boardID = item.value.board_id
  try {
    await deleteResource(item.value.id)
    ElMessage.success('已删除')
    void router.replace('/resources/' + String(boardID))
  } catch {
    // 403 / 404 由拦截器提示。
  }
}

watch(
  () => props.id,
  () => {
    item.value = null
    board.value = null
    void load()
  },
)

onMounted(() => {
  void load()
})

onBeforeUnmount(() => {
  textController?.abort()
})
</script>

<style scoped>
/* 与板块页、资料列表共用同一个内容宽度：
   从板块里点进一份资料时，标题和卡片不该左右各缩一截。 */

.item__back {
  display: inline-block;
  margin-bottom: 10px;
  font-size: 13px;
  color: var(--fs-text-3);
}

.item__back:hover {
  color: var(--fs-primary);
}

.item__skeleton {
  padding: 20px;
  background: var(--fs-surface);
  border-radius: var(--fs-radius-lg);
}

.item__head {
  display: flex;
  align-items: flex-start;
  gap: 14px;
  padding: 0 2px;
}

.item__ext {
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 48px;
  height: 48px;
  margin-top: 2px;
  font-size: 11px;
  font-weight: 700;
  border-radius: var(--fs-radius);
  color: var(--fs-text-2);
  background: var(--fs-line-soft);
}

.item__ext.is-doc {
  color: #c0392b;
  background: #fdeceb;
}

.item__ext.is-image {
  color: #1d7a4c;
  background: #e8f6ee;
}

.item__ext.is-zip {
  color: #8a6d1d;
  background: #fbf3dd;
}

.item__intro {
  flex: 1;
  min-width: 0;
}

.item__title {
  font-size: 22px;
  font-weight: 700;
  line-height: 1.35;
  color: var(--fs-text-1);
  overflow-wrap: anywhere;
}

.item__meta {
  margin-top: 6px;
  font-size: 12px;
  color: var(--fs-text-3);
}

.item__dot {
  margin: 0 5px;
}

.item__acts {
  flex: none;
  display: flex;
  gap: 8px;
}

.item__danger {
  color: var(--fs-like);
}

.item__desc {
  margin: 14px 2px 0;
  font-size: 14px;
  line-height: 1.7;
  color: var(--fs-text-2);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.item__viewer {
  margin-top: 16px;
  border: none;
  border-radius: var(--fs-radius-lg);
  overflow: hidden;
}

.item__image {
  display: flex;
  justify-content: center;
  padding: 16px;
  background: var(--fs-surface-hover);
}

/* 图片限高：一张手机截图原图 3000px 高，铺满会把正文顶到十万八千里外。
   宽度自适应，但不超过容器。 */
.item__image img {
  max-width: 100%;
  max-height: 72vh;
  border-radius: var(--fs-radius);
  object-fit: contain;
}

.item__pdf iframe {
  display: block;
  width: 100%;
  /* 72vh 让 PDF 一屏能看到大半页，又不至于把「返回」挤出视口。 */
  height: 72vh;
  border: none;
  background: var(--fs-surface-hover);
}

.item__pdf-bar {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 8px 14px;
  font-size: 12px;
  color: var(--fs-text-3);
  border-bottom: 1px solid var(--fs-line-soft);
}

.item__pdf-hint {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.item__pdf-bar a {
  flex: none;
  color: var(--fs-primary);
}

.item__text {
  padding: 14px 16px 16px;
}

/* 文本按原样保留换行与缩进：md / txt 里的代码块、表格对齐全靠空格，
   一旦折行重排就读不出层次了。横向允许滚动，别硬折。 */
.item__text-body {
  margin: 0;
  overflow-x: auto;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, 'Liberation Mono', monospace;
  font-size: 13px;
  line-height: 1.75;
  color: var(--fs-text-1);
  white-space: pre-wrap;
  word-break: break-word;
}

.item__text-hint {
  margin: 10px 0 0;
  font-size: 12px;
  color: var(--fs-text-3);
}

.item__unsupported {
  padding: 32px 0;
}

.item__missing {
  padding: 40px 0;
  border-radius: var(--fs-radius-lg);
}

@media (max-width: 720px) {
  .item__head {
    flex-wrap: wrap;
  }

  .item__acts {
    width: 100%;
    justify-content: flex-end;
  }

  .item__pdf iframe {
    /* 手机竖屏下 72vh 只剩半页 PDF，再高又会把下载按钮推出屏幕。
       给 60vh，剩下的交给「在新窗口打开」。 */
    height: 60vh;
  }
}
</style>
