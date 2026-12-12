package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"forum-backend/pkg/response"
)

// AdminChecker 把一份用户 id 白名单转成判定函数，构造时建一次 map。
//
// 现在线上用的是 user.AdminSet（白名单 + 库里 role=admin 的账号），
// 这个函数保留下来是因为它有两个仍然成立的用途：
//   - 单元测试里造一个「只有 3 号是管理员」的判定，不必连库；
//   - 部署方想临时只放行某几个人时，它就是那份最小实现。
//
// 单独抽成函数而不是中间件内部自己建 map，是因为判定不止中间件要用：
// /users/me 也要告诉前端「当前登录者是不是管理员」，
// 前端据此决定菜单里要不要出现管理后台的入口。两边共用同一个判定函数，
// 才不会出现「菜单里有入口、点进去 403」。
func AdminChecker(adminIDs []uint) func(uint) bool {
	allowed := make(map[uint]struct{}, len(adminIDs))
	for _, id := range adminIDs {
		// 0 不是合法用户 id，即使配置里写了也要跳过，
		// 否则「未登录」的请求（取出的 id 是 0）会被当成管理员放行。
		if id != 0 {
			allowed[id] = struct{}{}
		}
	}
	return func(userID uint) bool {
		_, ok := allowed[userID]
		return ok
	}
}

// RequireAdmin 只放行判定函数认为是管理员的人，必须挂在 JWTAuth 之后。
//
// 它读的是 JWTAuth 写进 context 的 user id，所以顺序不能反：
// 挂在前面时谁都会拿到 0，结果是所有人都被拒，看起来像「管理员也进不去」。
//
// 参数是一个判定函数而不是白名单切片：管理员的来源有两个
// （配置白名单与库里 role=admin 的账号），中间件不该知道它们各自怎么存。
// 判定本身是一次哈希查找，热路径上没有额外开销。
func RequireAdmin(isAdmin func(uint) bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.GetUint(userIDKey)
		if !isAdmin(userID) {
			// 403 而不是 404：这里不隐藏资源，路径本身是公开已知的写接口，
			// 让人知道「你不是管理员」比假装接口不存在更好排查。
			response.ErrorWithCode(c, http.StatusForbidden, response.ErrCodeForbidden, "没有权限执行这个操作")
			c.Abort()
			return
		}
		c.Next()
	}
}
