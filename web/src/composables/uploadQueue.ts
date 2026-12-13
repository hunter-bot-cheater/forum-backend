// 批量上传队列：一次拖进来十几个文件，排队传、各算各的进度、坏了不连累别人。
//
// 为什么是「前端排队 + 复用单文件接口」，而不是加一个批量接口：
//   1. 服务端一次只收一个 multipart 字段，批量接口还是要循环解析、循环落盘，
//      省下的只是 HTTP 往返，而往返在一条已建立的连接上是几十毫秒；
//   2. 单文件接口是按「一份资料一个事务、一份配额、一次哈希」设计的，
//      批量接口会让失败粒度变糊：10 个文件错 1 个，返回什么状态码？
//   3. 并发 3 条流已经能把一条高延迟链路喂饱（单个 TCP 流在丢包链路上
//      经常跑不到带宽上限），再堆并发只会让每个文件的进度条都变得慢慢吞吞。
//
// 状态机：pending → uploading → done | failed。failed 可以再回到 pending（重试）。
// 取消只影响「还没开始的」和「正在传的」：排队的留在队列里，
// 正在传的标成失败（原因写「已取消」），用户点重试就能接着传。

import { computed, reactive, ref, type Ref } from 'vue'
import { validatePick } from '@/views/resource/filetype'

export type UploadStatus = 'pending' | 'uploading' | 'done' | 'failed'

export interface UploadJob {
  id: number
  file: File
  status: UploadStatus
  /** 0..100，由浏览器算「已发送字节 / 总字节」。 */
  progress: number
  /** 失败原因，直接显示给用户，所以要是人话。 */
  error: string
}

export interface UploadHooks {
  onProgress: (percent: number) => void
  signal: AbortSignal
}

export type UploadWorker = (file: File, hooks: UploadHooks) => Promise<unknown>

export interface AddResult {
  added: number
  /** 被前端预校验挡下的文件：名字 + 一句人话。 */
  rejected: { name: string; reason: string }[]
}

// 一次最多选多少个。不是技术上限，是为了让「开始上传（60 个）」这种按钮不出现：
// 一个人真要点 60 次也传不完，中途一断还得从头分辨哪些成了。
export const MAX_FILES = 20

// 默认并发。3 是「够快」与「进度条还能看」的折中：
// 每条流都有自己的进度，同时动 3 个已经能看清谁快谁慢。
export const DEFAULT_CONCURRENCY = 3

export interface UploadQueueOptions {
  concurrency?: number
}

