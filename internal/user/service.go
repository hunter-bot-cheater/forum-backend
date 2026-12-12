package user

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"forum-backend/internal/domain"
	"forum-backend/internal/model"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// UserService 是用户模块的业务逻辑，目前只管注册与登录校验。
// 它直接持有 *gorm.DB，不经过 repository：这两个操作都只有一条 SQL，
// 多套一层只是把同样的调用挪个文件，真需要复用查询时再加。
type UserService struct {
	// db 是小写字段，包外不可访问：外部只能通过方法操作数据，
	// 不能绕过校验直接改库。
	db *gorm.DB
	// admin 是管理员注册的口令与登记表，由 ConfigureAdmin 在装配期填。
	// 零值表示「管理员注册通道关闭」，这是安全的默认：
	// 忘了配置时注册页只能建普通账号。
	admin AdminOptions
}

// NewUserService 由 router 在装配期调用一次，之后整个进程共用这一个实例。
func NewUserService(db *gorm.DB) *UserService {
	return &UserService{db: db}
}

// AdminRegistrar 接收刚注册成功的管理员 id。
// 接口只有这一个方法：user 包不该知道判定集是怎么存的（内存 map、Redis、还是别处）。
type AdminRegistrar interface {
	Add(userID uint)
}

// AdminOptions 是「管理员口令注册」的两个外部依赖。
type AdminOptions struct {
	// Token 是注册页选「管理员」时要填的口令。空字符串表示关闭这条通道，
	// 此时任何带 role=admin 的注册都会被拒。
	Token string
	// Registrar 在管理员注册成功后登记 id，让这个账号立刻能进管理后台。
	// 允许为 nil（测试里不关心判定集），此时只把 role 写进库。
	Registrar AdminRegistrar
}

// ConfigureAdmin 注入管理员注册的配置。
// 单独一个方法而不是塞进构造函数：绝大多数测试与调用方不需要管理员注册，
// 多一个参数会让它们全部传一个用不上的零值。
func (s *UserService) ConfigureAdmin(opts AdminOptions) {
	s.admin = opts
}

// bcrypt 只处理前 72 个字节，超长会直接返回错误而不是静默截断。
// 所以校验密码时必须把这个上限也挡掉，否则用户设了长密码却在注册时报错。
const bcryptMaxBytes = 72

// 用户名只允许字母、数字和下划线。正则先编译成包级变量，
// 每次注册都重新编译会白白多花一次解析开销。
var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)

// RegisterInput 是一次注册的入参。
//
// Role 为空按普通用户处理：老前端、脚本注册、测试都不会带这个字段，
// 把它们判成非法会平白打断已有的调用方。
type RegisterInput struct {
	Username string
	Password string
	// Role 取 "" / model.RoleUser / model.RoleAdmin。
	Role string
	// AdminToken 只在 Role 为 admin 时校验。
	AdminToken string
}

// Register 创建新用户，密码以 bcrypt 哈希形式入库。
// 返回的错误：domain.ErrInvalidInput（格式不对）、domain.ErrUserNameTaken（重名）、
// ErrBadAdminToken / ErrAdminRegisterClosed（管理员通道），以及包装过的数据库错误。
func (s *UserService) Register(ctx context.Context, in RegisterInput) (*model.User, error) {
	username, password := in.Username, in.Password
	// 先校验再动数据库，避免明显非法的请求打到库上。
	if err := validateCredentials(username, password); err != nil {
		return nil, err
	}

	role, err := s.resolveRole(in.Role, in.AdminToken)
	if err != nil {
		return nil, err
	}

	// 哈希开销由 bcrypt.DefaultCost 决定（默认 10，约几十毫秒），
	// 这个耗时是故意的：暴力破解每次尝试都要付同样的代价。
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	// 重名不靠「先查再插」，那样两个并发注册会同时查到不重名然后都插入。
	// 真正的保证是数据库上 username 的唯一索引：插入冲突时 GORM 返回 ErrDuplicatedKey。
	user := &model.User{Username: username, Password: string(hashed), Role: role}
	if err := s.db.WithContext(ctx).Create(user).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return nil, domain.ErrUserNameTaken
		}
		return nil, fmt.Errorf("create user: %w", err)
	}

	// 只有落库成功之后才登记：先登记的话，一次重名失败就会把
	// 一个根本不存在的 id 塞进判定集（虽然概率极低，但没必要留这种缝）。
	if role == model.RoleAdmin && s.admin.Registrar != nil {
		s.admin.Registrar.Add(user.ID)
	}
	return user, nil
}

