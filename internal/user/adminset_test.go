package user

import (
	"testing"

	"forum-backend/internal/model"
	"forum-backend/internal/testutil"
)

// TestAdminSetLoadsWhitelistAndRoles 判定集要同时认「配置白名单」与「库里 role=admin」。
func TestAdminSetLoadsWhitelistAndRoles(t *testing.T) {
	db := testutil.NewDB(t)

	fromConfig := testutil.SeedUser(t, db, "from-config")
	fromRole := testutil.SeedUser(t, db, "from-role")
	plain := testutil.SeedUser(t, db, "plain")

	if err := db.Model(&model.User{}).Where("id = ?", fromRole.ID).
		Update("role", model.RoleAdmin).Error; err != nil {
		t.Fatalf("改成管理员失败: %v", err)
	}

	set, err := NewAdminSet(db, []uint{fromConfig.ID})
	if err != nil {
		t.Fatalf("构造 AdminSet 失败: %v", err)
	}

	if !set.IsAdmin(fromConfig.ID) {
		t.Error("配置白名单里的 id 应当是管理员")
	}
	if !set.IsAdmin(fromRole.ID) {
		t.Error("role=admin 的账号应当是管理员")
	}
	if set.IsAdmin(plain.ID) {
		t.Error("普通用户不该是管理员")
	}
	// 0 永远不是：未登录请求取出的 id 就是 0，放行等于把管理接口对全网开放。
	if set.IsAdmin(0) {
		t.Error("0 不该是管理员")
	}
	if got := set.Len(); got != 2 {
		t.Errorf("Len = %d, want 2", got)
	}

	// 新注册的管理员加进来之后立刻生效。
	set.Add(plain.ID)
	if !set.IsAdmin(plain.ID) {
		t.Error("Add 之后应当立刻能判定为管理员")
	}

	// 重复 Add 不该让计数涨上去。
	set.Add(plain.ID)
	set.Add(0)
	if got := set.Len(); got != 3 {
		t.Errorf("重复 Add 后 Len = %d, want 3", got)
	}
}

// TestAdminSetNilSafe 零值判定集要能安全地被问到——它可能出现在
// 「测试里没注入」或者「配置错了」的装配路径上，nil 时 panic 会很难查。
func TestAdminSetNilSafe(t *testing.T) {
	var set *AdminSet
	if set.IsAdmin(1) {
		t.Error("nil AdminSet 不该判任何人为管理员")
	}
	if set.Len() != 0 {
		t.Error("nil AdminSet 的 Len 应当是 0")
	}
	set.Add(1) // 不该 panic
}