export function useUploadQueue(options: UploadQueueOptions = {}) {
  const concurrency = Math.max(1, options.concurrency ?? DEFAULT_CONCURRENCY)

  const jobs = ref<UploadJob[]>([]) as Ref<UploadJob[]>
  const running = ref(false)
  // stopped 与 running 分开：running 表示「还有调度在跑」，
  // stopped 表示「用户按了取消，排队的别再开始」。
  let stopped = false
  let controller: AbortController | null = null
  let seq = 0

  // reactive 包一层：数组里的对象属性（progress/status）变化要能驱动界面。
  // 只 ref 数组本身的话，改 job.progress 不会触发重新渲染——
  // 表现就是进度条一直停在 0，直到整批传完才跳到 100。
  function push(file: File): UploadJob {
    const job = reactive<UploadJob>({
      id: ++seq,
      file,
      status: 'pending',
      progress: 0,
      error: '',
    })
    jobs.value.push(job)
    return job
  }

  function add(files: File[] | FileList): AddResult {
    const out: AddResult = { added: 0, rejected: [] }
    for (const file of Array.from(files)) {
      if (jobs.value.length >= MAX_FILES) {
        out.rejected.push({ name: file.name, reason: `一次最多传 ${MAX_FILES} 个文件` })
        continue
      }
      const problem = validatePick({ name: file.name, size: file.size })
      if (problem) {
        out.rejected.push({ name: file.name, reason: problem })
        continue
      }
      // 同一次拖拽会同时触发「拖放」与「文件选择」，同一个文件可能来两遍；
      // 第二次入队就是白传一遍（服务端按内容哈希去重，但带宽照付）。
      // lastModified 一起比，是为了让「改了内容再传」还能传上去。
      const dup = jobs.value.some(
        (job) =>
          job.file.name === file.name &&
          job.file.size === file.size &&
          job.file.lastModified === file.lastModified,
      )
      if (dup) {
        out.rejected.push({ name: file.name, reason: '已经在列表里了' })
        continue
      }
      push(file)
      out.added++
    }
    return out
  }

  function remove(id: number) {
    const index = jobs.value.findIndex((job) => job.id === id)
    if (index === -1) {
      return
    }
    // 正在传的那条不许单删：删了没人接它的进度与失败，
    // 要停就按「取消」，语义清楚。
    if (jobs.value[index].status === 'uploading') {
      return
    }
    jobs.value.splice(index, 1)
  }

  function clear() {
    if (running.value) {
      return
    }
    jobs.value = []
    stopped = false
  }

  /** retryFailed 把失败的条目退回队列，等下一次 start。 */
  function retryFailed() {
    for (const job of jobs.value) {
      if (job.status === 'failed') {
        job.status = 'pending'
        job.progress = 0
        job.error = ''
      }
    }
  }

  /** stop 只喊停，不等待：正在传的会被 abort，排队的不再开始。 */
  function stop() {
    stopped = true
    controller?.abort()
  }

  async function start(worker: UploadWorker): Promise<void> {
    if (running.value) {
      return
    }
    const queue = jobs.value.filter((job) => job.status === 'pending')
    if (queue.length === 0) {
      return
    }

    running.value = true
    stopped = false
    controller = new AbortController()
    const signal = controller.signal

    // 游标式取任务：n 条泳道共用一个下标，谁先空出来谁取下一个。
    // 不用 Promise.all(queue.map(...)) 一次铺开——那样等于不限并发。
    let cursor = 0
    const lane = async (): Promise<void> => {
      while (!stopped) {
        const job = queue[cursor]
        cursor++
        if (!job) {
          return
        }
        job.status = 'uploading'
        job.error = ''
        try {
          await worker(job.file, {
            onProgress: (percent) => {
              // 卡在 100 之前一点点：onUploadProgress 到 100 时服务端还在写盘，
              // 真正的「完成」以接口返回为准（见下面的 done）。
              job.progress = Math.min(99, Math.max(0, Math.round(percent)))
            },
            signal,
          })
          job.progress = 100
          job.status = 'done'
        } catch (err) {
          job.status = 'failed'
          if (signal.aborted) {
            job.error = '已取消'
          } else {
            job.error = err instanceof Error && err.message ? err.message : '上传失败'
          }
        }
      }
    }

    const lanes = Math.min(concurrency, queue.length)
    try {
      await Promise.all(Array.from({ length: lanes }, () => lane()))
    } finally {
      running.value = false
      controller = null
      stopped = false
    }
  }

  const pendingCount = computed(
    () => jobs.value.filter((job) => job.status === 'pending').length,
  )
  const doneCount = computed(() => jobs.value.filter((job) => job.status === 'done').length)
  const failedCount = computed(() => jobs.value.filter((job) => job.status === 'failed').length)

  // 总进度按字节加权，不按文件个数：
  // 一个 25 MB 的课件和一个 20 KB 的说明各算「1/2」的话，进度条会在
  // 大文件刚开始时就报一半，看起来像卡死了。
  // 分母用整批的字节数（含还没开始的）：这是「这一批传了多少」，
  // 换成分母只算已开始的，进度条会随着每个新文件开始而往回跳。
  const totalBytes = computed(() => jobs.value.reduce((sum, job) => sum + job.file.size, 0))
  const sentBytes = computed(() =>
    jobs.value.reduce((sum, job) => {
      if (job.status === 'done') {
        return sum + job.file.size
      }
      if (job.status === 'uploading') {
        return sum + (job.file.size * job.progress) / 100
      }
      return sum
    }, 0),
  )
  const overallProgress = computed(() => {
    if (totalBytes.value === 0) {
      return 0
    }
    return Math.min(100, Math.round((sentBytes.value / totalBytes.value) * 100))
  })

  return {
    jobs,
    running,
    add,
    remove,
    clear,
    retryFailed,
    stop,
    start,
    pendingCount,
    doneCount,
    failedCount,
    overallProgress,
  }
}
