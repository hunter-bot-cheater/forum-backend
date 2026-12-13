<template>
  <div class="fs-container board">
    <!-- 返回用一条细链接而不是面包屑：这里只有两层，
         面包屑（资料 / 软件安全）会占掉一行，还在窄屏上折行。 -->
    <router-link to="/resources" class="board__back">← 全部板块</router-link>

    <div v-if="boardLoading && !board" class="board__head">
      <el-skeleton :rows="2" animated />
    </div>

    <template v-else-if="board">
      <div class="board__head">
        <div class="board__intro">
          <h1 class="board__name">{{ board.name }}</h1>
          <p v-if="board.description" class="board__desc">{{ board.description }}</p>
          <div class="board__meta">
            <span>{{ board.resource_count }} 份资料</span>
            <span class="board__dot">·</span>
            <span>{{ board.owner.name }} 创建于 {{ formatRelativeTime(board.created_at) }}</span>
          </div>
        </div>
        <el-button v-if="user.token" type="primary" :icon="Upload" @click="openUpload">
          上传资料
        </el-button>
        <el-button v-else @click="goLogin">登录后上传</el-button>
      </div>

      <div class="board__bar">
        <el-input
          v-model="draft"
          class="board__search"
          placeholder="搜索资料标题"
          :prefix-icon="Search"
          clearable
          @keyup.enter="applySearch"
          @clear="applySearch"
        />
        <!-- 搜索态要可见：列表突然变短又没提示，用户会以为资料丢了。 -->
        <button v-if="keyword" class="board__chip" @click="clearSearch">
          {{ keyword }}
          <el-icon><Close /></el-icon>
        </button>
      </div>

      <div v-if="listLoading && list.length === 0" class="board__loading">
        <el-skeleton :rows="5" animated />
      </div>

      <el-empty
        v-else-if="list.length === 0"
        class="fs-card board__empty"
        :description="emptyText"
        :image-size="88"
      >
        <el-button v-if="keyword" @click="clearSearch">清除搜索</el-button>
        <el-button v-else-if="user.token" type="primary" @click="openUpload">传第一份资料</el-button>
      </el-empty>

      <!-- 整张列表装进一张卡片，行之间用细分隔线。
           每条资料一张卡会让十份课件变成十块大白板，反而看不出是一组。 -->
      <el-card v-else shadow="never" class="board__card" :body-style="{ padding: '2px 0' }">
        <div v-for="item in list" :key="item.id" class="doc-row">
          <span class="doc-row__ext" :class="'is-' + extTone(item.ext)">{{ extLabel(item.ext) }}</span>

          <router-link :to="'/resources/item/' + String(item.id)" class="doc-row__main">
            <span class="doc-row__title">{{ item.title }}</span>
            <span v-if="item.description" class="doc-row__desc">{{ item.description }}</span>
            <span class="doc-row__meta">
              {{ item.uploader.name }}
              <span class="doc-row__dot">·</span>
              {{ formatBytes(item.size) }}
              <span class="doc-row__dot">·</span>
              {{ formatRelativeTime(item.created_at) }}
              <template v-if="item.download_count > 0">
                <span class="doc-row__dot">·</span>
                {{ item.download_count }} 次下载
              </template>
            </span>
          </router-link>

          <div class="doc-row__acts">
            <!-- 没有「预览」按钮：整行的标题本身就是进预览页的链接，
                 再放一个作用完全相同的按钮，一行里就有两个入口指向同一处。 -->
            <a class="doc-row__dl" :href="resourceFileUrl(item.id, true)">下载</a>
            <el-button
              v-if="canDelete(item)"
              text
              size="small"
              class="doc-row__danger"
              @click="remove(item)"
            >
              删除
            </el-button>
          </div>
        </div>
      </el-card>

      <div v-if="total > pageSize" class="board__pager">
        <el-pagination
          background
          layout="prev, pager, next"
          :current-page="page"
          :page-size="pageSize"
          :total="total"
          @current-change="onPage"
        />
      </div>
    </template>

    <el-empty v-else class="fs-card board__empty" description="这个板块不存在，可能已经被删除了" :image-size="96">
      <el-button @click="router.push('/resources')">返回全部板块</el-button>
    </el-empty>

    <!-- 上传弹窗。选文件（可多选、可一次拖进来一批）→ 预校验 → 排队传。
         三道校验的分工：这里挡「选错文件」（未等上传就提示）、
         服务端挡「内容是假的」，拦截器负责把服务端的 413/415 文案原样弹出来。
         批量时每个文件各有一行状态，失败的那几个留下来可以单独重试，
         不会因为第 7 个坏了就把前 6 个的成果一起丢掉。 -->
    <el-dialog
      v-model="uploadVisible"
      title="上传资料"
      :width="dialogWidth"
      :close-on-click-modal="false"
      :close-on-press-escape="!uploading"
      :show-close="!uploading"
      @closed="resetUpload"
    >
      <el-upload
        ref="uploadRef"
        drag
        multiple
        :auto-upload="false"
        :show-file-list="false"
        :on-change="onPick"
        accept=".pdf,.jpg,.jpeg,.png,.gif,.webp,.doc,.docx,.xls,.xlsx,.ppt,.pptx,.txt,.md,.zip"
      >
        <el-icon class="up__icon"><UploadFilled /></el-icon>
        <div class="up__text">把文件拖到这里，或<em>点击选择</em></div>
        <div class="up__hint">支持 PDF、图片、Office 文档、TXT、ZIP，单个不超过 30 MB，可一次选多个</div>
      </el-upload>

      <ul v-if="jobs.length" class="up__list">
        <li v-for="job in jobs" :key="job.id" class="up__item" :class="'is-' + job.status">
          <span class="doc-row__ext" :class="'is-' + extTone(fileExt(job.file.name))">
            {{ extLabel(fileExt(job.file.name)) }}
          </span>
          <div class="up__item-main">
            <div class="up__item-line">
              <span class="up__item-name" :title="job.file.name">{{ job.file.name }}</span>
              <span class="up__item-size">{{ formatBytes(job.file.size) }}</span>
            </div>
            <!-- 进度条只在「这一行正在传」时出现：批量时每行都有进度条的话，
                 满屏都在动，反而看不出还剩多少。 -->
            <el-progress
              v-if="job.status === 'uploading'"
              class="up__item-bar"
              :percentage="job.progress"
              :stroke-width="4"
              :show-text="false"
            />
            <p v-else-if="job.status === 'failed'" class="up__item-err">{{ job.error }}</p>
          </div>
          <span class="up__item-tag" :class="'is-' + job.status">{{ statusText(job) }}</span>
          <el-button
            v-if="!uploading && job.status !== 'uploading'"
            text
            size="small"
            class="up__item-x"
            title="从列表里移除"
            @click="removeJob(job.id)"
          >
            <el-icon><Close /></el-icon>
          </el-button>
        </li>
      </ul>

      <!-- 整批进度：传多个时，单行进度条看不出「这一批还剩几份」。 -->
      <div v-if="uploading && jobs.length > 1" class="up__overall">
        <el-progress :percentage="overallProgress" :stroke-width="6" :show-text="false" />
        <span class="up__overall-text">{{ doneCount }} / {{ jobs.length }} 份</span>
      </div>

      <el-form v-if="jobs.length" label-position="top" class="up__form">
        <!-- 只有一个文件时才问标题：一次传 8 份课件时，让人挨个想标题
             就是逼他要么乱填、要么放弃批量。多文件时标题按服务端规则取文件名。 -->
        <el-form-item v-if="jobs.length === 1" label="标题（选填，留空就用文件名）">
          <el-input v-model="form.title" maxlength="60" show-word-limit placeholder="例如：第 3 章 缓冲区溢出" />
        </el-form-item>
        <el-form-item :label="jobs.length > 1 ? '说明（选填，会写进这一批每一份）' : '说明（选填）'">
          <el-input
            v-model="form.description"
            type="textarea"
            :autosize="{ minRows: 2, maxRows: 3 }"
            maxlength="200"
            show-word-limit
            resize="none"
            placeholder="这份资料讲了什么、对应哪次作业"
          />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button v-if="uploading" @click="stopUpload">取消上传</el-button>
        <el-button v-else @click="uploadVisible = false">关闭</el-button>
        <el-button v-if="!uploading && failedCount > 0" type="warning" @click="retryUpload">
          重试 {{ failedCount }} 个
        </el-button>
        <el-button
          v-if="!uploading"
          type="primary"
          :disabled="pendingCount === 0"
          @click="startUpload"
        >
          {{ pendingCount > 1 ? '上传 ' + pendingCount + ' 个文件' : '上传' }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox, type UploadFile, type UploadInstance } from 'element-plus'
