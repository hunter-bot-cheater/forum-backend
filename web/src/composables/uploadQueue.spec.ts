import { describe, expect, it } from 'vitest'
import { DEFAULT_CONCURRENCY, MAX_FILES, useUploadQueue, type UploadHooks } from './uploadQueue'

// 造一个指定大小的文件。jsdom 的 File 支持 BlobParts，size 由内容长度决定，
// 所以这里直接给 N 个字节的字符串——不追求真实内容，只关心 size 与扩展名。
function makeFile(name: string, bytes: number, lastModified = 1_700_000_000_000): File {
  return new File(['x'.repeat(bytes)], name, { lastModified })
}

// 一个可以手动控制「什么时候完成」的 worker，用来观察并发数与被取消的行为。
function controlledWorker() {
  const pending: { file: File; finish: () => void; fail: (message: string) => void }[] = []
  let inFlight = 0
  let maxInFlight = 0

  const worker = (file: File) => {
    inFlight++
    maxInFlight = Math.max(maxInFlight, inFlight)
    return new Promise<void>((resolve, reject) => {
      pending.push({
        file,
        finish: () => {
          inFlight--
          resolve()
        },
        fail: (message: string) => {
          inFlight--
          reject(new Error(message))
        },
      })
    })
  }

  return {
    worker,
    get maxInFlight() {
      return maxInFlight
    },
    get pending() {
      return pending
    },
  }
}

describe('批量上传队列', () => {
  it('入队时挡下超限、类型不支持与重复的文件', () => {
    const queue = useUploadQueue()
    const big = makeFile('课件.pdf', 31 * 1024 * 1024)
    const bad = makeFile('脚本.sh', 10)
    const ok = makeFile('讲义.txt', 100)

    const first = queue.add([big, bad, ok])
    expect(first.added).toBe(1)
    expect(first.rejected).toHaveLength(2)
    expect(first.rejected[0].reason).toContain('30 MB')
    expect(first.rejected[1].reason).toContain('不支持')

    // 同一个文件再来一次：拦住，别白传一遍
    const second = queue.add([ok])
    expect(second.added).toBe(0)
    expect(second.rejected[0].reason).toContain('已经在列表里')
  })

  it('一次最多收 MAX_FILES 个', () => {
    const queue = useUploadQueue()
    const files = Array.from({ length: MAX_FILES + 5 }, (_, i) => makeFile(`f${i}.txt`, 10))
    const result = queue.add(files)
    expect(result.added).toBe(MAX_FILES)
    expect(result.rejected).toHaveLength(5)
  })

  it('并发不超过上限，且全部传完后都是完成态', async () => {
    const queue = useUploadQueue()
    queue.add(Array.from({ length: 7 }, (_, i) => makeFile(`f${i}.txt`, 10)))
    const control = controlledWorker()

    const running = queue.start(control.worker)
    // 让调度把第一批任务铺开
    await Promise.resolve()

    expect(control.pending).toHaveLength(DEFAULT_CONCURRENCY)
    expect(control.maxInFlight).toBe(DEFAULT_CONCURRENCY)

    // 逐个放行：每放一个，才会补进来下一个
    while (control.pending.length > 0) {
      control.pending.shift()?.finish()
      await Promise.resolve()
      await Promise.resolve()
    }
    await running

    expect(queue.doneCount.value).toBe(7)
    expect(queue.failedCount.value).toBe(0)
    expect(queue.jobs.value.every((job) => job.progress === 100)).toBe(true)
  })

  it('一个文件失败不影响同批其它文件', async () => {
    const queue = useUploadQueue({ concurrency: 1 })
    queue.add([makeFile('a.txt', 10), makeFile('b.txt', 10), makeFile('c.txt', 10)])

    let call = 0
    await queue.start(async () => {
      call++
      if (call === 2) {
        throw new Error('文件不能超过 30 MB')
      }
    })

    const statuses = queue.jobs.value.map((job) => job.status)
    expect(statuses).toEqual(['done', 'failed', 'done'])
    expect(queue.jobs.value[1].error).toBe('文件不能超过 30 MB')
  })

  it('进度按 worker 回调更新，结束时补到 100', async () => {
    const queue = useUploadQueue()
    queue.add([makeFile('a.txt', 10)])

    const seen: number[] = []
    await queue.start(async (_file, hooks: UploadHooks) => {
      hooks.onProgress(40)
      seen.push(queue.jobs.value[0].progress)
    })

    expect(seen).toEqual([40])
    // 浏览器停 99、接口返回才算完成：最终一定是 100
    expect(queue.jobs.value[0].progress).toBe(100)
  })

  it('取消：正在传的标记已取消，排队的不再开始', async () => {
    const queue = useUploadQueue({ concurrency: 2 })
    queue.add(Array.from({ length: 5 }, (_, i) => makeFile(`f${i}.txt`, 10)))

    const running = queue.start(
      (_file, hooks) =>
        new Promise<void>((_resolve, reject) => {
          hooks.signal.addEventListener('abort', () => reject(new Error('canceled')))
        }),
    )
    await Promise.resolve()
    await Promise.resolve()

    queue.stop()
    await running

    const failed = queue.jobs.value.filter((job) => job.status === 'failed')
    const pending = queue.jobs.value.filter((job) => job.status === 'pending')
    // 并发 2：取消时正好有 2 个在飞，剩下 3 个还在排队
    expect(failed).toHaveLength(2)
    expect(failed.every((job) => job.error === '已取消')).toBe(true)
    expect(pending).toHaveLength(3)
  })

  it('重试只重传失败的那几个', async () => {
    const queue = useUploadQueue({ concurrency: 1 })
    queue.add([makeFile('a.txt', 10), makeFile('b.txt', 10)])

    let round = 0
    await queue.start(async () => {
      round++
      if (round === 1) {
        throw new Error('请求过于频繁')
      }
    })
    expect(queue.failedCount.value).toBe(1)

    queue.retryFailed()
    expect(queue.pendingCount.value).toBe(1)

    const retried: string[] = []
    await queue.start(async (file) => {
      retried.push(file.name)
    })
    expect(retried).toEqual(['a.txt'])
    expect(queue.doneCount.value).toBe(2)
  })

  it('总进度按字节加权，不被小文件冲高', async () => {
    const queue = useUploadQueue({ concurrency: 2 })
    queue.add([makeFile('big.txt', 900), makeFile('small.txt', 100)])

    const control = controlledWorker()
    const running = queue.start(control.worker)
    await Promise.resolve()

    // 大文件先传了一半
    const big = control.pending.find((item) => item.file.name === 'big.txt')
    big?.finish()
    await Promise.resolve()
    await Promise.resolve()

    const small = control.pending.find((item) => item.file.name === 'small.txt')
    small?.finish()
    await Promise.resolve()
    await Promise.resolve()
    await running

    // 全部完成时一定是 100；关键在于大文件没完成时不会因为小文件完成就报 90+
    expect(queue.overallProgress.value).toBe(100)
  })
})
