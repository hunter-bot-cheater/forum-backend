import request from '@/utils/request'

// 本文件是后端 internal/announcement 的镜像。
//
// 公告只有一份（后端是一张单行表），所以没有 id、没有列表、没有分页：
// 读的是「当前这份」，写的是「把当前这份换掉」。

// Announcement 是当前公告。
export interface Announcement {
  title: string
  // content 是纯文本，换行有意义（后端与前端都用 pre-wrap 渲染）。
  // 不做富文本：公告由管理员写，但富文本要配一套消毒规则，
  // 而这里真正需要的只是分行。
  content: string
  // published 只有管理端会看到 false：公开接口只回已发布的那份。
  published: boolean
  updated_at: string
  // version 是服务端算好的版本号（毫秒时间戳）。
  // 前端拿它和 localStorage 里记的「看过哪一版」比较，决定进站要不要弹。
  // 不要自己用 updated_at 拼：时间格式与精度以后可能变，版本号是稳定契约。
  version: number
}

// getAnnouncement 取当前公告。没有发布过时 data 是 null（不是 404）。
//
// 公开接口：还没登录的访客也要能看到，公告的作用就是在他们注册之前说清规矩。
export function getAnnouncement() {
  return request<Announcement | null>({
    url: '/announcement',
    method: 'get',
  })
}

// getAnnouncementDraft 取管理端的那份（含未发布的草稿）。
export function getAnnouncementDraft() {
  return request<Announcement | null>({
    url: '/admin/announcement',
    method: 'get',
  })
}

// saveAnnouncement 保存并决定是否发布。
//
// published=false 只存草稿：库里留着，游客看不到。
// 发布与存草稿是同一条接口：分成两条会让「先存草稿、再点发布」写两遍校验。
export function saveAnnouncement(data: { title: string; content: string; published: boolean }) {
  return request<Announcement>({
    url: '/admin/announcement',
    method: 'put',
    data,
  })
}
