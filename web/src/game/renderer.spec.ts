import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  BALL_DRAW_SCALE,
  drawScene,
  resetBallMotion,
  TABLE_PADDING,
  type AimLayer,
} from './renderer'
import { fitTable, metersToPx, worldToScreen } from './geometry'
import { BALL_RADIUS, CUE_HEAD_STRING, POCKETS, RACK_EIGHTBALL, TABLE_WIDTH } from './table'
import type { BallState } from './types'

// ballTexture 会创建 canvas 并取 2d 上下文，jsdom 没有实现这一层。
// 这里的用例只关心「画了几颗球、坐标算得对不对」，贴图换成一个空对象就够。
vi.mock('./balls', () => ({
  ballTexture: () => ({}) as unknown as HTMLCanvasElement,
  // 母球红点的两个常量由渲染层自己算位置，这里给真值即可（纯数值，不影响断言）。
  CUE_DOT_SCALE: 0.16,
  CUE_DOT_COLOR: '#c8332a',
}))

// 记录每次绘制调用的方法名与参数。
//
// 只数次数会漏掉「画了但坐标是 NaN」这类错误：NaN 传进 canvas API 不会报错，
// 只会静默不画。所以断言里要抽查坐标是不是有限数。
interface Call {
  method: string
  args: unknown[]
}

type FakeCtx = CanvasRenderingContext2D & { calls: Call[] }

// createFakeCtx 用 Proxy 兜住 canvas 的全部方法。
// 不用逐条列：API 面很宽，漏一个就会在运行期报「not a function」，
// 而这里测的是业务分支，不是 API 覆盖。
function createFakeCtx(): FakeCtx {
  const calls: Call[] = []
  const proxy = new Proxy(
    {},
    {
      get(_target, prop) {
        if (prop === 'calls') {
          return calls
        }
        if (prop === 'createRadialGradient' || prop === 'createLinearGradient') {
          return (...args: unknown[]) => {
            calls.push({ method: String(prop), args })
            return { addColorStop() {} }
          }
        }
        return (...args: unknown[]) => {
          calls.push({ method: String(prop), args })
        }
      },
      set() {
        return true
      },
    },
  )
  return proxy as unknown as FakeCtx
}

// rackState 把开球摆球转成球状态，可以指定某几颗已经落袋。
function rackState(dropped: string[] = []): BallState[] {
  const list: BallState[] = []
  for (const ball of RACK_EIGHTBALL) {
    list.push({
      id: ball.id,
      x: ball.x,
      y: ball.y,
      z: 0,
      on_table: !dropped.includes(ball.id),
    })
  }
  return list
}

// countOf 统计某个方法被调用几次。
function countOf(ctx: FakeCtx, method: string): number {
  let n = 0
  for (const call of ctx.calls) {
    if (call.method === method) {
      n += 1
    }
  }
  return n
}

// 滚动角度与落袋动画都是模块级状态（跨帧累积才有意义），
// 用例之间必须清一次，否则上一条用例的球会「继续滚进」这一条的画面里。
beforeEach(() => {
  resetBallMotion()
})