import { Close, Search, Upload, UploadFilled } from '@element-plus/icons-vue'
import {
  deleteResource,
  getBoard,
  listResources,
  resourceFileUrl,
  uploadResource,
  type Board,
  type Resource,
} from '@/api/resource'
import { useUploadQueue, type UploadJob } from '@/composables/uploadQueue'
import { useUserStore } from '@/store/modules/user'
import { formatBytes, formatRelativeTime } from '@/utils/format'
import { extLabel, extTone, fileExt } from './filetype'

const props = defineProps<{ id: string }>()

const router = useRouter()
const user = useUserStore()

const boardID = computed(() => Number(props.id))

const board = ref<Board | null>(null)
const boardLoading = ref(false)

const list = ref<Resource[]>([])
const listLoading = ref(false)
const total = ref(0)
const page = ref(1)
// 每页 10 条与后端默认值一致。列表行比文章卡片矮，10 行正好一屏。
const pageSize = 10
const draft = ref('')
const keyword = ref('')

const uploadVisible = ref(false)
const uploadRef = ref<UploadInstance>()
const form = reactive({ title: '', description: '' })

// 批量上传队列（并发、逐文件状态、取消、重试）在 composable 里，
// 页面只负责「选文件」与「传完之后刷新列表」这两件事。
const {
  jobs,
  running: uploading,
  add: addToQueue,
  remove: removeJob,
  clear: clearQueue,
  retryFailed,
  stop: stopQueue,
  start: runQueue,
  pendingCount,
  doneCount,
  failedCount,
  overallProgress,
} = useUploadQueue()