// ErrBadAdminToken 表示管理员注册口令不对。
// 与 domain.ErrInvalidInput 分开：这条要回 403 而不是 400，
// 前端也要能把「口令错了」和「用户名格式错了」分开提示。
var ErrBadAdminToken = errors.New("user: bad admin register token")

// ErrAdminRegisterClosed 表示部署方根本没开管理员口令注册。
// 与口令错误分开说，是因为这两种情况的处理完全不同：
// 一个是「再想想口令」，另一个是「找站长要配置」。
var ErrAdminRegisterClosed = errors.New("user: admin registration is not enabled")

// resolveRole 把请求里的 role 归一化，并在声明要当管理员时校验口令。
func (s *UserService) resolveRole(raw, token string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", model.RoleUser:
		return model.RoleUser, nil
	case model.RoleAdmin:
		if strings.TrimSpace(s.admin.Token) == "" {
			return "", ErrAdminRegisterClosed
		}
		// 常量时间比较：普通 == 会在第一个不同的字节就返回，
		// 攻击者能靠响应时间一位一位地把口令试出来。
		expected := []byte(s.admin.Token)
		given := []byte(strings.TrimSpace(token))
		if subtle.ConstantTimeCompare(expected, given) != 1 {
			return "", ErrBadAdminToken
		}
		return model.RoleAdmin, nil
	default:
		// 未知角色一律拒：默默当成普通用户会让「我明明选了管理员」变成静默降级。
		return "", fmt.Errorf("%w: unknown role %q", domain.ErrInvalidInput, raw)
	}
}

// validateCredentials 校验用户名与密码的格式，失败统一返回 domain.ErrInvalidInput。
// 具体原因拼在错误信息里（只进日志），客户端只会看到「参数不符合要求」。
func validateCredentials(username, password string) error {
	if l := len(username); l < 3 || l > 32 {
		return fmt.Errorf("%w: username length must be 3-32", domain.ErrInvalidInput)
	}
	if !usernameRe.MatchString(username) {
		return fmt.Errorf("%w: username contains illegal characters", domain.ErrInvalidInput)
	}
	// 密码下限 8 位，上限就是 bcrypt 的 72 字节。
	if len(password) < 8 || len(password) > bcryptMaxBytes {
		return fmt.Errorf("%w: password length invalid", domain.ErrInvalidInput)
	}
	return nil
}

// Login 校验用户名密码，成功时返回用户记录（其中 Password 字段仍是哈希，不是明文）。
// 密码比对交给 bcrypt，它内部是按哈希重新计算再定长比较，天然能抵抗时序攻击。
func (s *UserService) Login(ctx context.Context, username, password string) (*model.User, error) {
	var user model.User
	if err := s.db.WithContext(ctx).Where("username = ?", username).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// 用户不存在与密码错误返回同一个错误：区别对待等于告诉攻击者哪些用户名已被注册。
			return nil, domain.ErrInvalidCredentials
		}
		// 数据库故障不是密码错误，保留上下文供服务端排查。
		return nil, fmt.Errorf("find user: %w", err)
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password)); err != nil {
		if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			return nil, domain.ErrInvalidCredentials
		}
		// 走到这里说明库里的哈希本身损坏了，属于数据问题，不能当成密码错。
		return nil, fmt.Errorf("compare password hash: %w", err)
	}
	return &user, nil
}