describe('drawScene：球', () => {
  it('16 颗球各画一次，清屏一次', () => {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: rackState() }, 2)
    expect(countOf(ctx, 'clearRect')).toBe(1)
    expect(countOf(ctx, 'drawImage')).toBe(16)
  })

  it('球贴图的绘制目标是有限数，不是 NaN', () => {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: rackState() }, 2)
    const draws = ctx.calls.filter((c) => c.method === 'drawImage')
    for (const draw of draws) {
      // drawImage(texture, x, y, w, h)：后四个参数都要是有限数。
      for (const value of draw.args.slice(1)) {
        expect(typeof value).toBe('number')
        expect(Number.isFinite(value as number)).toBe(true)
      }
      expect(draw.args[3]).toBeGreaterThan(0)
      expect(draw.args[4]).toBeGreaterThan(0)
    }
  })

  it('球按物理直径画：球心距等于两个半径时，画面上的球正好相切', () => {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: rackState() }, 1)
    const draw = ctx.calls.find((c) => c.method === 'drawImage')!
    const t = fitTable({ width: 390, height: 844 }, TABLE_PADDING)
    // 摆球是紧密相切的，球心屏距就是两个半径的像素长度。
    // 球本身已经按「大一号」定过尺寸（table.ts 的 BALL_RADIUS），
    // 这里不再乘任何视觉系数：画出来的直径必须正好等于球心距。
    const gap = metersToPx(t, BALL_RADIUS * 2)
    expect(Number(draw.args[3])).toBeCloseTo(gap, 6)
    expect(BALL_DRAW_SCALE).toBe(1)
  })

  it('母球的红点是圆点，不压在球缘上', () => {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: [{ id: 'cue', x: 0.5, y: 0.5, z: 0, on_table: true }] }, 2)

    const t = fitTable({ width: 390, height: 844 }, TABLE_PADDING)
    const radiusPx = metersToPx(t, BALL_RADIUS) * BALL_DRAW_SCALE
    const center = worldToScreen(t, 0.5, 0.5)
    // 红点的半径是球半径的一成多。按半径与位置一起挑：库边那排小菱形点
    // 也是同样大小的 arc，只按半径筛会把它算进来。
    const dots = ctx.calls.filter((c) => {
      if (c.method !== 'arc') {
        return false
      }
      const ratio = Number(c.args[2]) / radiusPx
      if (ratio < 0.1 || ratio > 0.25) {
        return false
      }
      const d = Math.hypot(Number(c.args[0]) - center.x, Number(c.args[1]) - center.y)
      return d < radiusPx
    })
    // 六点分布、局部坐标轴与视线成 54.7°：正面正好看到三颗。
    expect(dots).toHaveLength(3)
    for (const dot of dots) {
      // 圆心离球心 0.82 个半径。再往外就贴住轮廓，红点会被裁成一道弧——
      // 那正是玩家反馈的「白球四周的长条红」。
      const d = Math.hypot(Number(dot.args[0]) - center.x, Number(dot.args[1]) - center.y)
      expect(d / radiusPx).toBeGreaterThan(0.6)
      expect(d / radiusPx).toBeLessThan(0.9)
    }
  })

  it('静止的球不铺影子，腾空的球才铺，且影子都在球之前', () => {
    // 摆完球全都是 z=0，一颗影都不该有。
    //
    // 以前每颗球都铺一个偏移的椭圆，椭圆比球宽、往右下挪，露在球外的那一小道
    // 黑边在手机上就是「球周围一圈黑」。静止球贴在台呢上，接触点是一条缝，
    // 不存在这么一块影子。
    const resting = createFakeCtx()
    drawScene(resting, { width: 390, height: 844 }, { balls: rackState() }, 2)
    expect(resting.calls.filter((c) => c.method === 'ellipse')).toHaveLength(0)

    // 抬到 5cm 高才画：这时球与台面分开了，影子露在球外反而是对的。
    const flying = createFakeCtx()
    drawScene(
      flying,
      { width: 390, height: 844 },
      { balls: [{ id: 'cue', x: 0.5, y: 0.5, z: 0.05, on_table: true }] },
      2,
    )
    const ellipses: number[] = []
    flying.calls.forEach((call, index) => {
      if (call.method === 'ellipse') {
        ellipses.push(index)
      }
    })
    expect(ellipses).toHaveLength(1)
    const firstDraw = flying.calls.findIndex((c) => c.method === 'drawImage')
    expect(firstDraw).toBeGreaterThan(-1)
    expect(ellipses[0]).toBeLessThan(firstDraw)
  })

  it('落袋的球不画', () => {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: rackState(['1', '9']) }, 2)
    expect(countOf(ctx, 'drawImage')).toBe(14)
  })

  it('空球局只画台面，不抛异常', () => {
    const ctx = createFakeCtx()
    expect(() => drawScene(ctx, { width: 390, height: 844 }, { balls: [] }, 1)).not.toThrow()
    expect(countOf(ctx, 'drawImage')).toBe(0)
  })

  it('容器尺寸为 0 时不抛异常也不产生 NaN 坐标', () => {
    const ctx = createFakeCtx()
    expect(() => drawScene(ctx, { width: 0, height: 0 }, { balls: rackState() }, 1)).not.toThrow()
    for (const draw of ctx.calls.filter((c) => c.method === 'drawImage')) {
      for (const value of draw.args.slice(1)) {
        expect(Number.isFinite(value as number)).toBe(true)
      }
    }
  })

  it('桌面尺寸下同样画满 16 颗球', () => {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 1440, height: 900 }, { balls: rackState() }, 1)
    expect(countOf(ctx, 'drawImage')).toBe(16)
  })

  it('跳球时球体略微放大，但仍是 16 次绘制', () => {
    const ctx = createFakeCtx()
    const balls = rackState()
    const flying = balls[1]
    flying.z = 0.12
    drawScene(ctx, { width: 390, height: 844 }, { balls }, 2)
    expect(countOf(ctx, 'drawImage')).toBe(16)

    // 比大小而不是比具体数值：放大系数属于观感，改数值不该让测试红。
    const draws = ctx.calls.filter((c) => c.method === 'drawImage')
    const flyingIndex = balls.findIndex((b) => b.id === flying.id)
    const groundIndex = balls.findIndex((b) => b.id !== flying.id)
    expect(draws[flyingIndex].args[3] as number).toBeGreaterThan(draws[groundIndex].args[3] as number)
  })
})

