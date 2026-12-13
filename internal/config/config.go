// Package config 负责加载项目配置（viper）。
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/spf13/viper"
)

// Config 对应 config.yaml 的整体结构，一个字段对应 yaml 里的一个顶层键。
// mapstructure 标签写的是 yaml 里的键名，两者不一致时以标签为准。
// 新增配置项的标准动作：加字段 + 加 mapstructure 标签 + 在 Load 里决定要不要给默认值。
type Config struct {
	Server    ServerConfig    `mapstructure:"server"`
	MySQL     MySQLConfig     `mapstructure:"mysql"`
	Redis     RedisConfig     `mapstructure:"redis"`
	JWT       JWTConfig       `mapstructure:"jwt"`
	WS        WSConfig        `mapstructure:"ws"`
	RateLimit RateLimitConfig `mapstructure:"rate_limit"`
	CORS      CORSConfig      `mapstructure:"cors"`
	Log       LogConfig       `mapstructure:"log"`
	Metrics   MetricsConfig   `mapstructure:"metrics"`
	Admin     AdminConfig     `mapstructure:"admin"`
	LLM       LLMConfig       `mapstructure:"llm"`
	Upload    UploadConfig    `mapstructure:"upload"`
	Pool      PoolConfig      `mapstructure:"pool"`
	Resource  ResourceConfig  `mapstructure:"resource"`
}

// ResourceConfig 是资料板块的文件落盘参数，含义见 internal/resource。
//
// 与 UploadConfig 分开而不是复用：头像必须重编码成 256 px 小图，
// 资料必须原样保存一个字节都不能动，两者的上限与目录都不该混在一起。
type ResourceConfig struct {
	// Dir 是资料根目录。生产的容器里指向数据卷，重建镜像不会把课件带走。
	Dir string `mapstructure:"dir"`
	// MaxBytes 是单个文件上限（字节），默认 30 MB。
	MaxBytes int64 `mapstructure:"max_bytes"`
	// UserQuotaBytes 是每个用户的总占用上限（字节），默认 300 MB。
	UserQuotaBytes int64 `mapstructure:"user_quota_bytes"`
	// AccelPrefix 非空时下载交给 Nginx 发字节，Go 只回一个 X-Accel-Redirect 头。
	// 留空表示由 Go 自己发文件，本机开发够用，但会占住一个后端连接直到传完。
	AccelPrefix string `mapstructure:"accel_prefix"`
	// ConvertBin 是 LibreOffice 的 soffice 路径，例如 /usr/bin/soffice。
	// 配置了它，.ppt / .doc 上传后会在后台转一份 PDF 供页内预览；
	// 留空表示不做转换，这两种文件只给下载按钮。
	// 本机开发一般没有 LibreOffice，留空即可。
	ConvertBin string `mapstructure:"convert_bin"`
	// ConvertMaxBytes 是允许转换的单文件上限（字节），默认 10 MB。
	// 超过的文件不转：LibreOffice 转一份 17 MB 的课件要 3 分钟、近 500 MB 内存，
	// 这台 2 核 1.7G 的机器经不起，宁可让用户下载看。
	ConvertMaxBytes int64 `mapstructure:"convert_max_bytes"`
}

// PoolConfig 是 2D 台球对战的外部依赖配置。
//
// 物理算在独立的 pool-sim 容器里，这里只需要知道它在哪里、一杆读秒多久。
// 仿真服务的地址不写进代码：本机是 127.0.0.1:8000，容器网络里是 pool-sim:8000。
type PoolConfig struct {
	// SimURL 是 pool-sim 的根地址，不带路径。
	SimURL string `mapstructure:"sim_url"`
	// TurnTimeoutSeconds 是一杆的读秒秒数。超时一次换人，连续两次判负。
	TurnTimeoutSeconds int `mapstructure:"turn_timeout_seconds"`
}

