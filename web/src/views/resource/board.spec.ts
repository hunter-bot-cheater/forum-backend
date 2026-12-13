// 批量上传的回归测试：一次拖进 3 个文件，列表要出现 3 行、接口要被调 3 次。
//
// 之所以值得挂一个组件级测试：这个功能曾经「看起来没生效」——
// 其实是用户那页跑着发版前的旧包（旧包 limit=1，拖三个只进一个）。
// 有这条测试在，至少能立刻分清「代码坏了」和「页面是旧的」。
import { describe, it, expect, vi } from 'vitest'
import { nextTick } from 'vue'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createRouter, createMemoryHistory } from 'vue-router'
import ElementPlus from 'element-plus'

const uploadCalls: string[] = []

vi.mock('@/api/resource', () => ({
  getBoard: vi.fn(async () => ({
    id: 1,
    name: '软件安全',
    description: '',
    resource_count: 0,
    owner: { id: 1, name: 'admin' },
    created_at: new Date().toISOString(),
  })),
  listResources: vi.fn(async () => ({ list: [], total: 0 })),
  deleteResource: vi.fn(async () => ({})),
  resourceFileUrl: (id: number) => '/api/resources/' + String(id) + '/file',
  uploadResource: vi.fn(async (_b: number, file: File) => {
    uploadCalls.push(file.name)
    return {}
  }),
}))

vi.mock('@/store/modules/user', async () => {
  const { defineStore } = await import('pinia')
  return {
    useUserStore: defineStore('user', {
      state: () => ({ token: 'x', profile: { id: 1, name: 'admin' }, isAdmin: true }),
    }),
  }
})

function makeFile(name: string): File {
  return new File([new Uint8Array(64)], name, { type: 'application/octet-stream' })
}

describe('board.vue 批量拖放', () => {
  it('拖入 3 个文件，列表出现 3 行，上传接口被调 3 次', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/resources', component: { template: '<div />' } },
        { path: '/resources/:id', component: { template: '<div />' } },
        { path: '/resources/item/:id', component: { template: '<div />' } },
        { path: '/login', component: { template: '<div />' } },
      ],
    })
    await router.push('/resources/1')
    await router.isReady()

    const pinia = createPinia()
    setActivePinia(pinia)

    const Board = (await import('@/views/resource/board.vue')).default
    const wrapper = mount(Board, {
      props: { id: '1' },
      attachTo: document.body,
      global: { plugins: [pinia, router, ElementPlus] },
    })
    await nextTick()
    await new Promise((r) => setTimeout(r, 30))

    // 点「上传资料」开弹窗
    const btn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      (b.textContent ?? '').includes('上传资料'),
    )
    expect(btn).toBeTruthy()
    btn!.click()
    await nextTick()
    await new Promise((r) => setTimeout(r, 50))

    const dragger = document.body.querySelector('.el-upload-dragger')
    expect(dragger).toBeTruthy()

    const ev = new Event('drop', { bubbles: true, cancelable: true })
    Object.defineProperty(ev, 'dataTransfer', {
      value: { files: [makeFile('a.pdf'), makeFile('b.docx'), makeFile('c.pptx')], items: [] },
    })
    dragger!.dispatchEvent(ev)
    await nextTick()
    await new Promise((r) => setTimeout(r, 50))

    const rows = document.body.querySelectorAll('.up__item')
    expect(rows.length).toBe(3)

    // 点「上传 3 个文件」
    const start = Array.from(document.body.querySelectorAll('button')).find((b) =>
      /上传\s*\d+\s*个文件|^上传$/.test((b.textContent ?? '').trim()),
    )
    expect(start?.textContent).toContain('3')
    start!.click()
    await new Promise((r) => setTimeout(r, 100))
    expect(uploadCalls.sort()).toEqual(['a.pdf', 'b.docx', 'c.pptx'])

    wrapper.unmount()
  })
})