describe('drawScene：台面', () => {
  it('六个袋口各画一个圆洞，中袋的剪口也是一段圆弧', () => {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: [] }, 1)
    // 6 个圆洞 + 中袋那两条（半圆）剪口 + 置球点 1 个 = 9。
    // 角袋的剪口是顺着斜边走的多边形，不是圆，所以这里不是 13。
    expect(countOf(ctx, 'arc')).toBeGreaterThanOrEqual(9)
  })

  it('中袋的剪口是「张口梯形 + 半圆」，不是一整圈圆齿', () => {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: [] }, 1)

    // 库边那道 evenodd 裁剪（带 arcTo 的是护角，跳过）里，六个缺口一共是
    // 4 个角袋三角形（各 3 条边）+ 2 个中袋（各 4 条边）。
    const methods = ctx.calls.map((c) => c.method)
    let clip = -1
    for (let i = 0; i < methods.length; i += 1) {
      if (methods[i] !== 'clip') {
        continue
      }
      const begin = methods.slice(0, i).lastIndexOf('beginPath')
      const seg = methods.slice(begin, i)
      if (seg.indexOf('arc') >= 0 && seg.indexOf('arcTo') < 0) {
        clip = i
        break
      }
    }
    expect(clip).toBeGreaterThan(-1)
    const begin = methods.slice(0, clip).lastIndexOf('beginPath')
    const seg = methods.slice(begin, clip)
    // 只挖一整圈圆的话，中袋这块一条 lineTo 都没有，库边上就是一圈圆齿。
    // 中袋现在是两条各自闭合的子路径（梯形 3 条折线 + 弓形 1 段弧），
    // 所以 4 个角袋 × 3 + 2 个中袋 × 3 = 18 条折线。
    expect(seg.filter((m) => m === 'lineTo').length).toBe(18)
    expect(seg.filter((m) => m === 'arc').length).toBe(2)
    // 角袋各 1 个 + 中袋各 2 个 = 8 个起点（台呢那块用 rect，不算 moveTo）。
    // 中袋两个起点是这次的关键：梯形与弓形必须各自闭合，串成一条会在
    // 折返点带出尖角，袋兜铺上去就是洞口两侧凸出来的一块。
    expect(seg.filter((m) => m === 'moveTo').length).toBe(8)
  })

  it('袋口整组裁在库边的圆角矩形里，木框角上不会多出黑圆', () => {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: [] }, 1)

    // 台呢那道裁剪是按缺口挖洞的 evenodd 路径（没有圆角），袋口这道才是圆角矩形。
    // 要守的是「圆洞画在一道圆角裁剪之内」：否则洞会盖到木框的四个圆角上，
    // 看起来就是木框角上多出一个黑圆。
    const methods = ctx.calls.map((c) => c.method)
    let guard = -1
    for (let i = 0; i < methods.length; i += 1) {
      if (methods[i] !== 'clip') {
        continue
      }
      const begin = methods.slice(0, i).lastIndexOf('beginPath')
      if (methods.slice(begin, i).indexOf('arcTo') >= 0) {
        guard = i
        break
      }
    }
    expect(guard).toBeGreaterThan(-1)

    // 六个圆洞都得在这道裁剪之后画，每个洞至少一次 arc。
    let holes = 0
    for (let i = guard; i < methods.length; i += 1) {
      if (methods[i] === 'arc') {
        holes += 1
      }
    }
    expect(holes).toBeGreaterThanOrEqual(6)
  })

  it('护角只裁掉台呢外沿那一块，不挖袋口缺口', () => {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: [] }, 1)

    // 护角那道裁剪是「木框圆角矩形 + 库边外沿矩形」的 even odd：圆角矩形是唯一带
    // arcTo 的子路径，再加上 evenodd 这个条件，才能和袋口外面那层「只按木框圆角裁」
    // 的裁剪区分开——后者同样有 4 段 arcTo，但没有 rect。
    const methods = ctx.calls.map((c) => c.method)
    let guard = -1
    for (let i = 0; i < methods.length; i += 1) {
      if (methods[i] !== 'clip') {
        continue
      }
      const args = ctx.calls[i].args.map((a) => String(a))
      if (args.indexOf('evenodd') < 0) {
        continue
      }
      const begin = methods.slice(0, i).lastIndexOf('beginPath')
      if (methods.slice(begin, i).indexOf('arcTo') >= 0) {
        guard = i
        break
      }
    }
    expect(guard).toBeGreaterThan(-1)

    const begin = methods.slice(0, guard).lastIndexOf('beginPath')
    const inPath = methods.slice(begin, guard)
    // 圆角矩形的 4 段 arcTo、4 条 lineTo、1 个起点、1 次闭合，外加库边外沿那一个 rect。
    expect(inPath.filter((m) => m === 'arcTo').length).toBe(4)
    expect(inPath.filter((m) => m === 'rect').length).toBe(1)
    // 只有一个子路径起点：袋口缺口一旦也算进这条 evenodd 路径，袋角正中就会被挖掉，
    // 那块正是护角最该亮的地方，看起来像袋角穿了个洞。
    expect(inPath.filter((m) => m === 'moveTo').length).toBe(1)
    expect(inPath.filter((m) => m === 'closePath').length).toBe(1)
  })

  it('六个洞都画在落袋判定的那个圆上', () => {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: [] }, 1)
    const t = fitTable({ width: 390, height: 844 }, TABLE_PADDING)

    // 洞的圆心、半径必须与 POCKETS 一致：视觉上差一点，球就会「看着进洞却被弹出来」。
    // 半径只允许比判定圆大一点点（重合剪口用的亚毫米级 padding）。
    for (const p of POCKETS) {
      const want = worldToScreen(t, p.x, p.y)
      const minR = metersToPx(t, p.radius)
      const found = ctx.calls.some((c) => {
        if (c.method !== 'arc') {
          return false
        }
        const [cx, cy, r] = c.args as number[]
        return Math.abs(cx - want.x) < 0.6 && Math.abs(cy - want.y) < 0.6 && r >= minR && r <= minR + 2
      })
      expect(found, `袋口 ${p.x},${p.y} 没画在判定圆上`).toBe(true)
    }
  })

  it('木框是圆角矩形，不是直角矩形', () => {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: [] }, 1)
    // 圆角由 4 段 arcTo 组成；两条边用 rect 的话这里是 0。
    expect(countOf(ctx, 'arcTo')).toBeGreaterThanOrEqual(8)
  })

  it('开球线只在 scene 要求时画，画的是台面宽度上的一条虚线', () => {
    const plain = createFakeCtx()
    drawScene(plain, { width: 390, height: 844 }, { balls: [] }, 1)
    expect(countOf(plain, 'setLineDash')).toBe(0)

    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: [], headString: true }, 1)
    // 瞄准线也用虚线，但这一帧没有瞄准层，所以场上的虚线只可能是开球线。
    expect(countOf(ctx, 'setLineDash')).toBe(1)

    // 线的两端取台面内沿的左右边界，y 是开球线，且必须是有限数。
    const t = fitTable({ width: 390, height: 844 }, TABLE_PADDING)
    const left = worldToScreen(t, 0, CUE_HEAD_STRING)
    const right = worldToScreen(t, TABLE_WIDTH, CUE_HEAD_STRING)
    const moves = ctx.calls.filter((c) => c.method === 'moveTo')
    const lines = ctx.calls.filter((c) => c.method === 'lineTo')
    expect(Number(moves[moves.length - 1].args[0])).toBeCloseTo(left.x, 3)
    expect(Number(lines[lines.length - 1].args[1])).toBeCloseTo(right.y, 3)
  })
})