// UploadConfig 是用户上传图片的落盘与压缩参数，含义见 internal/upload。
//
// 默认值都写在 Load 里，配置里只需要写想改的那几项；
// 一台 2 GB 的机器用默认值就够，改这些值之前先想清楚「为什么原来的不合适」。
type UploadConfig struct {
	// Dir 是落盘根目录。容器里必须指向挂出来的数据卷，
	// 否则重建镜像时用户上传的所有头像都会跟着容器一起消失。
	Dir string `mapstructure:"dir"`
	// URLPrefix 是对外访问前缀，默认 /uploads。
	// 生产由 Nginx 直接读同一份目录，请求不会到后端。
	URLPrefix string `mapstructure:"url_prefix"`
	// MaxBytes 是原始文件上限（字节），默认 5 MB。
	MaxBytes int64 `mapstructure:"max_bytes"`
	// MaxDimension 是输出图最长边（像素），默认 256。
	// 调大只会让每个访客多下载，头像在页面上最大也就 76 px。
	MaxDimension int `mapstructure:"max_dimension"`
	// JPEGQuality 是不透明图重编码质量，默认 82。
	JPEGQuality int `mapstructure:"jpeg_quality"`
	// MaxPixels 是解码前的像素上限，默认 1200 万，用来挡解压炸弹。
	MaxPixels int `mapstructure:"max_pixels"`
}

// AdminConfig 是管理类接口的白名单。
//
// 项目里没有角色表，也不打算为了一两个运营接口引入一套 RBAC：
// 需要权限的接口就那几个，把用户 id 列在配置里最直接，改了重启即可生效。
// 代价是「谁算管理员」只能改文件，不能在线授予，这对当前规模是合理的。
type AdminConfig struct {
	// UserIDs 是允许调用管理接口的用户 id，部署者留的后门。
	//
	// 留空表示「配置里没列人」，这时管理员只能来自下面那个口令注册；
	// 两处都空表示没有任何管理员，管理接口对所有人 403——这是刻意的安全默认：
	// 忘了配置时接口是关闭的，而不是对全部登录用户开放。
	UserIDs []uint `mapstructure:"user_ids"`

	// RegisterToken 非空时，注册页可以选「管理员」并凭这串口令注册。
	//
	// 它替代「把 id 手工填进配置」的流程：新管理员不必等站长改配置重启，
	// 站长只要私下把口令给他。代价是口令一旦泄露，任何人都能把自己变成管理员，
	// 所以它必须是一串足够长的随机字符，且只能通过 SSH / 私聊传递。
	//
	// 留空 = 关闭这条通道，注册页只建普通账号（默认）。
	RegisterToken string `mapstructure:"register_token"`
}

type ServerConfig struct {
	Port int `mapstructure:"port"`
	// TrustedProxies 是允许解析 X-Forwarded-For 的反向代理地址。
	// 留空表示不信任任何代理，ClientIP() 取直连 IP。
	TrustedProxies []string `mapstructure:"trusted_proxies"`
}

type MySQLConfig struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	User     string `mapstructure:"user"`
	Password string `mapstructure:"password"`
	DBName   string `mapstructure:"dbname"`
	// AutoMigrate 决定服务启动时要不要执行建表。
	// 本机开发开着方便（改模型后直接重启）；生产建议关掉，
	// 改表结构走独立的 migrate 命令，避免多实例同时启动时并发建表。
	AutoMigrate bool `mapstructure:"auto_migrate"`
	// SlowQueryMS 是慢查询阈值，超过它的 SQL 会按 warn 级别记一条日志。
	// 设成 0 表示用默认值 200ms；调小能抓到更多可疑查询，代价是日志变多。
	SlowQueryMS int `mapstructure:"slow_query_ms"`
}

type RedisConfig struct {
	Addr     string `mapstructure:"addr"`
	Password string `mapstructure:"password"`
	DB       int    `mapstructure:"db"`
	// PoolSize 是连接池上限。0 表示交给 go-redis 按 CPU 核数算（10 * GOMAXPROCS）。
	// 显式设一个值只在「Redis 有连接数配额」时才需要，比如云托管的免费档。
	PoolSize int `mapstructure:"pool_size"`
}

type JWTConfig struct {
	Secret string `mapstructure:"secret"`
	// AccessExpireMinutes 是 access token 的有效期（分钟）。
	// 短是刻意的：access 每次请求都在网络上走，泄露窗口就等于它的寿命。
	// 15 分钟意味着最坏情况下被别人用掉一刻钟，之后必须拿 refresh 才能续。
	AccessExpireMinutes int `mapstructure:"access_expire_minutes"`
	// RefreshExpireHours 是 refresh token 的有效期（小时），默认 7 天。
	// 它只在刷新接口出现，而且用一次就作废，所以可以长一些；
	// 太短会让「一周没来」的用户每次都要重登。
	RefreshExpireHours int `mapstructure:"refresh_expire_hours"`
}

