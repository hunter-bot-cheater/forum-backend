// 资料文件的类型判断与前端预校验。
//
// 抽成独立文件而不是写在页面里，是因为三处要用同一份规则：
// 上传对话框（选中文件后先挡一遍）、列表行（选图标与配色）、详情页（预览不了的格式给提示）。
// 三处各写一份的话，最常见的结果是「上传时拒了 .md，列表里却认不出来」。
//
// 注意这里只做「体验层」的判断：真正的白名单在服务端（internal/resource/service.go），
// 文件头校验也在服务端。前端提前拦一次是为了让用户不用等 30 MB 传完才被告知格式不对，
// 不构成任何安全边界。

// MAX_BYTES 与后端 resource.max_bytes 的默认值一致（30 MB）。
// 这里写死一个常量而不是读接口：白名单与上限是产品规则，不是用户数据，
// 多一次「先问服务端能传多大」的请求，首屏就多一个串行等待。
// 服务端改了上限时，这里会先放行再被 413 拒掉，提示仍由后端给出。
export const MAX_BYTES = 30 * 1024 * 1024

// ALLOWED_EXTS 是服务端白名单的镜像，含点、全小写。
//
// 刻意不收 svg 与 html：这两种文件在浏览器里内联展示时就是一段可执行页面，
// 等于给任何人一个在本站域下发 XSS 的入口。服务端已经拒掉，
// 前端也不该把它们列进「可选文件」。
export const ALLOWED_EXTS = [
  '.pdf',
  '.jpg',
  '.jpeg',
  '.png',
  '.gif',
  '.webp',
  '.doc',
  '.docx',
  '.xls',
  '.xlsx',
  '.ppt',
  '.pptx',
  '.txt',
  '.md',
  '.zip',
]

// fileExt 取文件名里的扩展名，全小写、含点。
//
// 用 lastIndexOf 而不是 split('.')：文件名里可能有多个点（"第 3.1 节.pdf"），
// split 后取最后一段是对的，但长度判断更容易写错；这里只关心最后一个点之后的部分。
// 没有点或点在末尾时返回空串，交给调用方当成「不支持」。
export function fileExt(name: string): string {
  const clean = name.trim()
  const dot = clean.lastIndexOf('.')
  if (dot <= 0 || dot === clean.length - 1) {
    return ''
  }
  return clean.slice(dot).toLowerCase()
}

// isAllowedFile 判断扩展名在不在白名单里。
export function isAllowedFile(name: string): boolean {
  return ALLOWED_EXTS.includes(fileExt(name))
}

// validatePick 在选中文件之后立刻给一句人话，没问题时返回 null。
//
// 只检查「大小」和「扩展名」两件事。不检查文件名里有没有空格、中文、
// 括号——这些都是完全合法的文件名，拦下来只会让用户莫名其妙。
export function validatePick(file: { name: string; size: number }): string | null {
  const ext = fileExt(file.name)
  if (ext === '') {
    return '这个文件没有扩展名，请确认文件是完整的'
  }
  if (!ALLOWED_EXTS.includes(ext)) {
    return '不支持这种文件类型，可传 PDF、图片、Office 文档、TXT 或 ZIP'
  }
  if (file.size <= 0) {
    return '这个文件是空的，换一个吧'
  }
  if (file.size > MAX_BYTES) {
    return '文件不能超过 ' + String(MAX_BYTES >> 20) + ' MB'
  }
  return null
}

// extLabel 是列表左侧那个小方块里的字：PDF / DOCX / PNG。
// 超过 4 个字符就截断，方块只有 40px 宽，再长的字会溢出。
export function extLabel(ext: string): string {
  const label = ext.replace(/^\./, '').toUpperCase()
  if (label === '') {
    return 'FILE'
  }
  if (label.length > 4) {
    return label.slice(0, 4)
  }
  return label
}

// extTone 决定图标的配色分档。
//
// 分三档而不是每种格式一个颜色：列表里一排五颜六色的小方块看起来像标签云，
// 反而看不出「哪些是文档、哪些是图片」。三档足够区分「文档 / 图片 / 压缩包」。
export function extTone(ext: string): 'doc' | 'image' | 'zip' {
  if (['.jpg', '.jpeg', '.png', '.gif', '.webp'].includes(ext)) {
    return 'image'
  }
  if (ext === '.zip') {
    return 'zip'
  }
  return 'doc'
}

// previewKind 把服务端的 preview 字段翻成页面能直接用的几种形态。
//
// 服务端给的是 "image" / "pdf" / "office" / "text" / "pending" / "none"，
// 这里多返回一个 "unsupported"：浏览器打不开的格式（zip、xls、
// 超过转换上限的老版本 doc/ppt）在页面上要说「下载后查看」，
// 而不是留一块空白让人以为加载失败。
//
// office 这一档是「前端解析」：docx-preview / pptx-preview 在浏览器里把文件
// 拆成 HTML 渲染，还原度是近似的（字体、图表、动画会走样），
// 换来的是服务端不必为这两种格式做任何转换。
//
// pending 是「服务端正在把 .ppt / .doc 转成 PDF」，转换在后台排队跑，
// 页面拿到这个值就该隔几秒重取一次详情，转换完成会变成 pdf。
export type PreviewKind = 'image' | 'pdf' | 'office' | 'text' | 'pending' | 'unsupported'

export function previewKind(preview: string): PreviewKind {
  if (
    preview === 'image' ||
    preview === 'pdf' ||
    preview === 'office' ||
    preview === 'text' ||
    preview === 'pending'
  ) {
    return preview
  }
  return 'unsupported'
}

// officeFlavor 决定用哪个解析库。两种都是 zip + XML，但结构完全不同：
// 拿 pptx-preview 去读 docx 只会得到一片空白。
export type OfficeFlavor = 'pptx' | 'docx'

export function officeFlavor(ext: string): OfficeFlavor | null {
  if (ext === '.pptx') {
    return 'pptx'
  }
  if (ext === '.docx') {
    return 'docx'
  }
  return null
}