describe('drawScene：瞄准层', () => {
  const aim: AimLayer = {
    cue: { x: 0.5944, y: 0.4557 },
    hit: { x: 0.5944, y: 1.1, kind: 'ball' },
    phi: Math.PI / 2,
    power: 0,
    locked: false,
  }

  it('有瞄准层时画虚线与幽灵球', () => {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: rackState(), aim }, 1)
    expect(countOf(ctx, 'setLineDash')).toBe(1)
    // 虚线一次 + 幽灵球一次。
    expect(countOf(ctx, 'stroke')).toBeGreaterThanOrEqual(2)
  })

  it('撞库时不画幽灵球，只画虚线', () => {
    const wallAim: AimLayer = {
      cue: { x: 0.5, y: 0.5 },
      hit: { x: 0.5, y: 1.9, kind: 'cushion' },
      phi: Math.PI / 2,
      power: 0,
      locked: false,
    }
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: rackState(), aim: wallAim }, 1)
    const strokesWithDash = ctx.calls.filter((c) => c.method === 'setLineDash')
    expect(strokesWithDash).toHaveLength(1)
  })

  it('母球与命中点重合时不画线，也不会除零', () => {
    const degenerate: AimLayer = {
      cue: { x: 0.5, y: 0.5 },
      hit: { x: 0.5, y: 0.5, kind: 'cushion' },
      phi: 0,
      power: 0,
      locked: false,
    }
    const ctx = createFakeCtx()
    expect(() =>
      drawScene(ctx, { width: 390, height: 844 }, { balls: rackState(), aim: degenerate }, 1),
    ).not.toThrow()
    expect(countOf(ctx, 'setLineDash')).toBe(0)
  })

  it('没有瞄准层时一条虚线都不画', () => {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: rackState(), aim: null }, 1)
    expect(countOf(ctx, 'setLineDash')).toBe(0)
  })

  it('打不了别人的球时：不给幽灵球和去向线，改画红圈加斜杠', () => {
    const blocked: AimLayer = { ...aim, forbidden: true, guides: { object: null, cue: null } }
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: rackState(), aim: blocked }, 1)

    // 虚线段只剩瞄准线本身：去向引导线（drawGuides 也会开一次虚线段）一条都没有。
    // 瞄准线留着是故意的，方向还得看得见，只是换成红色。
    expect(countOf(ctx, 'setLineDash')).toBe(1)

    const t = fitTable({ width: 390, height: 844 }, TABLE_PADDING)
    const radiusPx = metersToPx(t, BALL_RADIUS) * BALL_DRAW_SCALE
    const arcs = ctx.calls.filter((c) => c.method === 'arc')
    // 幽灵球是一倍球半径的圆，禁止符号是 1.5 倍。出现落在命中点上的一倍圆
    // 就说明该被压掉的幽灵球又画出来了。
    //
    // 不能只看半径：母球红点也有一个一倍半径的圆（画点之前裁在球内那一下），
    // 它在母球球心上，与命中点差着大半个台面。
    const ghostAt = worldToScreen(t, blocked.hit.x, blocked.hit.y)
    for (const arc of arcs) {
      if (Math.abs(Number(arc.args[2]) - radiusPx) > 0.5) {
        continue
      }
      const dx = Number(arc.args[0]) - ghostAt.x
      const dy = Number(arc.args[1]) - ghostAt.y
      expect(Math.hypot(dx, dy)).toBeGreaterThan(1)
    }
    // 禁止符号是唯一一个 1.5 倍半径的圆。它在球的图层之前画（球会压住杆与线），
    // 所以不能按「最后一次 arc」取——母球红点比它晚画。
    const sign = arcs.find((c) => Math.abs(Number(c.args[2]) - radiusPx * 1.5) < 0.5)
    expect(sign).toBeDefined()
    // 圆心 = 幽灵球心沿击球方向再走一个直径，屏幕 y 与 world y 反向。
    const hit = worldToScreen(t, blocked.hit.x, blocked.hit.y)
    expect(Number(sign!.args[0])).toBeCloseTo(hit.x + Math.cos(blocked.phi) * radiusPx * 2, 2)

    // 斜杠两端必须是有限数：NaN 传进 canvas 不报错，只是静默不画。
    const moves = ctx.calls.filter((c) => c.method === 'moveTo')
    const lines = ctx.calls.filter((c) => c.method === 'lineTo')
    expect(Number.isFinite(Number(moves[moves.length - 1].args[0]))).toBe(true)
    expect(Number.isFinite(Number(lines[lines.length - 1].args[1]))).toBe(true)
  })
})

