// 台球音效：全部用 Web Audio 现场合成，一个音频文件都不带。
//
// 为什么不外挂 mp3：
//   1. 撞击音要跟着力度变——力度越大越响、越脆。用采样就得为每一档录一份，
//      包里凭空多出几百 KB，而合成只是改两个参数；
//   2. 开球那一杆几十颗球几乎同时响，采样没法做「同一份素材叠三层还不糊」，
//      合成可以用压限器统一收；
//   3. 采集真实球房的录音有版权问题。
// 代价是「像不像真的」差一点，靠包络（3ms 起音、几十毫秒收尾）与滤波尽量
// 贴住「皮革撞硬球」那种短促、偏高、没有余音的手感。
//
// 浏览器不允许没有用户手势就出声，所以整套东西走 unlock()：真正创建
// AudioContext 的时机是页面第一次 pointerdown，在那之前所有调用都是空转。
import { sampleAt, type ShotFrame } from './animator'
import type { ShotEvent } from './protocol'
import { TABLE_LENGTH } from './table'

// SfxKind 是四类撞击音。结算、自由球那几个提示音不在这套事件流里，
// 由页面直接调 win()/lose()/freeBall()。
export type SfxKind = 'strike' | 'click' | 'cushion' | 'pocket'

// SfxCue 是「第几秒该响什么」。
//
// 它由一杆的事件流在开播前一次性算好（见 buildShotSfx），播放时按时间游标
// 往外放——这样不在每帧里扫一遍事件，也不会因为掉帧漏掉声音。
export interface SfxCue {
  t: number
  kind: SfxKind
  // 0~1，按撞击前的球速折算。越重越响，也越亮。
  gain: number
  // -1~1 左右声道：球在左半台就从左边响，右半台从右边响。
  pan: number
}

// 关掉音效记在这里，刷新页面仍然安静。
const STORAGE_KEY = 'forum_sound'
// 总音量。单个音的增益都按这个量级标定过，改它等于整体推子。
const MASTER_GAIN = 0.5

// readEnabled 读设置。没存过就是开——第一次进对局有声音才叫「默认背景音效」，
// 想安静的人按一下按钮即可，选择会记住。
function readEnabled(): boolean {
  try {
    return localStorage.getItem(STORAGE_KEY) !== 'off'
  } catch {
    return true
  }
}

// makeNoise 造一段 1 秒的白噪声，所有「撞击」都从它滤波得来。
//
// 复用同一份 buffer 而不是每次新建：BufferSource 只能播一次，但 buffer 可以
// 被任意多个 source 共享，几十次撞击也只占一份内存。
function makeNoise(ctx: AudioContext): AudioBuffer {
  const buffer = ctx.createBuffer(1, ctx.sampleRate, ctx.sampleRate)
  const data = buffer.getChannelData(0)
  for (let i = 0; i < data.length; i += 1) {
    data[i] = Math.random() * 2 - 1
  }
  return buffer
}

// ===== 背景音乐 =====
//
// 这里放的是一段用振荡器排出来的循环小曲，不是音频文件。
//
// 以前这一层是「两个低频正弦 + 一层低通噪声」，玩家听完的原话是
// 「背景音乐目前是噪声」——准确：那两个正弦固定在 A2/E3 不动，噪声填缝，
// 听起来就是电流嗡声。现在改成真的有旋律、有低音、有鼓点的循环。
//
// 仍然不放 mp3，理由和音效一样：不引版权音源、包里不多几十 MB。
// 代价是只能用合成器音色、编曲也简单——听得出调、不刺耳、能一直听，就够了。
//
// 两首曲子都按「每小节 8 个八分音符」写，一行为一小节：
//   旋律：音名（A4 / F#5），'.' 休止，'-' 延音（接着上一个音）
//   和弦：根音（D 大调 / 小调加 m），低音与和弦垫都从它推
//   鼓： 每拍一个字符，x = 底鼓，w = 木鱼，h = 沙锤，'.' 不敲

export type MusicTrack = 'pool' | 'ddz'

// 每小节 8 拍（八分音符）。所有表都按这个数写。
export const BEATS_PER_BAR = 8
// 每首曲子多少小节。三张表必须一样长（music.spec.ts 钉死），
// 循环长度 = BARS_PER_TRACK * BEATS_PER_BAR * 每拍时长。
//
// 原来台球 4 小节、斗地主 8 小节，循环一次才 13 秒上下——一段刚起头就重来，
// 玩家的反馈就是「音乐不要就这么短」。扩到 32 小节之后台球约 101 秒、
// 斗地主约 56 秒，一局基本听不到回头。
export const BARS_PER_TRACK = 32
// 音乐总音量。相对音效低一档：对局里该听见的是撞击声，音乐只是垫底。
const MUSIC_GAIN = 0.45

// 音名到半音数。parseNote 只认「音名 + 可选 # + 八度」这一种写法。
const SEMITONE: Record<string, number> = { C: 0, D: 2, E: 4, F: 5, G: 7, A: 9, B: 11 }

