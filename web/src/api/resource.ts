import axios from 'axios'
import request from '@/utils/request'

// 本文件是后端 internal/resource 的镜像，字段名保持 snake_case。
//
// 与 article / message 的 Brief 不同，这里的上传者只有 name 一个名字字段：
// 后端 BoardView / ResourceView 里的 Uploader 是 {id, name, avatar_url}，
// 不是 {username, nickname}。展示名已经由服务端按「昵称为空就用用户名」算好，
// 前端直接渲染 name，不要自己再拼一遍——两处拼法迟早不一致。

// Uploader 是板块创建者或资料上传者。
export interface Uploader {
  id: number
  name: string
  avatar_url: string
}

// Board 是一个资料板块，比如「软件安全」「算法竞赛」。
export interface Board {
  id: number
  name: string
  description: string
  owner: Uploader
  // resource_count 是板块里的资料条数，由服务端用子查询算出来。
  // 空板块是 0 而不是 null，可以直接渲染成「N 份资料」。
  resource_count: number
  created_at: string
}

// Resource 是一条资料。
export interface Resource {
  id: number
  board_id: number
  // board_name 方便资料详情页显示「属于哪个板块」，
  // 列表页也用不到，但多带一个字符串比再发一次请求划算。
  board_name: string
  title: string
  description: string
  // filename 是上传时的原始文件名，下载下来的文件名就是它。
  filename: string
  // ext 含点、全小写，例如 ".pdf"。用它选图标与文案，不要解析 filename，
  // 因为后端是按 ext 落盘与判定类型的，两处口径必须一致。
  ext: string
  mime: string
  size: number
  download_count: number
  uploader: Uploader
  // preview 告诉前端怎么展示："image" 用 img，"pdf" 用 iframe，
  // "none" 只给下载按钮。判定在服务端做，前端不按扩展名再猜一遍：
  // 新增一种可预览格式时只改后端白名单，页面不用动。
  preview: 'image' | 'pdf' | 'none'
  created_at: string
}

export interface BoardListResp {
  list: Board[]
}

export interface ResourceListResp {
  list: Resource[]
  total: number
  page: number
  page_size: number
}

// listBoards 拉全部板块，按新到旧。不分页：板块只有几十个。
export function listBoards() {
  return request<BoardListResp>({
    url: '/boards',
    method: 'get',
  })
}

// getBoard 取单个板块（名称、说明、资料数、创建者）。
export function getBoard(id: number) {
  return request<Board>({
    url: '/boards/' + String(id),
    method: 'get',
  })
}

// createBoard 建板块。创建者取自 token，这里不传作者 id。
export function createBoard(name: string, description: string) {
  return request<Board>({
    url: '/boards',
    method: 'post',
    data: { name, description },
  })
}

// listResources 拉一个板块里的资料，按新到旧分页。
// keyword 只匹配标题；空串不发送，免得日志里出现无意义的 keyword=。
export function listResources(boardId: number, page = 1, pageSize = 10, keyword = '') {
  const params: Record<string, number | string> = { page, page_size: pageSize }
  const kw = keyword.trim()
  if (kw !== '') {
    params.keyword = kw
  }
  return request<ResourceListResp>({
    url: '/boards/' + String(boardId) + '/resources',
    method: 'get',
    params,
  })
}

// searchResources 跨全部板块按标题搜资料，空关键词等于「最新资料」。
//
// 与 listResources 分开而不是共用一个函数：那个接口要求板块存在，
// 而「找一份忘了放在哪个板块的课件」正是这里的场景。
// 结果里每条都带 board_name，列表里可以直接显示出处。
export function searchResources(page = 1, pageSize = 10, keyword = '') {
  const params: Record<string, number | string> = { page, page_size: pageSize }
  const kw = keyword.trim()
  if (kw !== '') {
    params.keyword = kw
  }
  return request<ResourceListResp>({
    url: '/resources',
    method: 'get',
    params,
  })
}

// getResource 取一条资料的详情。
export function getResource(id: number) {
  return request<Resource>({
    url: '/resources/' + String(id),
    method: 'get',
  })
}