describe('drawScene：球杆', () => {
  // translate 的参数就是杆头位置（屏幕坐标）。用它来验证「杆在母球后面」。
  //
  // 取最后一次：台呢的受光椭圆也要 translate+scale 一次（正圆压成横椭圆），
  // 它排在球杆之前，取第一次会拿到台面中心而不是杆头。
  function tipOf(ctx: FakeCtx): { x: number; y: number } {
    const calls = ctx.calls.filter((c) => c.method === 'translate')
    const call = calls[calls.length - 1]
    if (!call) {
      throw new Error('没有画杆')
    }
    return { x: Number(call.args[0]), y: Number(call.args[1]) }
  }

  const base: AimLayer = {
    cue: { x: 0.635, y: 0.635 },
    hit: { x: 0.635, y: 1.9, kind: 'cushion' },
    phi: Math.PI / 2,
    power: 0,
    locked: false,
  }

  it('瞄准时画一根杆，杆头在击球方向的反面', () => {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: rackState(), aim: base }, 1)

    // 球往 +y（台面远端）走，屏幕上是向上，所以杆头要在母球下方。
    const t = fitTable({ width: 390, height: 844 }, TABLE_PADDING)
    const center = worldToScreen(t, base.cue.x, base.cue.y)
    expect(tipOf(ctx).x).toBeCloseTo(center.x, 3)
    expect(tipOf(ctx).y).toBeGreaterThan(center.y)
  })

  it('力度越大杆子拉得越远', () => {
    const soft = createFakeCtx()
    drawScene(soft, { width: 390, height: 844 }, { balls: rackState(), aim: base }, 1)

    const hard = createFakeCtx()
    drawScene(
      hard,
      { width: 390, height: 844 },
      { balls: rackState(), aim: { ...base, power: 1, locked: true } },
      1,
    )

    expect(tipOf(hard).y).toBeGreaterThan(tipOf(soft).y)
  })

  it('杆头与先角各画一次，杆身是渐变的而不是纯色', () => {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: rackState(), aim: base }, 1)
    // 袋口的喇叭口也用线性渐变，所以这里不能断言恰好 1 个。
    expect(countOf(ctx, 'createLinearGradient')).toBeGreaterThanOrEqual(1)
    expect(countOf(ctx, 'fillRect')).toBeGreaterThanOrEqual(2)
  })
})