// 音名到 MIDI：C4 = 60。
// 认不出返回 null——曲子是写死的常量，写错了应该在用例里当场红，
// 而不是悄悄弹成中央 C。
export function parseNote(name: string): number | null {
  const match = /^([A-G])(#?)(\d)$/.exec(name)
  if (!match) {
    return null
  }
  return 12 * (Number(match[3]) + 1) + SEMITONE[match[1]] + (match[2] === '#' ? 1 : 0)
}

function midiOf(name: string): number {
  return parseNote(name) ?? 60
}

function midiToFreq(midi: number): number {
  return 440 * 2 ** ((midi - 69) / 12)
}

// chordOf 把 'D' / 'Bm' 拆成根音与三度的半音数：大调 4、小调 3。
// 和弦垫只铺根音、三度、五度三个音，正好够听出大小调。
//
// 表里只写音名不带八度，这里统一补成第 4 八度（低音再往下减 12、和弦垫减 12）。
// **必须补这层八度**——midiOf 拿到不带数字的 'A' 会退回中央 C（60），
// 于是整首曲子的和弦听起来一模一样，`chords` 那张表等于没写。
export function chordOf(name: string): { root: number; third: number } {
  const minor = name.endsWith('m')
  const root = midiOf(`${minor ? name.slice(0, -1) : name}4`)
  return { root, third: minor ? 3 : 4 }
}

// silentBars 造 count 个全空小节。
//
// 台球那首一件打击乐都不放，可三张表又必须一样长，鼓谱只能是一串空格子。
// 写成循环而不是抄 32 行 '........'：改 BARS_PER_TRACK 时只改一个数。
function silentBars(count: number): string[] {
  const bars: string[] = []
  for (let i = 0; i < count; i += 1) {
    bars.push('........')
  }
  return bars
}

// MusicDef 是一首曲子：速度、三张表，外加两三个音色开关。
export interface MusicDef {
  bpm: number
  melody: string[]
  chords: string[]
  drums: string[]
  // leadGain 是旋律音的单音音量，快曲子要压一点，不然盖过鼓。
  leadGain: number
  // pad 决定要不要铺持续和弦：慢曲子铺了是空气，快曲子铺了是一团糊。
  pad: boolean
  // bassFifth 决定第五拍要不要补一个五度，让低音走起来。
  bassFifth: boolean
}

// MUSIC 是曲库。台球要安静（一局好几分钟，节奏不能被音乐拽着走），
// 斗地主要热闹（一局几十秒，安静了像卡住）。
//
// 两首都按四段写（A / B / A' / 收尾），每段 8 小节，加起来 32 小节：
// 段落之间换音区、换和弦落点，听两三分钟不觉得在原地绕圈。
export const MUSIC: Record<MusicTrack, MusicDef> = {
  pool: {
    // 76 BPM 的慢板，Am - F - C - G 为主，中间插一次 Dm - E 转一下调色。
    // 旋律走 A 小调五声音阶（A C D E G），怎么排都不会撞。
    // **一件打击乐都不放**：台球厅里没人打拍子，而沙锤/木鱼都是用噪声
    // 合成的，在这首安静曲子里它们就是唯一的噪声来源（玩家反馈
    // 「背景音乐是噪声」，指的就是这条沙沙声）。
    bpm: 76,
    melody: [
      // A 段（1~8）：主题，低音区，只走到第 5 拍。
      'A4 . C5 . E5 . D5 -',
      'C5 . A4 . G4 - . .',
      'E5 . G5 . E5 . D5 .',
      'D5 . B4 . G4 - . .',
      'A4 . C5 . E5 . A5 .',
      'G5 . E5 . C5 - . .',
      'D5 . E5 . G5 . E5 .',
      'D5 - . . C5 - . .',
      // B 段（9~16）：整段抬高八度，最后 Dm - E 把和声拉回 A 小调。
      'E5 . A5 . C6 . A5 -',
      'G5 . E5 . D5 - . .',
      'C5 . E5 . G5 . A5 .',
      'G5 - . . E5 - . .',
      'A5 . G5 . E5 . D5 .',
      'C5 . D5 . E5 - . .',
      'D5 . C5 . A4 . G4 .',
      'A4 - - - . . . .',
      // A' 段（17~24）：主题回来，后半句换成往上走。
      'A4 . C5 . E5 . D5 -',
      'C5 . A4 . G4 - . .',
      'E5 . G5 . E5 . D5 .',
      'D5 . B4 . G4 - . .',
      'C5 . E5 . G5 . E5 .',
      'A4 . G4 . E4 - . .',
      'D4 . E4 . G4 . A4 .',
      'G4 - . . A4 - . .',
      // 收尾（25~32）：一句下行接一句上行，末小节停在主音上等下一轮。
      'E5 . D5 . C5 . A4 .',
      'C5 . A4 . G4 - . .',
      'E5 . G5 . D5 . B4 .',
      'D5 . B4 . G4 - . .',
      'A4 . C5 . E5 . A5 .',
      'G5 . E5 . D5 - . .',
      'C5 . D5 . E5 . G5 .',
      'A5 - - - . . . .',
    ],
    chords: [
      'Am', 'F', 'C', 'G', 'Am', 'F', 'C', 'G',
      'Am', 'F', 'C', 'G', 'Am', 'F', 'Dm', 'E',
      'Am', 'F', 'C', 'G', 'Am', 'F', 'C', 'G',
      'Am', 'F', 'C', 'G', 'Am', 'F', 'G', 'Am',
    ],
    drums: silentBars(BARS_PER_TRACK),
    leadGain: 0.2,
    pad: true,
    bassFifth: true,
  },
  ddz: {
    // 138 BPM，D 大调五声音阶（D E F# A B）——五声音阶天生带中国味，
    // 配上木鱼与底鼓就是斗地主那种「热闹但不吵」的底色。
    // 四段各 8 小节，每段结尾换个鼓点花，循环接缝处听不出是拼的。
    bpm: 138,
    melody: [
      // A 段（1~8）：主题，落在第 3 拍起。
      'D5 . E5 F#5 A5 . F#5 E5',
      'D5 - . B4 A4 - . .',
      'F#5 . A5 . B5 . A5 F#5',
      'E5 - . . D5 - . .',
      'D5 E5 F#5 A5 B5 - A5 F#5',
      'A5 . F#5 E5 D5 - . .',
      'B5 . A5 . F#5 . E5 D5',
      'E5 . D5 - . . . .',
      // B 段（9~16）：抬高到 A5 以上，末尾长音收在 D6 上。
      'A5 . B5 . A5 F#5 E5 .',
      'D5 . E5 . F#5 - . .',
      'B5 . A5 F#5 . E5 D5 .',
      'E5 - . . . . . .',
      'F#5 . A5 . B5 . D6 -',
      'B5 . A5 . F#5 - . .',
      'E5 . F#5 . A5 . B5 .',
      'A5 - - - . . . .',
      // A' 段（17~24）：主题换一种切法，重音挪到第 2 拍。
      'D5 . F#5 . A5 . F#5 .',
      'B4 . D5 . E5 - . .',
      'F#5 . E5 . D5 . B4 .',
      'E5 . A4 . B4 - . .',
      'D5 E5 F#5 A5 B5 . A5 .',
      'F#5 . E5 . D5 . B4 .',
      'A4 . B4 . D5 . E5 .',
      'D5 - - - . . . .',
      // 收尾（25~32）：一路往上冲到 D6，下一轮从 D5 重新起。
      'B5 . A5 . F#5 . E5 .',
      'D5 . E5 . F#5 . A5 .',
      'B5 . A5 . F#5 . D5 .',
      'E5 - . . F#5 - . .',
      'D6 . B5 . A5 . F#5 .',
      'A5 . B5 . D6 - . .',
      'E5 . F#5 . A5 . B5 .',
      'D6 - - - . . . .',
    ],
    chords: [
      'D', 'G', 'Bm', 'A', 'D', 'G', 'A', 'D',
      'D', 'G', 'Bm', 'A', 'D', 'G', 'A', 'D',
      'D', 'G', 'Bm', 'A', 'D', 'G', 'A', 'D',
      'D', 'G', 'Bm', 'A', 'D', 'G', 'A', 'D',
    ],
    drums: [
      // A 段：最朴素的两拍一敲。
      'x.w.x.w.',
      'x..hx.w.',
      'x.w.x.w.',
      'x..hx.w.',
      'x.w.x.w.',
      'x..hx.w.',
      'x.w.x.w.',
      'x..hx.ww',
      // B 段：第 5、6 小节加一个反拍木鱼，第 8 小节收两下。
      'x.w.x.w.',
      'x..hx.w.',
      'x.w.x.w.',
      'x..hx.w.',
      'x.w.x.ww',
      'x..hx.w.',
      'x.w.x.w.',
      'x..hx.ww',
      // A' 段：木鱼挪到第 3 拍，和旋律的重音错开。
      'x..wx.w.',
      'x..hx.w.',
      'x.w.x.w.',
      'x..hx.ww',
      'x.w.x.w.',
      'x..hx.w.',
      'x.w.x.w.',
      'x.wwx.ww',
      // 收尾：第 7 小节密一点，最后一小节用一串木鱼收干净。
      'x.w.x.w.',
      'x..hx.w.',
      'x.w.x.w.',
      'x..hx.ww',
      'x.w.x.w.',
      'x..hx.w.',
      'x.w.x.ww',
      'x.hhxwww',
    ],
    leadGain: 0.16,
    pad: false,
    bassFifth: true,
  },
}

// Sfx 是一套最小的合成器。做成类而不是一堆裸函数，是为了把 ctx、噪声 buffer、
// 音乐调度器这几样状态收在一处——它们必须共享同一个 AudioContext。
class Sfx {
  private ctx: AudioContext | null = null
  private master: GainNode | null = null
  private noise: AudioBuffer | null = null
  private enabledFlag = readEnabled()

  // 音乐调度器的状态。
  // musicTrack 是「页面想要的曲子」，由页面在挂载时设置、离开时置空；
  // 真正发声还要等 unlock()（浏览器不许没有手势就出声）。
  private musicTrack: MusicTrack | null = null
  private musicBus: GainNode | null = null
  // 总线末尾的低通。单独留一个引用是为了 stopMusic 时一起断开：
  // 只断 bus 的话它仍然挂在 master 上，反复进出对局会攒下一串空滤波器。
  private musicTop: BiquadFilterNode | null = null
  private musicTimer: ReturnType<typeof setInterval> | null = null
  private musicStep = 0
  private musicNext = 0

  get enabled(): boolean {
    return this.enabledFlag
  }

  // setEnabled 开关总音量并记住选择。
  //
  // 关掉要顺手停掉音乐：只把 master 拉到 0 的话，调度器还在跑，
  // 手机上一次对局要耗掉百分之几的电，而且下次打开会从「已经播到第几拍」接着响。
  setEnabled(on: boolean) {
    this.enabledFlag = on
    try {
      localStorage.setItem(STORAGE_KEY, on ? 'on' : 'off')
    } catch {
      // 隐私模式下写不进去，只是记不住选择，不影响本次对局。
    }
    if (on) {
      this.unlock()
      return
    }
    this.stopMusic()
  }

  // suspend 停掉音乐并释放 context。
  //
  // 离开对局页必须调它：那首循环是这一页的氛围，回到大厅还在响就成了
  // 「关不掉的背景音乐」。释放之后下次 unlock 会重新建一套，不用额外收拾。
  suspend() {
    this.stopMusic()
    // 没有起过音乐（一直静音、或还没解锁）时 context 可能还在：
    // 一并关掉，别让手机上留一个常驻的音频线程。
    if (!this.ctx) {
      return
    }
    const ctx = this.ctx
    this.ctx = null
    this.master = null
    this.noise = null
    this.musicBus = null
    void ctx.close()
  }

  // unlock 在第一次用户手势时调用：建 context、恢复它、起音乐。
  //
  // 重复调用是安全的（手势监听会一直挂着）：ctx 已存在、音乐已在播都直接返回。
  unlock() {
    const ctx = this.ensure()
    if (!ctx) {
      return
    }
    if (ctx.state === 'suspended') {
      void ctx.resume()
    }
    if (this.enabledFlag) {
      this.startMusic()
    }
  }

  // setMusic 指定这一页放哪首曲子，传 null 表示不要音乐。
  //
  // 页面挂载时调（这时候不许出声，记下来就行），第一次手势 unlock() 之后
  // 才真的响；离开页面调 setMusic(null) 或 suspend()。
  setMusic(track: MusicTrack | null) {
    if (this.musicTrack === track) {
      return
    }
    this.musicTrack = track
    this.stopMusic()
    // 只在 context 已经存在（页面上已经有过手势）时才真的起。
    // 挂载时调 setMusic 不该顺手建 context：Chrome 会对「没有手势就建
    // AudioContext」在控制台留一条警告，虽然不出声，但看着像出了错。
    if (track && this.enabledFlag && this.ctx) {
      this.unlock()
    }
  }

  // play 放一条撞击音。kind 之外的东西（力度、方位）都已经在 cue 里。
  play(cue: SfxCue) {
    if (!this.enabledFlag) {
      return
    }
    const ctx = this.ensure()
    if (!ctx || !this.master) {
      return
    }
    if (ctx.state === 'suspended') {
      void ctx.resume()
    }
    // 事件时间戳是「这一杆开始后第几秒」，播放时刻是「现在」：
    // 帧粒度 120Hz，最多晚 8 毫秒，人耳分不出来。
    const when = ctx.currentTime + 0.001
    if (cue.kind === 'strike') {
      this.strike(when, cue.gain, cue.pan)
      return
    }
    if (cue.kind === 'click') {
      this.click(when, cue.gain, cue.pan)
      return
    }
    if (cue.kind === 'cushion') {
      this.cushion(when, cue.gain, cue.pan)
      return
    }
    this.pocket(when, cue.pan)
  }

  // strike 是杆头击打母球：一声闷响加一点皮头摩擦的脆音。
  strike(when: number, gain: number, pan: number) {
    if (!this.enabledFlag) {
      return
    }
    this.burst(when, {
      dur: 0.03,
      freq: 1500,
      q: 0.9,
      gain: 0.16 + 0.16 * gain,
      filter: 'bandpass',
      pan,
    })
    this.tone(when, { freq: 96, dur: 0.09, gain: 0.12 + 0.12 * gain, pan })
  }

  // click 是球撞球：清脆的「嗒」。
  //
  // 噪声过带通给瞬态，再叠一颗 1.1kHz 的正弦给「实体」——纯噪声听起来像
  // 纸片摩擦，加了这一层才像硬球。力度越大带通越靠上，声音跟着变脆。
  click(when: number, gain: number, pan: number) {
    if (!this.enabledFlag) {
      return
    }
    this.burst(when, {
      dur: 0.026,
      freq: 1900 + 1300 * gain,
      q: 1.4,
      gain: 0.2 + 0.22 * gain,
      filter: 'bandpass',
      pan,
    })
    this.tone(when, { freq: 1080 + 240 * gain, dur: 0.032, gain: 0.1 + 0.14 * gain, pan })
  }

  // cushion 是撞库：比撞球闷，能量被橡皮吃掉大半。
  cushion(when: number, gain: number, pan: number) {
    if (!this.enabledFlag) {
      return
    }
    this.burst(when, {
      dur: 0.055,
      freq: 480,
      q: 0.8,
      gain: 0.16 + 0.2 * gain,
      filter: 'lowpass',
      pan,
    })
    this.tone(when, { freq: 104, dur: 0.07, gain: 0.08 + 0.1 * gain, pan })
  }

  // pocket 是落袋：一声下滑的「咚」，后面跟两下轻磕（球在袋筒里碰壁）。
  pocket(when: number, pan: number) {
    if (!this.enabledFlag) {
      return
    }
    this.tone(when, { freq: 250, freqTo: 68, dur: 0.17, gain: 0.3, pan })
    this.burst(when, {
      dur: 0.05,
      freq: 1100,
      q: 0.7,
      gain: 0.12,
      filter: 'lowpass',
      pan,
    })
    this.burst(when + 0.07, {
      dur: 0.03,
      freq: 900,
      q: 0.7,
      gain: 0.07,
      filter: 'lowpass',
      pan,
    })
    this.burst(when + 0.115, {
      dur: 0.026,
      freq: 780,
      q: 0.7,
      gain: 0.05,
      filter: 'lowpass',
      pan,
    })
  }

  // placeCue 是把手里的白球放到台面上：一声很轻的「嗒」，不要盖过对局。
  placeCue() {
    if (!this.enabledFlag) {
      return
    }
    const ctx = this.ensure()
    if (!ctx) {
      return
    }
    const when = ctx.currentTime + 0.001
    this.burst(when, {
      dur: 0.035,
      freq: 1200,
      q: 0.9,
      gain: 0.14,
      filter: 'lowpass',
      pan: 0,
    })
    this.tone(when, { freq: 190, dur: 0.05, gain: 0.1, pan: 0 })
  }

  // freeBall 是「拿到自由球」：两声上行的小提示，提示的是「现在该你摆球了」。
  freeBall() {
    this.notes([659.25, 880], 0.1, 0.14)
  }

  // chatIn 是收到对面发来的消息：两声上行的「叮咚」。
  //
  // 音量比 freeBall 低一档、音色用三角波：提示要听得见，但不能在玩家正瞄准时
  // 把人吓一跳。间隔也压得短，两句连着来才像聊天，不像连报两次警报。
  chatIn() {
    this.notes([880, 1174.66], 0.075, 0.1)
  }

  // chatOut 是自己把消息发出去：一声很轻的高音，只给自己一个「发出去了」的确认。
  chatOut() {
    this.notes([1318.51], 0.05, 0.06, 'sine')
  }

  // win 是这一局赢下来：一个上行大三和弦琶音，最后落在高八度。
  win() {
    this.notes([523.25, 659.25, 783.99, 1046.5], 0.11, 0.16)
  }

  // lose 是输了：三个下行音，音色比 win 暗一档（正弦 vs 三角）。
  lose() {
    this.notes([392, 329.63, 261.63], 0.15, 0.14, 'sine')
  }

  // notes 把一串音按固定间隔排成琶音。
  private notes(freqs: number[], gap: number, gain: number, type: OscillatorType = 'triangle') {
    if (!this.enabledFlag) {
      return
    }
    const ctx = this.ensure()
    if (!ctx) {
      return
    }
    const base = ctx.currentTime + 0.02
    for (let i = 0; i < freqs.length; i += 1) {
      this.tone(base + i * gap, { freq: freqs[i], dur: gap * 2.2, gain, pan: 0, type })
    }
  }

  // ensure 建 context 与主链路。没有 AudioContext（jsdom、老浏览器）时返回 null，
  // 上层一律当作「没声音」，不抛错——音效不该让对局挂掉。
  private ensure(): AudioContext | null {
    if (this.ctx) {
      return this.ctx
    }
    const Ctor =
      window.AudioContext ??
      (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext
    if (!Ctor) {
      return null
    }
    const ctx = new Ctor()
    const master = ctx.createGain()
    master.gain.value = MASTER_GAIN
    // 开球那一杆几十颗球几乎同一瞬间撞上，几十份增益直接叠加会削顶，
    // 听起来是「啪」一下爆音。压限器只在那一下压低，安静时一点不损失音量。
    const comp = ctx.createDynamicsCompressor()
    comp.threshold.value = -14
    comp.ratio.value = 6
    comp.attack.value = 0.003
    comp.release.value = 0.12
    master.connect(comp)
    comp.connect(ctx.destination)
    this.ctx = ctx
    this.master = master
    this.noise = makeNoise(ctx)
    return ctx
  }

  // startMusic 起背景音乐：把第一拍排进时间轴，然后交给 setInterval 续排。
  //
  // 音量刻意压到「关掉时才注意到刚才有声音」的程度：这是对局，不是听歌。
  private startMusic() {
    if (this.musicTimer !== null) {
      return
    }
    const track = this.musicTrack
    if (!track) {
      return
    }
    const ctx = this.ensure()
    if (!ctx || !this.master) {
      return
    }
    // 还没解锁（页面上没有过手势）就先不起：此刻排进去的音符不会出声，
    // 反而会把调度状态弄乱，之后永远起不来。
    if (ctx.state === 'suspended') {
      return
    }
    if (!this.musicBus) {
      const bus = ctx.createGain()
      bus.gain.value = MUSIC_GAIN
      // 总线末尾挂一个 4.5kHz 的低通。
      //
      // 木鱼与沙锤是噪声合成的，频谱一直铺到十几 kHz；手机小喇叭在中高频段
      // 效率极低，那一段放出来就是一条「嘶——」的底噪，听着不像乐器，
      // 像电流声。旋律最高的音是 B5（988Hz）、二次谐波也就 2kHz 出头，
      // 低通切在 4.5k 削掉的全是噪声成分，乐音一点不损失。
      const top = ctx.createBiquadFilter()
      top.type = 'lowpass'
      top.frequency.value = 4500
      top.Q.value = 0.6
      bus.connect(top)
      top.connect(this.master)
      this.musicBus = bus
      this.musicTop = top
    }
    this.musicStep = 0
    this.musicNext = ctx.currentTime + 0.12
    const tick = () => this.pumpMusic()
    tick()
    // 60ms 一跳、每次提前 0.25 秒排：这个余量足够扛住主线程卡顿，
    // 又不会因为排得太远而在暂停/切歌时留下一串已经定好时间的音符。
    this.musicTimer = setInterval(tick, 60)
  }

  // pumpMusic 把「接下来 0.25 秒内该响的拍子」一次性排进时间轴。
  //
  // 用「提前排 + 定时器只负责续排」而不是每个音符一个 setTimeout：
  // 定时器精度只有几十毫秒且会被主线程卡住，直接排进 AudioContext 的音符
  // 由音频线程按采样精度触发，这一点决定了鼓点听不听得出来是机器。
  private pumpMusic() {
    const ctx = this.ctx
    const track = this.musicTrack
    const bus = this.musicBus
    if (!ctx || !track || !bus) {
      return
    }
    const def = MUSIC[track]
    const stepDur = 60 / (def.bpm * 2)
    const horizon = ctx.currentTime + 0.25
    // 标签页切到后台时定时器会被节流到 1 秒一次，回来时 nextTime 已经落在过去，
    // 若照排就会把十几拍挤进同一瞬间（听感是「哗」一声）。落到过去太多就重新对齐，
    // 丢掉那几拍，曲子继续往下走。
    if (this.musicNext < ctx.currentTime - 0.05) {
      this.musicNext = ctx.currentTime + 0.05
    }
    let guard = 0
    while (this.musicNext < horizon && guard < 64) {
      this.scheduleStep(def, this.musicStep, this.musicNext, stepDur, bus)
      this.musicNext += stepDur
      this.musicStep = (this.musicStep + 1) % (def.melody.length * BEATS_PER_BAR)
      guard += 1
    }
  }

  // scheduleStep 排一拍：旋律、低音、和弦、鼓各看自己那张表。
  private scheduleStep(
    def: MusicDef,
    step: number,
    when: number,
    stepDur: number,
    bus: GainNode,
  ) {
    const bar = Math.floor(step / BEATS_PER_BAR) % def.melody.length
    const beat = step % BEATS_PER_BAR

    // 旋律：本拍不是休止也不是延音才起音，长度一直延到下一个音或小节末。
    const tokens = def.melody[bar].split(' ')
    const token = tokens[beat]
    if (token && token !== '.' && token !== '-') {
      let hold = 1
      while (beat + hold < BEATS_PER_BAR && tokens[beat + hold] === '-') {
        hold += 1
      }
      this.lead(when, midiToFreq(midiOf(token)), stepDur * hold * 0.92, def.leadGain, bus)
    }

    // 低音：每小节第一拍根音、第五拍五度。两个点就够撑住和声了。
    const chord = chordOf(def.chords[bar])
    if (beat === 0) {
      this.bass(when, midiToFreq(chord.root - 12), stepDur * 3.6, bus)
    } else if (beat === 4 && def.bassFifth) {
      this.bass(when, midiToFreq(chord.root - 5), stepDur * 2, bus)
    }

    // 和弦垫：只有慢曲子用，快曲子铺上去会糊成一团。
    // 铺在根音的低八度上：旋律在 A4~C6 一带活动，垫子必须贴在它下面，
    // 同一个八度会和旋律抢位置（听感是「主旋律被糊住了」）。
    if (def.pad && beat === 0) {
      this.pad(when, chord.root - 12, chord.third, stepDur * BEATS_PER_BAR, bus)
    }

    // 鼓：'x' 是底鼓、'w' 是木鱼（斗地主那种敲一下）、'h' 是轻的沙锤。
    const hit = def.drums[bar] ? def.drums[bar][beat] : undefined
    if (hit === 'x') {
      this.kick(when, bus)
    } else if (hit === 'w') {
      this.woodblock(when, bus)
    } else if (hit === 'h') {
      this.shaker(when, bus)
    }
  }

  // stopMusic 停掉音乐调度器并断开总线。
  //
  // 只清定时器不够：已经排进时间轴、未来 0.25 秒内的音符还会响，
  // 所以总线要一起断开。下次 startMusic 会新建一条总线。
  private stopMusic() {
    if (this.musicTimer !== null) {
      clearInterval(this.musicTimer)
      this.musicTimer = null
    }
    this.musicStep = 0
    this.musicNext = 0
    if (this.musicBus) {
      this.musicBus.disconnect()
      this.musicBus = null
    }
    if (this.musicTop) {
      this.musicTop.disconnect()
      this.musicTop = null
    }
  }

  // lead 是旋律音：三角波加一点点低通，软起音，听起来像八音盒。
  //
  // 不用正弦是因为它太「空」，一个音孤零零地挂着；三角波有泛音，
  // 几个音连起来才像在唱歌。低通把最刺的那层削掉，长时间听不累。
  private lead(when: number, freq: number, dur: number, gain: number, bus: GainNode) {
    const ctx = this.ctx
    if (!ctx) {
      return
    }
    const osc = ctx.createOscillator()
    osc.type = 'triangle'
    osc.frequency.setValueAtTime(freq, when)
    const filter = ctx.createBiquadFilter()
    filter.type = 'lowpass'
    filter.frequency.setValueAtTime(2600, when)
    const g = ctx.createGain()
    g.gain.setValueAtTime(0.0001, when)
    g.gain.exponentialRampToValueAtTime(gain, when + 0.02)
    g.gain.exponentialRampToValueAtTime(0.0001, when + dur)
    osc.connect(filter)
    filter.connect(g)
    g.connect(bus)
    osc.start(when)
    osc.stop(when + dur + 0.02)
  }

  // bass 是低音：正弦为主，叠一个八度上的弱三角波，手机小喇叭上才听得见。
  private bass(when: number, freq: number, dur: number, bus: GainNode) {
    const ctx = this.ctx
    if (!ctx) {
      return
    }
    const osc = ctx.createOscillator()
    osc.type = 'sine'
    osc.frequency.setValueAtTime(freq, when)
    const g = ctx.createGain()
    g.gain.setValueAtTime(0.0001, when)
    g.gain.exponentialRampToValueAtTime(0.34, when + 0.03)
    g.gain.exponentialRampToValueAtTime(0.0001, when + dur)
    osc.connect(g)
    g.connect(bus)
    osc.start(when)
    osc.stop(when + dur + 0.02)

    const top = ctx.createOscillator()
    top.type = 'triangle'
    top.frequency.setValueAtTime(freq * 2, when)
    const tg = ctx.createGain()
    tg.gain.setValueAtTime(0.0001, when)
    tg.gain.exponentialRampToValueAtTime(0.1, when + 0.03)
    tg.gain.exponentialRampToValueAtTime(0.0001, when + dur * 0.8)
    top.connect(tg)
    tg.connect(bus)
    top.start(when)
    top.stop(when + dur)
  }

  // pad 是持续和弦：根音、三度、五度三个三角波，起音要一两秒。
  //
  // 起音这么慢是有意的：它只负责把「空气」填上，不能让人听出和弦换了。
  private pad(when: number, root: number, third: number, dur: number, bus: GainNode) {
    const ctx = this.ctx
    if (!ctx) {
      return
    }
    for (const interval of [0, third, 7]) {
      const osc = ctx.createOscillator()
      osc.type = 'triangle'
      // 每个音偏一点点音分，三个波不会完全同相，听起来才不呆板。
      osc.frequency.setValueAtTime(midiToFreq(root + interval) * 1.001, when)
      const g = ctx.createGain()
      g.gain.setValueAtTime(0.0001, when)
      g.gain.exponentialRampToValueAtTime(0.05, when + Math.min(1.6, dur * 0.5))
      g.gain.exponentialRampToValueAtTime(0.0001, when + dur)
      osc.connect(g)
      g.connect(bus)
      osc.start(when)
      osc.stop(when + dur + 0.05)
    }
  }

  // kick 是底鼓：120Hz 滑到 50Hz 的短音，只给节奏一个落点。
  private kick(when: number, bus: GainNode) {
    const ctx = this.ctx
    if (!ctx) {
      return
    }
    const osc = ctx.createOscillator()
    osc.type = 'sine'
    osc.frequency.setValueAtTime(120, when)
    osc.frequency.exponentialRampToValueAtTime(48, when + 0.09)
    const g = ctx.createGain()
    g.gain.setValueAtTime(0.0001, when)
    g.gain.exponentialRampToValueAtTime(0.4, when + 0.006)
    g.gain.exponentialRampToValueAtTime(0.0001, when + 0.16)
    osc.connect(g)
    g.connect(bus)
    osc.start(when)
    osc.stop(when + 0.18)
  }

  // woodblock 是木鱼：极短的高频噪声加一颗 1.1kHz 的方波，一敲就没了。
  private woodblock(when: number, bus: GainNode) {
    const ctx = this.ctx
    if (!ctx || !this.noise) {
      return
    }
    const src = ctx.createBufferSource()
    src.buffer = this.noise
    src.loop = true
    const filter = ctx.createBiquadFilter()
    filter.type = 'bandpass'
    filter.frequency.setValueAtTime(2100, when)
    filter.Q.value = 3.2
    const g = ctx.createGain()
    g.gain.setValueAtTime(0.0001, when)
    g.gain.exponentialRampToValueAtTime(0.28, when + 0.002)
    g.gain.exponentialRampToValueAtTime(0.0001, when + 0.045)
    src.connect(filter)
    filter.connect(g)
    g.connect(bus)
    src.start(when)
    src.stop(when + 0.06)

    const osc = ctx.createOscillator()
    osc.type = 'square'
    osc.frequency.setValueAtTime(1120, when)
    const og = ctx.createGain()
    og.gain.setValueAtTime(0.0001, when)
    og.gain.exponentialRampToValueAtTime(0.12, when + 0.003)
    og.gain.exponentialRampToValueAtTime(0.0001, when + 0.05)
    osc.connect(og)
    og.connect(bus)
    osc.start(when)
    osc.stop(when + 0.06)
  }

  // shaker 是一声沙锤：高通噪声，很短很轻，用来填缝。
  private shaker(when: number, bus: GainNode) {
    const ctx = this.ctx
    if (!ctx || !this.noise) {
      return
    }
    const src = ctx.createBufferSource()
    src.buffer = this.noise
    src.loop = true
    const filter = ctx.createBiquadFilter()
    filter.type = 'highpass'
    filter.frequency.setValueAtTime(4200, when)
    const g = ctx.createGain()
    g.gain.setValueAtTime(0.0001, when)
    g.gain.exponentialRampToValueAtTime(0.05, when + 0.004)
    g.gain.exponentialRampToValueAtTime(0.0001, when + 0.045)
    src.connect(filter)
    filter.connect(g)
    g.connect(bus)
    src.start(when)
    src.stop(when + 0.06)
  }


  // burst 是一段带包络的滤波噪声，所有「撞击」的瞬态都靠它。
  private burst(
    when: number,
    opts: {
      dur: number
      freq: number
      q: number
      gain: number
      filter: BiquadFilterType
      pan: number
    },
  ) {
    const ctx = this.ctx
    const master = this.master
    if (!ctx || !master || !this.noise) {
      return
    }
    const src = ctx.createBufferSource()
    src.buffer = this.noise
    // 只有 1 秒素材，短包络内循环不到接缝处；不循环的话超过 1 秒会静音。
    src.loop = true
    const filter = ctx.createBiquadFilter()
    filter.type = opts.filter
    filter.frequency.value = opts.freq
    filter.Q.value = opts.q
    const g = ctx.createGain()
    // 起音 3 毫秒：从 0 直接跳到满值会有一声「咔」，那是包络本身的爆音。
    g.gain.setValueAtTime(0.0001, when)
    g.gain.exponentialRampToValueAtTime(Math.max(0.0002, opts.gain), when + 0.003)
    g.gain.exponentialRampToValueAtTime(0.0001, when + opts.dur)
    const panner = ctx.createStereoPanner()
    panner.pan.value = opts.pan
    src.connect(filter)
    filter.connect(g)
    g.connect(panner)
    panner.connect(master)
    src.start(when)
    src.stop(when + opts.dur + 0.02)
  }

  // tone 是一个（可选滑音的）正弦音。
  private tone(
    when: number,
    opts: {
      freq: number
      freqTo?: number
      dur: number
      gain: number
      pan: number
      type?: OscillatorType
    },
  ) {
    const ctx = this.ctx
    const master = this.master
    if (!ctx || !master) {
      return
    }
    const osc = ctx.createOscillator()
    osc.type = opts.type ?? 'sine'
    osc.frequency.setValueAtTime(opts.freq, when)
    if (opts.freqTo) {
      osc.frequency.exponentialRampToValueAtTime(opts.freqTo, when + opts.dur)
    }
    const g = ctx.createGain()
    g.gain.setValueAtTime(0.0001, when)
    g.gain.exponentialRampToValueAtTime(Math.max(0.0002, opts.gain), when + 0.004)
    g.gain.exponentialRampToValueAtTime(0.0001, when + opts.dur)
    const panner = ctx.createStereoPanner()
    panner.pan.value = opts.pan
    osc.connect(g)
    g.connect(panner)
    panner.connect(master)
    osc.start(when)
    osc.stop(when + opts.dur + 0.02)
  }
}

// 全局只有一个实例：AudioContext 是稀缺资源，浏览器给每个页面的数量有限
// （Safari 只给四个），每局新开一个会越来越哑。
export const sfx = new Sfx()

// 取某颗球在 t 时刻的速度（m/s 量级，但用「每秒多少米」的位移速率近似）。
//
// 事件本身不带撞击力度，只能从轨迹里反推：取事件前 20 毫秒的位置差。
// 20 毫秒是两帧半，够躲开关键帧坐标只保留 0.1 毫米的量化噪声。
function speedAt(frames: ReadonlyArray<ShotFrame>, id: string, t: number): number {
  const dt = 0.02
  const from = Math.max(0, t - dt)
  const before = findBall(frames, id, from)
  const at = findBall(frames, id, t)
  if (!before || !at) {
    return 0
  }
  return Math.hypot(at[0] - before[0], at[1] - before[1]) / (t - from || dt)
}

// findBall 取一帧里某颗球的位置，找不到（已经落袋）返回 null。
function findBall(frames: ReadonlyArray<ShotFrame>, id: string, t: number): [number, number] | null {
  const sample = sampleAt(frames, t)
  for (const ball of sample) {
    if (ball.id === id) {
      return [ball.x, ball.y]
    }
  }
  return null
}

// buildShotSfx 把一杆的事件流翻译成「第几秒响什么」。
//
// 力度只给击球音用（那是杆头打的），撞击音全部按撞击前的球速算——
// 一杆满力开球里既有 4 m/s 的正碰，也有撞了三次库之后 0.2 m/s 的轻碰，
// 统一用一个音量会让整杆听起来像一个人在鼓掌。
export function buildShotSfx(
  frames: ReadonlyArray<ShotFrame>,
  events: ReadonlyArray<ShotEvent>,
  power: number,
): SfxCue[] {
  const cues: SfxCue[] = []
  for (const event of events) {
    const pos = event.a ? findBall(frames, event.a, event.t) : null
    const pan = pos ? Math.max(-1, Math.min(1, (pos[0] / TABLE_LENGTH) * 2 - 1)) * 0.65 : 0
    if (event.type === 'stick_ball') {
      cues.push({ t: event.t, kind: 'strike', gain: clamp01(power), pan })
      continue
    }
    if (event.type === 'ball_pocket') {
      cues.push({ t: event.t, kind: 'pocket', gain: 1, pan })
      continue
    }
    // 撞球与撞库按相对速度取音量：撞球还要看对方那颗的来势，
    // 只看自己会把「静止的球被高速球撞」算成 0，那一下恰恰是最响的。
    let speed = event.a ? speedAt(frames, event.a, event.t) : 0
    if (event.type === 'ball_ball' && event.b) {
      speed = Math.max(speed, speedAt(frames, event.b, event.t))
    }
    if (event.type === 'ball_ball') {
      cues.push({ t: event.t, kind: 'click', gain: clamp01(speed / 3.2), pan })
      continue
    }
    if (event.type === 'cushion') {
      cues.push({ t: event.t, kind: 'cushion', gain: clamp01(speed / 3.2), pan })
    }
  }
  return cues
}

// clamp01 收进 0 到 1。速度上限按 3.2 m/s 折满：再快的碰撞听起来已经一样响了。
function clamp01(n: number): number {
  if (n < 0) {
    return 0
  }
  if (n > 1) {
    return 1
  }
  return n
}