type WSConfig struct {
	// AllowedOrigins 是允许连 WebSocket 的页面来源，只写 host:port，不带协议。
	// 浏览器握手会带 Origin 头，服务端拿 Host 部分和这里逐个比对。
	AllowedOrigins []string `mapstructure:"allowed_origins"`
}

// RateLimitConfig 是令牌桶限流参数，含义见 internal/middleware/ratelimit.go。
type RateLimitConfig struct {
	Capacity  int     `mapstructure:"capacity"`
	Rate      float64 `mapstructure:"rate"`
	KeyPrefix string  `mapstructure:"key_prefix"`
}

// CORSConfig 只在前后端分属不同域名时才需要填，同域反代留空即可。
type CORSConfig struct {
	// AllowedOrigins 必须写完整来源，例如 https://example.com（含协议、不带路径）。
	AllowedOrigins []string `mapstructure:"allowed_origins"`
}

// LogConfig 决定日志打到哪、打成什么格式，具体组装见 pkg/logging。
type LogConfig struct {
	// Level 取 debug / info / warn / error。线上用 info，排查问题临时调 debug。
	Level string `mapstructure:"level"`
	// Format 取 json / text。json 便于机器检索，text 便于本机肉眼读。
	Format string `mapstructure:"format"`
	// Console 控制是否同时写标准输出。容器和穿透工具靠 stdout 收日志，线上必须为 true。
	Console bool `mapstructure:"console"`
	// File.Path 为空表示不落盘。没有 systemd/journald 的机器才需要文件，
	// 落盘后要自己注意磁盘占用，靠 MaxSizeMB * MaxBackups 兜住上限。
	File LogFileConfig `mapstructure:"file"`
}

// MetricsConfig 控制 /metrics 抓取端点。
//
// 端点挂在根路径、不进 /api，因此不限流：抓取方（Prometheus）本该高频轮询，
// 挤占业务令牌桶会把正常用户限死。
type MetricsConfig struct {
	// Enabled 为 false 时完全不注册这个路由，请求会落到统一的 404。
	Enabled bool `mapstructure:"enabled"`
	// Token 非空时要求请求带 Authorization: Bearer <token>。
	// 指标里有路由名和流量规模，直接暴露在公网等于给扫描器送情报；
	// 内网抓取一般靠 Nginx 的 allow/deny 限制，跨网段抓取才用 token。
	Token string `mapstructure:"token"`
}

// LLMConfig 是自动生成标签用的大模型接入参数。
//
// 目前只支持 OpenAI 兼容的 /chat/completions 协议，智谱、DeepSeek、本地 vLLM
// 都走这一套，换供应商只改 base_url 与 model，不用改代码。
//
// Enabled 与 APIKey 都要成立才会真的发请求：只填地址没填密钥时按关闭处理，
// 而不是每次发布都发一次注定 401 的请求、再在日志里刷一行失败。
type LLMConfig struct {
	Enabled bool `mapstructure:"enabled"`
	// BaseURL 不含结尾的 /chat/completions，只到版本段，例如
	// https://open.bigmodel.cn/api/paas/v4
	BaseURL string `mapstructure:"base_url"`
	// APIKey 是供应商密钥，属于机密：只能写在被 .gitignore 忽略的 config.yaml 里，
	// 或者用环境变量 LLM_API_KEY 覆盖，不要写进仓库里的任何模板文件。
	APIKey string `mapstructure:"api_key"`
	Model  string `mapstructure:"model"`
	// TimeoutSeconds 是单次生成的上限。
	// 它同时是「发布文章最多被拖慢多久」：文章已经写进库，标签只是附加信息，
	// 超时就直接放弃这个标签，不能让一次网络抖动把发布卡住十几秒。
	TimeoutSeconds int `mapstructure:"timeout_seconds"`
}

// LogFileConfig 是日志文件的切分与保留策略。
type LogFileConfig struct {
	Path       string `mapstructure:"path"`
	MaxSizeMB  int    `mapstructure:"max_size_mb"`
	MaxBackups int    `mapstructure:"max_backups"`
	MaxAgeDays int    `mapstructure:"max_age_days"`
}

// HMAC-SHA256 的密钥强度下限：256 bit 对应 32 个字符，短于这个长度可被暴力猜解。
const minJWTSecretLength = 32