describe('drawScene：手中球虚影', () => {
  // 袋口也是用 arc 画的圆，所以不能直接数 arc 的总数。虚影是整帧最后画的一笔，
  // 拿「有虚影」与「没虚影」两次绘制相减，差出来的就是它。
  function callsWith(ghost: { x: number; y: number } | null): Call[] {
    const ctx = createFakeCtx()
    drawScene(ctx, { width: 390, height: 844 }, { balls: rackState(), ghost }, 1)
    return ctx.calls
  }

  // countIn 数某一类调用在给定调用序列里出现了几次。
  function countIn(calls: Call[], method: string): number {
    let n = 0
    for (const call of calls) {
      if (call.method === method) {
        n += 1
      }
    }
    return n
  }

  const spot = { x: 0.635, y: 0.9 }

  it('比没有虚影时多画两个圆：球身与外围虚线', () => {
    const plain = callsWith(null)
    const ghost = callsWith(spot)

    expect(countIn(ghost, 'arc')).toBe(countIn(plain, 'arc') + 2)

    // 球身是一个球径，虚线圈是它的 1.55 倍。
    const arcs = ghost.filter((c) => c.method === 'arc')
    const body = arcs[arcs.length - 2]
    const ring = arcs[arcs.length - 1]
    expect(Number(ring.args[2])).toBeCloseTo(Number(body.args[2]) * 1.55, 3)
  })

  it('虚影落在球心换算出来的屏幕位置上', () => {
    const t = fitTable({ width: 390, height: 844 }, TABLE_PADDING)
    const center = worldToScreen(t, spot.x, spot.y)
    const arcs = callsWith(spot).filter((c) => c.method === 'arc')
    const body = arcs[arcs.length - 2]
    expect(Number(body.args[0])).toBeCloseTo(center.x, 3)
    expect(Number(body.args[1])).toBeCloseTo(center.y, 3)
  })

  it('球身用径向渐变画，虚线圈画完把 dash 复位', () => {
    const plain = callsWith(null)
    const ghost = callsWith(spot)
    // 半透明感靠径向渐变：中间亮、边缘淡，和真球是同一个光源方向。
    expect(countIn(ghost, 'createRadialGradient')).toBe(countIn(plain, 'createRadialGradient') + 1)
    // 一次设 dash、一次复位。少了复位，之后所有描边都会变成虚线。
    expect(countIn(ghost, 'setLineDash')).toBe(2)
  })
})
