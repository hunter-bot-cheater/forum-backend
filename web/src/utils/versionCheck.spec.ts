import { describe, expect, it } from 'vitest'
import { entryFromHtml, isStale, normalizeEntry } from './versionCheck'

describe('entryFromHtml', () => {
  it('取出生产构建的入口脚本', () => {
    const html =
      '<!doctype html><html><head><script type="module" crossorigin src="/assets/index-ByYf0wBT.js"></script></head></html>'
    expect(entryFromHtml(html)).toBe('/assets/index-ByYf0wBT.js')
  })

  it('开发期取 /src/main.ts', () => {
    const html = '<script type="module" src="/src/main.ts"></script>'
    expect(entryFromHtml(html)).toBe('/src/main.ts')
  })

  it('没有入口脚本时返回空串', () => {
    expect(entryFromHtml('<html><body>hi</body></html>')).toBe('')
  })
})

describe('normalizeEntry', () => {
  it('绝对地址只留路径', () => {
    expect(normalizeEntry('https://jiushixixi.xyz/assets/index-a.js')).toBe('/assets/index-a.js')
  })

  it('带查询串的只留路径', () => {
    expect(normalizeEntry('/assets/index-a.js?v=2')).toBe('/assets/index-a.js')
  })
})

describe('isStale', () => {
  it('同一个包不算过期', () => {
    expect(isStale('/assets/index-a.js', '/assets/index-a.js')).toBe(false)
    expect(isStale('/assets/index-a.js', 'https://host/assets/index-a.js')).toBe(false)
  })

  it('换了 hash 就算过期', () => {
    expect(isStale('/assets/index-a.js', '/assets/index-b.js')).toBe(true)
  })

  it('任一侧取不到时不催刷新', () => {
    expect(isStale('', '/assets/index-b.js')).toBe(false)
    expect(isStale('/assets/index-a.js', '')).toBe(false)
  })
})