// 弹窗宽度用 min() 而不是固定 480px：Element Plus 会把 width 原样写进内联样式，
// 390px 的手机上 480px 会横向溢出，右侧的关闭按钮和「上传」都被切在屏幕外。
// 留出 24px 让遮罩还看得见，弹窗不会顶到屏幕边缘。
const dialogWidth = 'min(480px, calc(100vw - 24px))'

const emptyText = computed(() =>
  keyword.value ? '没有找到匹配的资料' : '这个板块还没有资料',
)

// canDelete 与服务端规则保持一致（上传者、板块创建者、管理员）。
// 前端只是提前把按钮藏起来，真正的判定在 service.Delete 里；
// 藏起来是为了避免点下去才看到 403。
function canDelete(item: Resource): boolean {
  if (!user.token) {
    return false
  }
  if (user.isAdmin) {
    return true
  }
  const me = user.profile?.id
  if (!me) {
    // 资料还没拉回来时先不显示删除按钮，刷新后会出现。
    return false
  }
  return item.uploader.id === me || board.value?.owner.id === me
}

async function loadBoard() {
  if (!Number.isFinite(boardID.value) || boardID.value <= 0) {
    board.value = null
    return
  }
  boardLoading.value = true
  try {
    board.value = await getBoard(boardID.value)
  } catch {
    // 404 也走这里：页面下方会显示「板块不存在」。
    board.value = null
  } finally {
    boardLoading.value = false
  }
}

