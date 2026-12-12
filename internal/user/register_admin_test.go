package user

import (
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"forum-backend/internal/model"
	"forum-backend/internal/session"
	"forum-backend/internal/testutil"
	"forum-backend/pkg/jwt"
)

// fakeRegistrar 记录「注册成功后有没有把这个 id 交给判定集」。
// 真实实现是 user.AdminSet，但这里要验的是「服务有没有调 Add」，
// 拿一个只有切片的假对象看得更直接。
type fakeRegistrar struct {
	added []uint
}

func (f *fakeRegistrar) Add(userID uint) {
	f.added = append(f.added, userID)
}

// newAdminRouter 与 newAuthRouter 相同，但打开了管理员口令注册。
func newAdminRouter(t *testing.T, token string) (*gin.Engine, *fakeRegistrar, *UserService) {
	t.Helper()

	db := testutil.NewDB(t)
	rdb := testutil.NewRedis(t)
	manager, err := jwt.NewManager("test-secret-at-least-32-characters", 15*time.Minute, 7*24*time.Hour)
	if err != nil {
		t.Fatalf("NewManager() error = %v", err)
	}

	svc := NewUserService(db)
	registrar := &fakeRegistrar{}
	if token != "" {
		svc.ConfigureAdmin(AdminOptions{Token: token, Registrar: registrar})
	}

	h := NewUserHandler(svc, session.NewService(manager, rdb), NewLoginGuard(rdb),
		stubFollowStats{}, func(uint) bool { return false })

	r := gin.New()
	r.POST("/api/register", h.Register)
	return r, registrar, svc
}

// TestRegisterAdminRequiresToken 口令错的注册必须 403，而且一行用户都不该写进库。
// 静默降级成普通用户最危险：注册者以为自己拿到了管理员，实际没有，
// 而真正拿到管理员的是「口令随便填也能过」的那个版本。
func TestRegisterAdminRequiresToken(t *testing.T) {
	const token = "k3J9xQ2mZp7LwR4t"
	r, registrar, _ := newAdminRouter(t, token)

	for _, tc := range []struct{ name, body string }{
		{"口令错", `{"username":"mallory_one","password":"password123","role":"admin","admin_token":"wrong-token"}`},
		{"没带口令", `{"username":"mallory_two","password":"password123","role":"admin"}`},
		{"大小写与空格也算错", `{"username":"mallory_three","password":"password123","role":"admin","admin_token":" K3J9xQ2mZp7LwR4t "}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, env := do(t, r, http.MethodPost, "/api/register", tc.body)
			if w.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403, body=%s", w.Code, w.Body.String())
			}
			if env.Code == 0 {
				t.Errorf("错误响应的 code 不该是 0")
			}
		})
	}
	if len(registrar.added) != 0 {
		t.Errorf("失败的注册不该登记管理员: %v", registrar.added)
	}
}

// TestRegisterAdminWithToken 口令正确时落库角色是 admin，并且立刻登记进判定集。
func TestRegisterAdminWithToken(t *testing.T) {
	const token = "k3J9xQ2mZp7LwR4t"
	r, registrar, svc := newAdminRouter(t, token)

	w, env := do(t, r, http.MethodPost, "/api/register",
		`{"username":"root_admin","password":"password123","role":"admin","admin_token":"`+token+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
	}
	if env.Code != 0 {
		t.Fatalf("code = %d, msg=%s", env.Code, env.Message)
	}

	// 库里写的是 admin，不是默认的 user。
	var row model.User
	if err := svc.db.Where("username = ?", "root_admin").First(&row).Error; err != nil {
		t.Fatalf("读库失败: %v", err)
	}
	if row.Role != model.RoleAdmin {
		t.Errorf("role = %q, want %q", row.Role, model.RoleAdmin)
	}
	// 注册成功就要能立刻进后台，不能等重启。
	if len(registrar.added) != 1 || registrar.added[0] != row.ID {
		t.Errorf("registrar.added = %v, want [%d]", registrar.added, row.ID)
	}
}

// TestRegisterClosedWhenTokenNotConfigured 没配口令时，role=admin 一律拒绝，
// 文案要指向「本站没开这条通道」而不是「口令错」——后者会让人一直试口令。
func TestRegisterClosedWhenTokenNotConfigured(t *testing.T) {
	r, registrar, _ := newAdminRouter(t, "")

	w, env := do(t, r, http.MethodPost, "/api/register",
		`{"username":"wannabe","password":"password123","role":"admin","admin_token":"anything"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
	if len(registrar.added) != 0 {
		t.Errorf("关闭时不该登记管理员: %v", registrar.added)
	}
	if env.Message == "" {
		t.Error("错误响应应当带一句可读的说明")
	}
}

// TestRegisterPlainUserIgnoresToken 普通注册不受影响，也不受口令配置影响。
func TestRegisterPlainUserIgnoresToken(t *testing.T) {
	const token = "k3J9xQ2mZp7LwR4t"

	for _, tc := range []struct {
		name  string
		token string
		body  string
	}{
		{"没配口令时普通注册", "", `{"username":"alice","password":"password123"}`},
		{"配了口令但选用户", token, `{"username":"bob","password":"password123","role":"user"}`},
		{"空空如也的 role", token, `{"username":"carol","password":"password123","role":""}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, registrar, svc := newAdminRouter(t, tc.token)
			if w, env := do(t, r, http.MethodPost, "/api/register", tc.body); w.Code != http.StatusOK {
				t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
			} else if env.Code != 0 {
				t.Fatalf("code = %d, msg=%s", env.Code, env.Message)
			}
			if len(registrar.added) != 0 {
				t.Errorf("普通注册不该登记管理员: %v", registrar.added)
			}

			var n int64
			if err := svc.db.Model(&model.User{}).Where("role = ?", model.RoleAdmin).Count(&n).Error; err != nil {
				t.Fatalf("统计失败: %v", err)
			}
			if n != 0 {
				t.Errorf("库里出现了 %d 个 admin", n)
			}
		})
	}
}

// TestRegisterUnknownRole 未定义的角色直接 400，不能悄悄建一个普通用户。
func TestRegisterUnknownRole(t *testing.T) {
	r, _, _ := newAdminRouter(t, "k3J9xQ2mZp7LwR4t")

	w, _ := do(t, r, http.MethodPost, "/api/register",
		`{"username":"dave","password":"password123","role":"superuser"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}