// deleteResource 删除一条资料。只删记录，磁盘文件由服务端的清理任务回收。
export function deleteResource(id: number) {
  return request<null>({
    url: '/resources/' + String(id),
    method: 'delete',
  })
}

// resourceFileUrl 拼出文件的直链，用于 <img>、<iframe> 与下载按钮。
//
// 不使用 request()：这几个场景是浏览器自己发请求（img 的 src、iframe 的 src、
// a[download] 的 href），走不了 axios 的拦截器，也就不需要 token——
// 资料读接口是公开的，谁都能看。
//
// baseURL 与 utils/request.ts 取同一个来源，避免「接口走代理、文件走别处」。
const apiBase = import.meta.env.VITE_API_BASE_URL || '/api'

export function resourceFileUrl(id: number, download = false): string {
  const url = apiBase + '/resources/' + String(id) + '/file'
  // dl=1 才会让服务端回 attachment 并计一次下载数；
  // 预览传 false，避免「点开看一眼」把下载量刷上去。
  return download ? url + '?dl=1' : url
}

// resourcePreviewUrl 拼出页内预览要读的地址。
//
// 和 file 分开是因为老格式（.ppt / .doc）有两份文件：
// 原件用来下载，后台转出来的 PDF 用来在页面里看。
// 服务端按记录自己选，前端不用判断格式。
export function resourcePreviewUrl(id: number): string {
  return apiBase + '/resources/' + String(id) + '/preview'
}

// uploadResource 上传一个文件到指定板块。
//
// 不要把 Content-Type 写死成 multipart/form-data：boundary 是浏览器现生成的，
// 手写会让服务端解析不出字段（与 uploadAvatar 同一个坑）。
// 超时给 5 分钟：手机上 30 MB 的课件传几分钟是正常的，默认 10 秒必断。
//
// onProgress 用于上传进度条。只有浏览器能算「已发送字节 / 总字节」，
// 服务端在收完之前不会回任何东西，所以进度条必须由前端自己驱动。
//
// quiet 关掉全局错误提示：批量上传时十个文件同时失败，会叠出十条红条，
// 而每条错因（超配额、限流、格式不对）已经写在那一行文件后面了。
// 这里自己把服务端的 message 转成 Error 抛出去，队列那边直接显示。
//
// signal 让「取消」真的能停下正在传的那几个：不传的话 axios 会一直发到完，
// 用户点了取消还在偷偷占带宽。
export interface UploadResourceOptions {
  onProgress?: (percent: number) => void
  quiet?: boolean
  signal?: AbortSignal
}

export function uploadResource(
  boardId: number,
  file: File,
  title: string,
  description: string,
  options: UploadResourceOptions = {},
) {
  const form = new FormData()
  // 文件名单独带上：服务端从 multipart 的 filename 里取原始名字，
  // 用来做下载时的文件名与「标题留空时用文件名」的回退。
  form.append('file', file, file.name)
  if (title.trim() !== '') {
    form.append('title', title.trim())
  }
  if (description.trim() !== '') {
    form.append('description', description.trim())
  }
  return request<Resource>({
    url: '/boards/' + String(boardId) + '/resources',
    method: 'post',
    data: form,
    timeout: 300000,
    quiet: options.quiet,
    signal: options.signal,
    onUploadProgress: (event) => {
      if (!options.onProgress) {
        return
      }
      // total 在部分浏览器上是 undefined（没有 Content-Length 时）。
      // 这时不猜百分比，保持 0，让进度条停在起点而不是跳到 100% 骗人。
      if (!event.total) {
        return
      }
      const percent = Math.floor((event.loaded / event.total) * 100)
      options.onProgress(Math.min(99, percent))
    },
  }).catch((err: unknown) => {
    // 静默模式下没人弹提示，错误文案会直接显示在那一行文件后面，
    // 所以这里把 axios 的「Request failed with status code 413」
    // 换成服务端给的人话（「文件不能超过 30 MB」）。
    if (axios.isCancel(err)) {
      throw new Error('已取消')
    }
    const message = (err as { response?: { data?: { message?: string } } })?.response?.data?.message
    throw new Error(message || (err instanceof Error ? err.message : '上传失败'))
  })
}