async function loadList() {
  if (!board.value) {
    return
  }
  listLoading.value = true
  try {
    const data = await listResources(boardID.value, page.value, pageSize, keyword.value)
    list.value = data.list
    total.value = data.total
    // 服务端已按「新到旧」排好，这里不再排序：两处各排一次，
    // 遇到同一秒创建的两条时顺序可能不一致。
  } catch {
    // 保留旧列表，拦截器已提示。
  } finally {
    listLoading.value = false
  }
}

function applySearch() {
  keyword.value = draft.value.trim()
  page.value = 1
  void loadList()
}

function clearSearch() {
  draft.value = ''
  applySearch()
}

function onPage(p: number) {
  page.value = p
  void loadList()
}

function goLogin() {
  void router.push({ path: '/login', query: { redirect: '/resources/' + props.id } })
}

// onPick 每次拖进来一个文件就调一次：一次拖 8 个就是 8 次。
// 校验在入队时做，不合格的当场拦下——不能让用户等 30 MB 传完才被告知「格式不支持」。
//
// 被拒的提示攒到同一轮事件循环结束再弹一条：一次拖 8 个错 5 个的话，
// 连弹 5 条红条会把上面的文件列表顶出屏幕，用户反而看不到加进来了几个。
let rejected: string[] = []
let rejectTimer: ReturnType<typeof setTimeout> | null = null

function flushRejected() {
  rejectTimer = null
  const list = rejected
  rejected = []
  if (list.length === 0) {
    return
  }
  if (list.length === 1) {
    ElMessage.warning(list[0])
    return
  }
  ElMessage.warning(`${list.length} 个文件没加进来：${list[0]} 等`)
}

function noteRejected(name: string, reason: string) {
  rejected.push(`${name}：${reason}`)
  if (!rejectTimer) {
    rejectTimer = setTimeout(flushRejected, 0)
  }
}

function onPick(file: UploadFile) {
  if (!file.raw) {
    return
  }
  const result = addToQueue([file.raw])
  for (const item of result.rejected) {
    noteRejected(item.name, item.reason)
  }
}

function statusText(job: UploadJob): string {
  switch (job.status) {
    case 'pending':
      return '等待'
    case 'uploading':
      return job.progress + '%'
    case 'done':
      return '完成'
    default:
      return '失败'
  }
}

function openUpload() {
  if (!user.token) {
    goLogin()
    return
  }
  uploadVisible.value = true
}

function resetUpload() {
  clearQueue()
  form.title = ''
  form.description = ''
  uploadRef.value?.clearFiles()
}

async function startUpload() {
  if (uploading.value || pendingCount.value === 0) {
    return
  }
  // 只有一个文件时才用用户填的标题；批量时标题留空，由服务端按文件名兜底。
  const single = jobs.value.length === 1
  await runQueue((file, hooks) =>
    uploadResource(boardID.value, file, single ? form.title : '', form.description, {
      onProgress: hooks.onProgress,
      signal: hooks.signal,
      // 批量时错误写在每一行后面，不要再叠十条全局红条。
      quiet: true,
    }),
  )

  if (doneCount.value > 0) {
    // 新资料排在第一页第一条；用户在第 3 页传完却看不到结果会很困惑。
    page.value = 1
    await Promise.all([loadBoard(), loadList()])
  }
  if (failedCount.value > 0) {
    // 窗口留着：每一行都写着失败原因（超配额、限流、格式不对），
    // 用户能直接点「重试 N 个」，不用重新选一遍文件。
    ElMessage.warning(
      doneCount.value > 0
        ? `已上传 ${doneCount.value} 份，${failedCount.value} 份失败，可点「重试」`
        : '全部失败，原因见每份文件后面',
    )
    return
  }
  ElMessage.success(doneCount.value > 1 ? `已上传 ${doneCount.value} 份资料` : '已上传')
  uploadVisible.value = false
}

async function retryUpload() {
  retryFailed()
  await startUpload()
}

function stopUpload() {
  stopQueue()
  ElMessage.info('已取消，没传完的可以点「重试」')
}

