package resource

// 本文件只放 HTTP 请求体与列表信封。
//
// 与 article 包的差别：那边的 service 返回数据库模型，DTO 负责裁剪；
// 这里的 service 直接返回已经裁好的 BoardView / ResourceView（定义在 service.go），
// 因为一条资料要拼接上传者、预览方式、板块名三样东西里的两样，
// 让 handler 再拼一次只会把「哪些字段能对外」这件事散到两个文件里。

// createBoardReq 是建板块的请求体。
//
// 没有 owner_id：创建者取自 token。让客户端指定作者等于允许任何人
// 用别人的名字开板块，而板块页会显示「谁开的」。
type createBoardReq struct {
	Name        string `json:"name" binding:"required"`
	Description string `json:"description"`
}

// boardListResp 是板块列表的返回。
//
// 不分页：板块数量在可预见规模里只有几十个，一次全返回比翻页简单，
// 前端也能在本地做搜索。真到几百个时再补分页。
type boardListResp struct {
	List []BoardView `json:"list"`
}

// resourceListResp 是板块内资料列表的返回。
// 四个字段与其它列表接口同口径（list/total/page/page_size），前端可以复用分页组件。
type resourceListResp struct {
	List     []ResourceView `json:"list"`
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
}
