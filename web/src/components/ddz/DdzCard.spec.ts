import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import DdzCard from '@/components/ddz/DdzCard.vue'

// 牌面组件的结构性用例。
//
// 这里验的是「哪张牌该红、王是不是走另一套画法、牌背有没有露出点数」，
// 像素级的观感由实机截图看，不在这里用断言硬凑。

// root 取牌面那个 div。组件模板开头有一段注释，Vue 会把注释也保留成
// 根节点之一，所以 wrapper.element 可能落在注释上，classes() 是空的。
function root(wrapper: ReturnType<typeof mount>) {
  const found = wrapper.find('.dc')
  if (!found.exists()) {
    throw new Error('牌面没有渲染出 .dc')
  }
  return found
}

function face(rank: number, suit: number) {
  let value = rank - 2
  if (rank === 1) {
    value = 12
  } else if (rank === 2) {
    value = 13
  } else if (rank > 13) {
    value = rank
  }
  return mount(DdzCard, { props: { card: { rank, value, suit } } })
}

describe('DdzCard', () => {
  it('普通牌显示点数与花色', () => {
    const wrapper = face(5, 1)
    expect(wrapper.text()).toContain('5')
    expect(wrapper.text()).toContain('♥')
    expect(root(wrapper).classes()).toContain('is-red')
  })

  it('黑桃梅花是黑的', () => {
    expect(root(face(9, 0)).classes()).not.toContain('is-red')
    expect(root(face(9, 2)).classes()).not.toContain('is-red')
  })

  it('大小王走另一套画法：角上写大小、中间一个字，不再出现 JOKER 字样', () => {
    const big = face(15, 4)
    expect(big.text()).toContain('大')
    expect(big.text()).toContain('王')
    // 之前中间叠了「JOKER」，牌一缩小就糊成一片，改成只留一个字。
    expect(big.text().toUpperCase()).not.toContain('JOKER')
    expect(root(big).classes()).toContain('is-red')

    const small = face(14, 4)
    expect(small.text()).toContain('小')
    expect(root(small).classes()).not.toContain('is-red')
  })

  it('牌背不露任何点数', () => {
    const wrapper = mount(DdzCard, { props: { back: true } })
    expect(root(wrapper).classes()).toContain('is-back')
    expect(wrapper.text()).toBe('斗')
  })

  it('尺寸与选中态都落到根节点的 class 上', () => {
    const wrapper = mount(DdzCard, { props: { card: { rank: 3, value: 1, suit: 0 }, size: 'sm', selected: true } })
    expect(root(wrapper).classes()).toContain('dc--sm')
    expect(root(wrapper).classes()).toContain('is-selected')
  })
})
