import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'

// 登录页要看两件事：
//   1. 校验只在点「登录」时跑，失焦不跑；
//   2. 填好之后点登录，把账号密码交给 store。
const login = vi.fn<() => Promise<void>>()
const replace = vi.fn()

vi.mock('vue-router', () => ({
  useRouter: () => ({ replace }),
  useRoute: () => ({ query: {} }),
}))
vi.mock('@/store/modules/user', () => ({ useUserStore: () => ({ login }) }))
// AuthCard 只是版式外壳，这里不关心它。
vi.mock('@/components/AuthCard.vue', () => ({
  default: { template: '<div><slot /><slot name="foot" /></div>' },
}))

const LoginView = (await import('./index.vue')).default

function mountLogin() {
  return mount(LoginView, {
    global: {
      plugins: [ElementPlus],
      stubs: { RouterLink: { template: '<a><slot /></a>' } },
    },
  })
}

beforeEach(() => {
  login.mockReset()
  login.mockResolvedValue(undefined)
  replace.mockReset()
})

describe('登录页', () => {
  it('校验不绑在失焦上：点一下输入框再点空白不会红', () => {
    // 断言的是规则配置，不是红字会不会出现：
    // Element Plus 的错误文案要等 async-validator 落地、再过 100ms 防抖才渲染，
    // jsdom 里拿不到稳定结果。而「什么时候校验」这件事就写在 trigger 上——
    // 空数组 = 任何事件都不触发，只有手动 validate() 时才跑。
    // 红色提示本身已在浏览器里实测过。
    const wrapper = mountLogin()
    const { rules } = wrapper.vm as unknown as {
      rules: Record<string, { trigger?: unknown }[]>
    }

    expect(rules.username[0].trigger).toEqual([])
    expect(rules.password[0].trigger).toEqual([])
  })

  it('填好之后点登录会提交', async () => {
    const wrapper = mountLogin()

    await wrapper.find('input[placeholder="用户名"]').setValue('newbie')
    await wrapper.find('input[placeholder="密码"]').setValue('Passw0rd123')
    await wrapper.find('button.el-button').trigger('click')

    await vi.waitFor(() =>
      expect(login).toHaveBeenCalledWith({ username: 'newbie', password: 'Passw0rd123' }),
    )
  })
})
