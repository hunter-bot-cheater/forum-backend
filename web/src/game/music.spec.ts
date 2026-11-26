// 背景音乐表的用例。
//
// 音乐本身好不好听只能靠耳朵，但「表写错了」是能查的：一张按八分音符
// 排的表，某一行少写一个 token，播出来就是那一小节的后半段静音、
// 或者延音跨到下一小节——听感上是「卡了一下」，在浏览器里极难定位。
// 这里把结构性的东西全部钉死。
import { describe, expect, it } from 'vitest'
import { BEATS_PER_BAR, MUSIC, chordOf, parseNote } from './audio'

const tracks = Object.keys(MUSIC) as Array<keyof typeof MUSIC>

// loopSeconds 算一首曲子的循环时长：一小节 8 个八分音符，每拍 60/(bpm*2) 秒。
function loopSeconds(name: keyof typeof MUSIC): number {
  const def = MUSIC[name]
  const stepDur = 60 / (def.bpm * 2)
  return def.melody.length * BEATS_PER_BAR * stepDur
}

describe('背景音乐的谱子', () => {
  it('两首曲子都在', () => {
    expect(tracks).toContain('pool')
    expect(tracks).toContain('ddz')
  })

  it('每首曲子的旋律、和弦、鼓谱小节数一致，且每小节正好 8 拍', () => {
    for (const name of tracks) {
      const def = MUSIC[name]
      expect(def.melody.length).toBeGreaterThan(0)
      expect(def.chords.length).toBe(def.melody.length)
      expect(def.drums.length).toBe(def.melody.length)
      for (const bar of def.melody) {
        expect(bar.split(' ')).toHaveLength(BEATS_PER_BAR)
      }
      for (const bar of def.drums) {
        expect(bar).toHaveLength(BEATS_PER_BAR)
      }
    }
  })

  it('旋律里的音名都认得，延音前面必须有音', () => {
    for (const name of tracks) {
      for (const bar of MUSIC[name].melody) {
        const tokens = bar.split(' ')
        tokens.forEach((token, index) => {
          if (token === '.' || token === '-') {
            return
          }
          expect(parseNote(token), `${name} 第 ${index} 拍的 ${token}`).not.toBeNull()
        })
        // 一小节不能以延音开头：那是上一小节最后一个音漏了长度的信号。
        expect(tokens[0]).not.toBe('-')
      }
    }
  })

  it('和弦都能拆成根音与三度', () => {
    for (const name of tracks) {
      for (const chord of MUSIC[name].chords) {
        const minor = chord.endsWith('m')
        const root = minor ? chord.slice(0, -1) : chord
        expect(parseNote(`${root}4`), `${name} 的和弦 ${chord}`).not.toBeNull()
      }
    }
  })

  it('和弦根音按表走，不会全落回中央 C', () => {
    // 表里只写音名（'Am' / 'F'），chordOf 负责补第 4 八度。漏了这一层，
    // midiOf 拿到的是一串认不出的裸音名、全部退回 60，四段和声就一模一样。
    expect(chordOf('Am').root).toBe(parseNote('A4'))
    expect(chordOf('F').root).toBe(parseNote('F4'))
    expect(chordOf('Bm').third).toBe(3)
    expect(chordOf('D').third).toBe(4)
    for (const name of tracks) {
      const roots = new Set<number>()
      for (const chord of MUSIC[name].chords) {
        roots.add(chordOf(chord).root)
      }
      // 一首曲子至少要用到三个不同的根音，否则「和弦进行」名不副实。
      expect(roots.size, `${name} 的根音种类`).toBeGreaterThanOrEqual(3)
      // 也不该跑到中音区以外：根音定在第 4 八度（60~71）。
      for (const root of roots) {
        expect(root).toBeGreaterThanOrEqual(60)
        expect(root).toBeLessThanOrEqual(71)
      }
    }
  })

  it('循环不能太短，一段听两句就重来', () => {
    // 原来台球 4 小节（12.6 秒）、斗地主 8 小节（13.9 秒），玩家的原话是
    // 「这个音乐不要就这么短」。这里把下限钉在 45 秒：再短就回到那个毛病了。
    for (const name of tracks) {
      expect(loopSeconds(name), `${name} 的循环时长`).toBeGreaterThan(45)
    }
  })

  it('台球那首一件打击乐都不放，噪声只可能从这里进来', () => {
    // x/w/h 三件都是噪声合成的：x 是扫频正弦还算乐音，w 与 h 直接是
    // 带通/高通后的白噪声。台球是一首安静的曲子，这两件一响就是「嘶嘶」，
    // 玩家会直接说成「背景音乐是噪声」。所以 pool 的鼓谱必须全空。
    for (const bar of MUSIC.pool.drums) {
      expect(/[xwh]/.test(bar)).toBe(false)
    }
    // 斗地主反过来：木鱼与底鼓就是它的底色，不能一起删掉。
    expect(MUSIC.ddz.drums.join('')).toContain('w')
    expect(MUSIC.ddz.drums.join('')).toContain('x')
  })

  it('速度与音量都在能听的范围里', () => {
    for (const name of tracks) {
      const def = MUSIC[name]
      // 低于 60 会听着像慢放，高于 180 会像快进。
      expect(def.bpm).toBeGreaterThan(60)
      expect(def.bpm).toBeLessThan(180)
      expect(def.leadGain).toBeGreaterThan(0)
      expect(def.leadGain).toBeLessThan(0.5)
    }
  })
})

describe('parseNote', () => {
  it('A4 是 440Hz 对应的 MIDI 69', () => {
    expect(parseNote('A4')).toBe(69)
    expect(parseNote('C4')).toBe(60)
    expect(parseNote('F#5')).toBe(78)
  })

  it('认不出就返回 null，不要悄悄变成中央 C', () => {
    expect(parseNote('H4')).toBeNull()
    expect(parseNote('A')).toBeNull()
    expect(parseNote('A4b')).toBeNull()
  })
})
