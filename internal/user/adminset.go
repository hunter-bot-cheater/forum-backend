package user

import (
	"fmt"
	"sync"

	"gorm.io/gorm"

	"forum-backend/internal/model"
)

// AdminSet 是「谁是管理员」的进程内答案，判定一次请求只做一次哈希查找。
//
// 为什么不每次查库：管理接口虽然不热，但 RequireAdmin 会挂在所有管理路由上，
// 而且 /users/me 每次刷新页面都要判一次。更重要的是，中间件与 handler 都需要
// 同一个判定函数（见 middleware.AdminChecker 的注释），把它做成「每次都查库」
// 会让这两处对「查库失败算不算管理员」产生不同的默认值。
//
// 来源有两个，合在一起用：
//   - 配置里的 admin.user_ids：部署者的后门，改配置文件重启即生效，
//     用于「管理员账号丢了」这种救急场景；
//   - users.role = 'admin'：注册时用口令开通的账号，落在库里，重启后自动加载。
//
// 代价是新开通的管理员在其它实例上要等重启才生效。本项目只有一个 api 容器，
// 这点延迟换来的是热路径零查询，值得。
type AdminSet struct {
	mu  sync.RWMutex
	ids map[uint]struct{}
}

// NewAdminSet 加载配置白名单与库里所有 role='admin' 的账号。
//
// 查库失败直接报错让服务起不来：带着一个只认识白名单的管理员集合启动，
// 表现是「昨天还能用的管理后台今天 403」，排查成本远高于一次启动失败。
func NewAdminSet(db *gorm.DB, configured []uint) (*AdminSet, error) {
	set := &AdminSet{ids: make(map[uint]struct{}, len(configured)+4)}
	for _, id := range configured {
		set.add(id)
	}
	if db == nil {
		return nil, fmt.Errorf("user: admin set requires database")
	}

	var ids []uint
	if err := db.Model(&model.User{}).Where("role = ?", model.RoleAdmin).Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("user: load admin roles: %w", err)
	}
	for _, id := range ids {
		set.add(id)
	}
	return set, nil
}

// IsAdmin 判定一个用户 id 是不是管理员。
// 0 永远不是：未登录的请求取出的 id 是 0，放行等于把管理接口对全网开放。
func (s *AdminSet) IsAdmin(id uint) bool {
	if s == nil || id == 0 {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.ids[id]
	return ok
}

// Add 把一个刚注册的管理员加进集合，注册完立刻能用管理后台。
func (s *AdminSet) Add(id uint) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.add(id)
}

// Len 返回当前管理员数量，装配期用来打一条日志、也方便测试断言。
func (s *AdminSet) Len() int {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.ids)
}

// add 是内部无锁版本，只在已持有锁或构造期调用。
func (s *AdminSet) add(id uint) {
	if id != 0 {
		s.ids[id] = struct{}{}
	}
}
