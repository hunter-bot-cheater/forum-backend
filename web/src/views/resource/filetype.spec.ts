import { describe, expect, it } from 'vitest'
import {
  ALLOWED_EXTS,
  MAX_BYTES,
  extLabel,
  extTone,
  fileExt,
  isAllowedFile,
  officeFlavor,
  previewKind,
  validatePick,
} from './filetype'

describe('fileExt', () => {
  it('取最后一个点之后的部分并转小写', () => {
    expect(fileExt('第 3.1 节.PDF')).toBe('.pdf')
    expect(fileExt('实验报告.docx')).toBe('.docx')
  })

  it('没有扩展名时返回空串', () => {
    expect(fileExt('README')).toBe('')
    expect(fileExt('')).toBe('')
  })

  it('点在开头或结尾都算没有扩展名', () => {
    expect(fileExt('.gitignore')).toBe('')
    expect(fileExt('报告.')).toBe('')
  })

  it('路径里的点不会干扰：只按文件名最后一段判断', () => {
    expect(fileExt('a.b/c.pdf')).toBe('.pdf')
  })
})

describe('isAllowedFile', () => {
  it('白名单里的扩展名都放行', () => {
    for (const ext of ALLOWED_EXTS) {
      expect(isAllowedFile('文件' + ext)).toBe(true)
    }
  })

  it('大小写不敏感', () => {
    expect(isAllowedFile('讲义.PDF')).toBe(true)
  })

  it('svg 与 html 故意不收', () => {
    // 这两种内联展示时是可执行页面，收进来等于开一个 XSS 入口。
    expect(isAllowedFile('图.svg')).toBe(false)
    expect(isAllowedFile('页.html')).toBe(false)
  })

  it('可执行文件与压缩格式之外的二进制都不收', () => {
    expect(isAllowedFile('木马.exe')).toBe(false)
    expect(isAllowedFile('镜像.iso')).toBe(false)
  })
})

describe('validatePick', () => {
  it('正常文件返回 null', () => {
    expect(validatePick({ name: '讲义.pdf', size: 1024 })).toBeNull()
  })

  it('没有扩展名要提示确认文件完整', () => {
    expect(validatePick({ name: '报告', size: 1024 })).toContain('没有扩展名')
  })

  it('不支持的扩展名给出可传类型', () => {
    expect(validatePick({ name: 'a.exe', size: 10 })).toContain('不支持')
  })

  it('空文件被挡掉', () => {
    expect(validatePick({ name: 'a.pdf', size: 0 })).toContain('空的')
  })

  it('超过 30 MB 被挡掉，正好 30 MB 放行', () => {
    // 边界要能过：用户选的文件恰好等于上限时不该被拒，
    // 服务端的 MaxBytesReader 也是「超过才拒」。
    expect(validatePick({ name: 'a.pdf', size: MAX_BYTES })).toBeNull()
    expect(validatePick({ name: 'a.pdf', size: MAX_BYTES + 1 })).toContain('30 MB')
  })
})

describe('extLabel', () => {
  it('去掉点、转大写', () => {
    expect(extLabel('.pdf')).toBe('PDF')
    expect(extLabel('.jpeg')).toBe('JPEG')
  })

  it('超过 4 个字符截断，避免撑破 40px 的小方块', () => {
    expect(extLabel('.webp')).toBe('WEBP')
    expect(extLabel('.xlsx')).toBe('XLSX')
  })

  it('空扩展名给一个兜底文案', () => {
    expect(extLabel('')).toBe('FILE')
    expect(extLabel('.')).toBe('FILE')
  })
})

describe('extTone', () => {
  it('图片、压缩包、文档分三档', () => {
    expect(extTone('.png')).toBe('image')
    expect(extTone('.zip')).toBe('zip')
    expect(extTone('.pdf')).toBe('doc')
    expect(extTone('.docx')).toBe('doc')
  })
})

describe('previewKind', () => {
  it('认识的直接透传', () => {
    expect(previewKind('image')).toBe('image')
    expect(previewKind('pdf')).toBe('pdf')
    expect(previewKind('office')).toBe('office')
    expect(previewKind('text')).toBe('text')
  })

  it('pending 单独成一档，不能并进 unsupported', () => {
    // 并进去的后果很具体：老格式上传后立刻显示「浏览器打不开」，
    // 而实际上服务端正在转，几秒后就能看了。
    expect(previewKind('pending')).toBe('pending')
  })

  it('其余一律按「下载后查看」处理', () => {
    expect(previewKind('none')).toBe('unsupported')
    expect(previewKind('')).toBe('unsupported')
    // 服务端将来加了新值而前端还没跟上时，不能白屏，要落到 unsupported。
    expect(previewKind('video')).toBe('unsupported')
  })
})

describe('officeFlavor', () => {
  it('两种 OOXML 分开，别拿错解析器', () => {
    expect(officeFlavor('.pptx')).toBe('pptx')
    expect(officeFlavor('.docx')).toBe('docx')
  })

  it('老版 Office 与其它格式不给解析器', () => {
    // .ppt/.doc 是 OLE 复合文档，前端两个库都读不了，只能下载。
    expect(officeFlavor('.ppt')).toBeNull()
    expect(officeFlavor('.doc')).toBeNull()
    expect(officeFlavor('.xlsx')).toBeNull()
    expect(officeFlavor('.pdf')).toBeNull()
  })
})
