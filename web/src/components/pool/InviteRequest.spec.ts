import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import type { PendingInvite } from '@/api/pool'

// 邀请弹层的交互：拒绝这一下必须立刻有反馈，并且在请求往返期间锁住按钮。
//
// 之前的写法是「点完什么都不变，等接口回来卡片直接消失」。网络慢的时候
// 用户看不到任何变化，会以为没点上，于是再点一次；第二次请求拿到 404
// （邀请已经被标成 declined），拦截器弹一条红条，看起来就像坏了。
const mocks = vi.hoisted(() => ({
  listPendingInvites: vi.fn(),
  createInvite: vi.fn(),
  acceptInvite: vi.fn(),
  declineInvite: vi.fn(),
  requestRematch: vi.fn(),
  replace: vi.fn(),
}))

vi.mock('@/api/pool', () => ({
  listPendingInvites: () => mocks.listPendingInvites(),
  createInvite: (id: number) => mocks.createInvite(id),
  acceptInvite: (id: string) => mocks.acceptInvite(id),
  declineInvite: (id: string) => mocks.declineInvite(id),
  requestRematch: (id: number) => mocks.requestRematch(id),
}))

vi.mock('@/utils/auth', () => ({ onLogout: () => {} }))
vi.mock('@/utils/ws', () => ({
  onFrame: () => () => {},
  onReconnect: () => () => {},
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({ replace: mocks.replace }),
}))

vi.mock('element-plus', () => ({
  ElMessage: { success: vi.fn(), info: vi.fn(), warning: vi.fn(), error: vi.fn() },
}))

const { usePoolStore } = await import('@/store/modules/pool')
const InviteRequest = (await import('@/components/pool/InviteRequest.vue')).default

function invite(id = 'inv-1'): PendingInvite {
  return {
    invite_id: id,
    match_id: 100,
    room_code: '654321',
    from: { user_id: 7, nickname: '对手', avatar: '' },
    expires_in: 60,
  }
}

// mountDialog 装一个带真实 store 的弹层，并塞进一条待处理邀请。
function mountDialog() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const store = usePoolStore()
  store.onInvitePush(invite())
  const wrapper = mount(InviteRequest, {
    global: { plugins: [pinia], stubs: { 'el-avatar': true } },
  })
  return { wrapper, store }
}

// declineButton 取「拒绝」那颗按钮。按文案取而不是按下标：
// 按钮顺序改过一次，下标会静默指向另一颗。
// 点了之后文案会变成「已拒绝」，所以两种都要认，否则点完就找不到它了。
function declineButton(wrapper: ReturnType<typeof mountDialog>['wrapper']) {
  return wrapper.findAll('button').find((item) => /^(拒绝|已拒绝)$/.test(item.text()))
}

describe('邀请弹层', () => {
  beforeEach(() => {
    mocks.listPendingInvites.mockReset()
    mocks.declineInvite.mockReset()
    mocks.acceptInvite.mockReset()
    mocks.replace.mockReset()
  })

  it('点拒绝立刻把文案改成「已拒绝」，请求回来前按钮是禁用的', async () => {
    let resolveDecline: () => void = () => {}
    mocks.declineInvite.mockReturnValue(
      new Promise<void>((resolve) => {
        resolveDecline = resolve
      }),
    )

    const { wrapper, store } = mountDialog()
    const button = declineButton(wrapper)
    expect(button).toBeTruthy()

    await button?.trigger('click')
    await wrapper.vm.$nextTick()

    // 请求还挂着：文案已经变了，按钮禁用，邀请仍在列表里。
    expect(declineButton(wrapper)?.text()).toBe('已拒绝')
    expect(declineButton(wrapper)?.attributes('disabled')).toBeDefined()
    expect(store.incoming?.invite_id).toBe('inv-1')
    expect(mocks.declineInvite).toHaveBeenCalledTimes(1)

    // 请求结束：store 把这条摘掉，弹层消失。
    resolveDecline()
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(store.incoming).toBeNull()
    expect(wrapper.find('.pi__card').exists()).toBe(false)
  })

  it('请求没回来之前连点第二次不会再发一条请求', async () => {
    mocks.declineInvite.mockReturnValue(new Promise<void>(() => {}))

    const { wrapper } = mountDialog()
    await declineButton(wrapper)?.trigger('click')
    await wrapper.vm.$nextTick()
    // 被禁用的按钮在真实浏览器里点不动，这里直接再调一次 click 模拟连点。
    await declineButton(wrapper)?.trigger('click')

    expect(mocks.declineInvite).toHaveBeenCalledTimes(1)
  })
})
