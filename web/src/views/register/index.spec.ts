import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'

// 注册页三条规则，都是被用户点出来的问题：
//   1. 什么都不输入时页面不该先红一片；
//   2. 切身份时口令框的位置是固定的（常驻占位），不是插进去 / 抽出来；
//   3. 口令只在选管理员时必填，普通用户不会被它拦住。
const replace = vi.fn()
const register = vi.fn<() => Promise<void>>()

vi.mock('vue-router', () => ({ useRouter: () => ({ replace }) }))
vi.mock('@/store/modules/user', () => ({ useUserStore: () => ({ register }) }))
// AuthCard 只是一层版式外壳（品牌、标题、底部链接），这里不关心它。
vi.mock('@/components/AuthCard.vue', () => ({
  default: { template: '<div><slot /><slot name="foot" /></div>' },
}))

const RegisterView = (await import('./index.vue')).default

function mountRegister() {
  return mount(RegisterView, {
    global: {
      plugins: [ElementPlus],
      // 底部「已有账号？直接登录」是 router-link，挂载时不需要真路由。
      stubs: { RouterLink: { template: '<a><slot /></a>' } },
    },
  })
}

beforeEach(() => {
  replace.mockReset()
  register.mockReset()
  register.mockResolvedValue(undefined)
})

describe('注册页', () => {
  it('刚打开时不出任何红色校验提示', () => {
    // 回归用例。rules 是 computed，el-form 默认会在规则变化时立刻校验一遍，
    // 于是页面一进来（或一切换身份）就红着「请输入用户名」，
    // 用户以为自己填错了什么。靠 validate-on-rule-change=false 关掉。
    const wrapper = mountRegister()

    expect(wrapper.findAll('.el-form-item__error').length).toBe(0)
    expect(wrapper.text()).not.toContain('请输入用户名')
    expect(wrapper.text()).not.toContain('请输入密码')
  })

  it('口令框常驻占位，切身份不插入不删除', () => {
    // 位置固定是「切换用户 / 管理员时页面不跳」的关键：
    // 用 v-if 的话这一块会被抽出文档流，按钮与单选框整体上移一百像素。
    const wrapper = mountRegister()

    const slot = wrapper.find('.reg__admin')
    expect(slot.exists()).toBe(true)
    expect(slot.classes()).toContain('is-hidden')
    // 四个表单项（用户名、密码、身份、口令）从一而终。
    expect(wrapper.findAll('.el-form-item').length).toBe(4)
  })

  it('选管理员后口令框露出来，普通用户时它是不可见的', async () => {
    const wrapper = mountRegister()
    // 直接动原生 radio：Element Plus 的 label 在 jsdom 里不会替 input 派发 click。
    const radios = wrapper.findAll('input[type="radio"]')
    expect(radios.length).toBe(2)

    await radios[1].setValue(true)
    expect(wrapper.find('.reg__admin').classes()).not.toContain('is-hidden')
    expect(wrapper.find('input[placeholder="管理员口令"]').exists()).toBe(true)

    await radios[0].setValue(true)
    expect(wrapper.find('.reg__admin').classes()).toContain('is-hidden')
  })

  it('校验不绑在失焦上：点一下输入框再点空白不会红', () => {
    // 断言规则配置而不是红字：Element Plus 的错误文案要等 async-validator
    // 落地、再过 100ms 防抖才渲染，jsdom 里拿不到稳定结果。
    // 「什么时候校验」这件事写在 trigger 上——空数组 = 任何事件都不触发，
    // 只有点按钮手动 validate() 时才跑。红色提示本身已在浏览器里实测。
    const wrapper = mountRegister()
    const { rules } = wrapper.vm as unknown as {
      rules: Record<string, { trigger?: unknown }[]>
    }

    expect(rules.username[0].trigger).toEqual([])
    expect(rules.password[0].trigger).toEqual([])
    // 口令是 computed 出来的，只在选管理员时才有规则。
    expect(rules.adminToken).toEqual([])
  })

  it('普通用户提交不会被口令拦住', async () => {
    const wrapper = mountRegister()

    await wrapper.find('input[placeholder^="用户名"]').setValue('newbie_1')
    await wrapper.find('input[placeholder^="密码"]').setValue('Passw0rd123')
    await wrapper.find('button.el-button').trigger('click')
    // 校验是异步的，等一轮微任务。
    await vi.waitFor(() => expect(register).toHaveBeenCalled())

    expect(register).toHaveBeenCalledWith({
      username: 'newbie_1',
      password: 'Passw0rd123',
      role: 'user',
      admin_token: undefined,
    })
  })
})