async function remove(item: Resource) {
  try {
    await ElMessageBox.confirm(
      '删除后这条资料就不再出现在板块里了，确定删除吗？',
      '删除资料',
      { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' },
    )
  } catch {
    // 用户点了取消。
    return
  }
  try {
    await deleteResource(item.id)
    ElMessage.success('已删除')
    // 删掉当前页最后一条时往回退一页，否则会停在空页上。
    if (list.value.length === 1 && page.value > 1) {
      page.value -= 1
    }
    await Promise.all([loadBoard(), loadList()])
  } catch {
    // 403 / 404 由拦截器提示。
  }
}

// 同一个组件实例在 /resources/1 → /resources/2 之间跳转时不会重新挂载，
// 只靠 onMounted 会继续显示上一个板块。watch 负责把状态重置。
watch(
  () => props.id,
  () => {
    page.value = 1
    keyword.value = ''
    draft.value = ''
    list.value = []
    total.value = 0
    void loadBoard().then(() => loadList())
  },
)

onMounted(async () => {
  await loadBoard()
  await loadList()
})
</script>

<style scoped>
/* 与资料列表同宽。板块页是从列表点进来的，宽度一收，
   列表的卡片右边缘和板块页的右边缘就错开一截，看着像换了张页面。 */

.board__back {
  display: inline-block;
  margin-bottom: 10px;
  font-size: 13px;
  color: var(--fs-text-3);
}

.board__back:hover {
  color: var(--fs-primary);
}

.board__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 14px;
  padding: 0 2px;
}

.board__intro {
  min-width: 0;
}

.board__name {
  font-size: 22px;
  font-weight: 700;
  color: var(--fs-text-1);
}

.board__desc {
  margin: 4px 0 0;
  font-size: 13px;
  color: var(--fs-text-2);
}

.board__meta {
  margin-top: 6px;
  font-size: 12px;
  color: var(--fs-text-3);
}

.board__dot {
  margin: 0 5px;
}

.board__bar {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 12px;
}

.board__search {
  max-width: 260px;
}

.board__chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px 10px;
  font-size: 12px;
  color: var(--fs-primary);
  background: var(--fs-primary-weak);
  border: none;
  border-radius: 999px;
  cursor: pointer;
}

.board__loading {
  padding: 20px;
  background: var(--fs-surface);
  border-radius: var(--fs-radius-lg);
}

.board__card {
  border: none;
  border-radius: var(--fs-radius-lg);
}

.board__empty {
  padding: 36px 0;
  border-radius: var(--fs-radius-lg);
}

.board__pager {
  display: flex;
  justify-content: center;
  margin-top: 16px;
}

.doc-row {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 12px 20px;
  transition: background-color 0.15s;
}

.doc-row:not(:last-child) {
  border-bottom: 1px solid var(--fs-line-soft);
}

/* 滚动中由 scrollHover.ts 挂 is-hover 接管，见 utils/scrollHover.ts。 */
html:not(.is-scrolling) .doc-row:hover,
.doc-row.is-hover {
  background: var(--fs-surface-hover);
}

/* 文件类型方块：40px 宽，两三个字母。
   没有它的话一列资料看起来全是标题，扫视时分不出「哪份是 PDF、哪份是图」。 */
.doc-row__ext {
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.02em;
  border-radius: var(--fs-radius-sm);
  color: var(--fs-text-2);
  background: var(--fs-line-soft);
}

/* 三档色调取自全局变量，与资料列表页的搜索结果共用一份（见 styles/index.css）。 */
.doc-row__ext.is-doc {
  color: var(--fs-ext-doc);
  background: var(--fs-ext-doc-bg);
}

.doc-row__ext.is-image {
  color: var(--fs-ext-image);
  background: var(--fs-ext-image-bg);
}

.doc-row__ext.is-zip {
  color: var(--fs-ext-zip);
  background: var(--fs-ext-zip-bg);
}

.doc-row__main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.doc-row__title {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 14px;
  font-weight: 500;
  color: var(--fs-text-1);
}