// 管理员注册口令的下限。16 个字符的随机串在限流（每 IP 每秒 0.25 次）下
// 实际上不可能被撞出来；再短就是在赌没人会试。
const minAdminTokenLength = 16

// 这几个值出现在 config.example.yaml 和旧版文档里，等于公开。
// 有人直接复制模板上线时，靠这张表在启动期拦住。
var weakJWTSecrets = map[string]bool{
	"change_me_to_a_long_random_string": true,
	"replace_with_a_long_random_secret": true,
}

// Load 是配置的唯一入口，启动时被 cmd/server/main.go 调用，出错则进程直接退出。
//
// 整个流程分五步：注册默认值 → 决定读哪个文件 → 读文件 → 用环境变量覆盖 → 转成结构体并校验。
// 敏感项（数据库密码、JWT 密钥）可以用同名环境变量顶掉 yaml 里的值，不必写进配置文件。
func Load() (*Config, error) {
	v := viper.New()

	// 第一步：注册默认值。yaml 里没写的项就用这里的值，保证结构体里不会是零值。
	v.SetDefault("server.port", 8080)
	// 列表类型的键必须注册一个空列表。viper 的 Unmarshal 只遍历「已知的键」，
	// 既不在 yaml 又没有默认值的键会被直接忽略，导致环境变量写了也不生效。
	v.SetDefault("server.trusted_proxies", []string{})
	// 默认开自动迁移：本机开发改完模型重启就生效，不用多敲一条命令。
	// 生产配置里显式写 mysql.auto_migrate: false，改表交给 migrate 命令。
	v.SetDefault("mysql.auto_migrate", true)
	v.SetDefault("jwt.access_expire_minutes", 15)
	v.SetDefault("jwt.refresh_expire_hours", 168)
	v.SetDefault("rate_limit.capacity", 10)
	v.SetDefault("rate_limit.rate", 2)
	v.SetDefault("rate_limit.key_prefix", "forum:dev:rate:")
	v.SetDefault("cors.allowed_origins", []string{})
	// 管理员白名单默认是空列表：不写就是「没人能调管理接口」。
	// 同样必须显式注册默认值，否则 yaml 里没写这一项时 Unmarshal 会跳过整个键。
	v.SetDefault("admin.user_ids", []uint{})
	// 管理员口令注册默认关闭。打开需要在 config.yaml 里显式写一串随机字符。
	v.SetDefault("admin.register_token", "")
	// 慢查询阈值 200ms：低于它的 SQL 在开发机上看不出慢，抓到的都是真该改的。
	v.SetDefault("mysql.slow_query_ms", 200)
	// 日志默认按 JSON 打控制台。本机想看人话就在 config.yaml 里把 format 改成 text。
	// 文件留空：开发机不需要落盘，免得 logs/ 越攒越大；生产配置里显式开。
	v.SetDefault("log.level", "info")
	v.SetDefault("log.format", "json")
	v.SetDefault("log.console", true)
	v.SetDefault("log.file.path", "")
	v.SetDefault("log.file.max_size_mb", 50)
	v.SetDefault("log.file.max_backups", 7)
	v.SetDefault("log.file.max_age_days", 30)
	// 指标默认开着：本机看 /metrics 不需要额外配置，生产模板里按需加 token。
	v.SetDefault("metrics.enabled", true)
	v.SetDefault("metrics.token", "")
	// 自动标签默认关闭：没有密钥时开着只会让每次发布多等一次网络失败。
	// 打开需要在 config.yaml 里显式写 enabled: true 并填 api_key。
	// base_url / model 给默认值，是为了让配置里只需要出现「开关 + 密钥」两行；
	// 换供应商时再覆盖这两项。超时 8 秒：正常的短文本分类不到 1 秒，
	// 8 秒还没回来说明链路有问题，继续等只会拖慢发布。
	v.SetDefault("llm.enabled", false)
	v.SetDefault("llm.base_url", "https://open.bigmodel.cn/api/paas/v4")
	v.SetDefault("llm.model", "glm-4-flash")
	v.SetDefault("llm.api_key", "")
	v.SetDefault("llm.timeout_seconds", 8)

	// 上传默认落在进程工作目录下的 uploads/。
	// 不放到系统临时目录：临时目录会被清理，用户头像会静默消失。
	// 生产用数据卷挂到这里，或显式配成绝对路径。
	v.SetDefault("upload.dir", "uploads")
	v.SetDefault("upload.url_prefix", "/uploads")
	// 5 MB：足够覆盖手机原图。真正存下来的是压缩后的 256 px 小图，
	// 这个上限只决定「服务愿意接多大的输入」。
	v.SetDefault("upload.max_bytes", 5<<20)
	// 256 px：页面最大的头像是个人主页的 76 px，三倍屏要 228 px。
	// 再多就是给没人会看的像素付流量。
	v.SetDefault("upload.max_dimension", 256)
	v.SetDefault("upload.jpeg_quality", 82)
	// 台球仿真服务默认在本机 8000 端口（docker compose 里是 http://pool-sim:8000）。
	// 40 秒一杆：手机端拖动瞄准本身就慢，开球时服务端还要算一秒半。
	v.SetDefault("pool.sim_url", "http://127.0.0.1:8000")
	v.SetDefault("pool.turn_timeout_seconds", 40)

	// 资料板块默认落在进程工作目录下的 storage/。
	// 刻意不放在 uploads/：那个目录被 Nginx 整目录公开，资料放进去等于绕过鉴权，
	// 任何人拿到地址就能下载。这里的文件只能经 /api/resources/:id/file 鉴权后发出。
	v.SetDefault("resource.dir", "storage")
	v.SetDefault("resource.max_bytes", 30<<20)
	v.SetDefault("resource.user_quota_bytes", 300<<20)
	// 默认空：本机开发由 Go 直接发文件，不依赖 Nginx。
	// 生产配置里写 /_files，配合 locations.conf 的 internal alias。
	v.SetDefault("resource.accel_prefix", "")
	// 默认空：没装 LibreOffice 的机器不转老格式。
	// 生产的 config.yaml 里写 /usr/bin/soffice（镜像里已装好）。
	v.SetDefault("resource.convert_bin", "")
	// 10 MB 是这台 2 核 1.7G 机器的实测安全线，理由见 internal/resource/convert.go。
	v.SetDefault("resource.convert_max_bytes", 10<<20)

	// 1200 万像素对应 4000×3000，手机原图的常见尺寸。
	// 挡住的是「几百 KB 的 PNG 解出几亿像素」这类解压炸弹。
	v.SetDefault("upload.max_pixels", 12_000_000)

	// 第二步：决定读哪个文件。部署时用 CONFIG_PATH 传绝对路径，本机默认读项目内的 config/config.yaml。
	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		configPath = "config/config.yaml"
	}
	v.SetConfigFile(configPath)

	// 第三步：读文件。文件不存在和文件语法错误要分开报，
	// 否则运维看到一句 read config 根本不知道该改路径还是改格式。
	if err := v.ReadInConfig(); err != nil {
		var notFound viper.ConfigFileNotFoundError
		if errors.As(err, &notFound) || errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("config file not found: %w", err)
		}
		return nil, fmt.Errorf("read config: %w", err)
	}

	// 第四步：打开环境变量覆盖。AutomaticEnv 让 viper 去查环境变量，
	// Replacer 把层级键的 . 换成 _，于是 jwt.secret 对应环境变量 JWT_SECRET，
	// server.trusted_proxies 对应 SERVER_TRUSTED_PROXIES（列表用逗号分隔）。
	v.AutomaticEnv()
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	// 第五步：把 viper 里的键值对填进结构体。
	cfg := &Config{}
	if err := v.Unmarshal(cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}

	// 最后做一次安全校验：密钥太短或被换回仓库里公开的示例值时直接拒绝启动。
	// 用弱密钥签发 token 等于没有鉴权，谁都能伪造任意用户身份。
	if len(cfg.JWT.Secret) < minJWTSecretLength || weakJWTSecrets[cfg.JWT.Secret] {
		return nil, fmt.Errorf("config: jwt.secret must be at least %d random characters and not a published placeholder", minJWTSecretLength)
	}

	// 管理员注册口令等于「管理员的注册密码」，太短就是可以被逐位试出来的。
	// 这里直接拒绝启动而不是打一条 warn：带着一个六个字符的管理员口令上线，
	// 等于把管理后台挂在公网上等扫描器发现。
	if token := cfg.Admin.RegisterToken; token != "" && len(token) < minAdminTokenLength {
		return nil, fmt.Errorf("config: admin.register_token must be at least %d characters (leave it empty to disable)", minAdminTokenLength)
	}
	return cfg, nil
}