html:not(.is-scrolling) .doc-row:hover .doc-row__title,
.doc-row.is-hover .doc-row__title {
  color: var(--fs-primary);
}

.doc-row__desc {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 12px;
  color: var(--fs-text-3);
}

.doc-row__meta {
  font-size: 12px;
  color: var(--fs-text-3);
}

.doc-row__acts {
  flex: none;
  display: flex;
  align-items: center;
  gap: 2px;
}

/* 下载做成一条链接而不是 el-button：
   它要真的触发浏览器的下载行为，用 <a href> 最直接。
   样式与旁边的文字按钮对齐。 */
.doc-row__dl {
  padding: 5px 10px;
  font-size: 12px;
  color: var(--fs-text-2);
  border-radius: var(--fs-radius-sm);
}

.doc-row__dl:hover {
  color: var(--fs-primary);
  background: var(--fs-primary-faint);
}

.doc-row__danger {
  color: var(--fs-like);
}

.up__icon {
  font-size: 36px;
  color: var(--fs-text-3);
}

.up__text {
  margin-top: 6px;
  font-size: 13px;
  color: var(--fs-text-2);
}

.up__text em {
  color: var(--fs-primary);
  font-style: normal;
}

.up__hint {
  margin-top: 4px;
  font-size: 12px;
  color: var(--fs-text-3);
}

/* 待传列表。最多 20 条，超过就滚动——弹窗不能因为一次拖进来 20 个文件
   长到比屏幕还高，底部的「上传」按钮会被推到看不见的地方。 */
.up__list {
  max-height: 232px;
  margin: 12px 0 0;
  padding: 0;
  overflow-y: auto;
  list-style: none;
}

.up__item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 7px 8px;
  border-radius: var(--fs-radius);
}

/* 只给正在传的那行铺底色：整列都上色的话，看不出当前进度落在哪儿。 */
.up__item.is-uploading {
  background: var(--fs-surface-hover);
}

.up__item-main {
  flex: 1;
  min-width: 0;
}

.up__item-line {
  display: flex;
  align-items: baseline;
  gap: 8px;
}

.up__item-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
  color: var(--fs-text-1);
}

.up__item-size {
  flex: none;
  font-size: 12px;
  color: var(--fs-text-3);
}

.up__item-bar {
  margin-top: 4px;
}

.up__item-err {
  margin: 2px 0 0;
  font-size: 12px;
  color: var(--el-color-danger);
}

.up__item-tag {
  flex: none;
  min-width: 34px;
  font-size: 12px;
  text-align: right;
  color: var(--fs-text-3);
}

.up__item-tag.is-done {
  color: var(--el-color-success);
}

.up__item-tag.is-failed {
  color: var(--el-color-danger);
}

/* 叉号平时占位但很淡，指针移上去才明显：一整列实心图标会像「删除」按钮阵。 */
.up__item-x {
  flex: none;
  color: var(--fs-text-3);
  opacity: 0.65;
}

.up__item-x:hover {
  opacity: 1;
}

.up__overall {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 12px;
}

.up__overall :deep(.el-progress) {
  flex: 1;
}

.up__overall-text {
  flex: none;
  font-size: 12px;
  color: var(--fs-text-3);
}

.up__form {
  margin-top: 8px;
}

@media (max-width: 720px) {
  /* 改成纵向排列后按钮默认会被拉满整行，在标题下面横成一条蓝色横幅，
     看起来像广告位而不是「传资料」。靠 flex-start 让它只占自己的宽度。 */
  .board__head {
    flex-direction: column;
    align-items: flex-start;
  }

  .board__bar {
    flex-wrap: wrap;
  }

  .board__search {
    max-width: none;
    flex: 1;
  }

  .doc-row {
    flex-wrap: wrap;
    padding: 12px 14px;
  }

  /* 手机上「下载 / 删除」两个操作占不下，
     折到第二行并靠右，比缩成一行小到点不中要好。 */
  .doc-row__acts {
    width: 100%;
    justify-content: flex-end;
  }
}
</style>
