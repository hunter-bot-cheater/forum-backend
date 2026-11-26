package ddz

import (
	"errors"
	"fmt"
	"log/slog"
	"math/rand"
	"sync"
	"time"

	"forum-backend/internal/ddz/engine"
	"forum-backend/internal/gamekit"
)

// 牌桌层对外的错误。handler 按这些哨兵值映射成错误码与给玩家看的中文。
var (
	ErrTableFull      = errors.New("ddz: 牌桌已经坐满")
	ErrAlreadyStarted = errors.New("ddz: 这局已经开始了")
	ErrNotSeated      = errors.New("ddz: 你不在这一桌")
	ErrNotWaiting     = errors.New("ddz: 现在不是准备阶段")
	ErrNotBidding     = errors.New("ddz: 现在不是叫地主阶段")
	ErrNotPlaying     = errors.New("ddz: 现在不是出牌阶段")
	ErrNotSettled     = errors.New("ddz: 这一局还没打完")
	ErrChatTooFast    = errors.New("ddz: 说话太快了，歇一下")
	ErrTableClosed    = errors.New("ddz: 牌桌已关闭")
	ErrSpectatorFull  = errors.New("ddz: 观战人数已满")
	// ErrNotHost 是「只有房主能改人数」。
	ErrNotHost = errors.New("ddz: 只有房主能改人数")
	// ErrSeatBusy 是「要缩到的座位数比在座的人还少」。
	ErrSeatBusy = errors.New("ddz: 在座的人比目标人数多")
	// ErrBadCapacity 是人数不在 2~4 之间。
	ErrBadCapacity = errors.New("ddz: 一桌只能坐 2 到 4 个人")
)

// MaxWatchers 是一桌最多挂几个观战连接。
//
// 观战者只收广播、不参与轮转，成本就是每条状态多序列化一份。
// 8 个够朋友围观，也不至于让一张桌子把下行带宽吃满。
const MaxWatchers = 8

// MaxSeats 是一桌最多坐几个人。
//
// 3 人是标准局，4 人是两副牌；5 人以上每人分不到 20 张，打起来没有配合可言，
// 所以房间容量封在 4。
const MaxSeats = 4

// MinTableSeats 是新建牌桌时的默认人数。
//
// 它不再决定开局人数：两人房就是两人单挑，三人房才凑三人。
// 这个名字保留下来只因为 REST 层要用一个默认值（不带 seats 字段时按 3 人开）。
const MinTableSeats = 3

// Phase 是牌桌所处的阶段。
type Phase string

const (
	// PhaseWaiting 是等人与准备。此时玩家可以进出，座位随时会变。
	PhaseWaiting Phase = "waiting"
	// PhaseBidding 是叫地主。手牌已经发好，底牌还盖着。
	PhaseBidding Phase = "bidding"
	// PhasePlaying 是出牌。底牌已经并进地主手里并公开。
	PhasePlaying Phase = "playing"
	// PhaseSettled 是这一局打完，等玩家点「再来一局」。
	PhaseSettled Phase = "settled"
)

// Seat 座位号，从 0 起。Spectator 表示不占座的旁观者。
//
// 用座位而不是用户 id 表达「轮到谁」：规则里到处是「下一家」「地主」「农民」，
// 座位是连续下标，加减取模就够；用用户 id 每次都要查一圈。
type Seat int

// Spectator 是观战者的座位号。
const Spectator Seat = -1

// 读秒与机器人思考的默认时长。
//
// 叫分 20 秒足够看清 17 张牌；出牌 30 秒是因为手机上要滑选、还要算牌，
// 比叫分多留一点。机器人 800ms 是「看得出在思考」与「不让人等」的折中，
// 瞬发会让玩家以为自己的牌被别人看过了。
const (
	DefaultBidTimeout  = 20 * time.Second
	DefaultPlayTimeout = 30 * time.Second
	DefaultBotDelay    = 800 * time.Millisecond
)

// Conn 是牌桌连接的最小接口，与 gamekit.Conn 对得上。
//
// 只要求投递与关闭：牌桌不该知道网络的细节，用例里也就能塞假连接。
type Conn interface {
	// Send 把消息放进发送队列，返回 false 表示队列已满（对方读不动）。
	Send(msg gamekit.Envelope) bool
	// Close 关掉连接。
	Close()
}

// Options 是创建牌桌的参数，零值取默认。
type Options struct {
	BidTimeout  time.Duration
	PlayTimeout time.Duration
	BotDelay    time.Duration
	// Seed 是洗牌种子，0 表示用当前时间。回放与用例要可复现时传固定值。
	Seed int64
}

// player 是一位在座玩家。机器人没有 conn，userID 也是 0。
type player struct {
	userID   uint
	nickname string
	bot      bool
	conn     Conn
	ready    bool
	// bid 是本局叫分：-1 还没轮到，0 不叫，1~3 是叫的分。
	bid int
	// played 是他最近出的那手牌，过牌不清空：界面上一直显示到他再出一次。
	played []engine.Card
	// chatAt 是上次发言时间，用来做最小间隔限流。
	chatAt time.Time
}

// Table 是一张斗地主牌桌。
//
// 所有字段都在 mu 保护下读写。定时器回调也先取锁再动状态，所以这里不需要
// actor 协程；用「回合代号」turnGen 让换了回合之后才到点的旧回调直接作废。
type Table struct {
	id uint
	// code 是六位房号，建桌时由 Manager 分配，之后不再改。
	// 它不加锁：写发生在牌桌被登记进 Manager 之前，此后只读。
	code     string
	capacity int
	opts     Options
	// rng 只在锁里用，所以不担心并发。种子固定则整桌可复盘。
	rng *rand.Rand

	mu      sync.Mutex
	phase   Phase
	seats   int       // 本局实际人数（含补位的机器人），开局前为 0
	players []*player // 长度固定 MaxSeats，capacity 之外的槽位不用
	// hostID 是房主的账号。开桌的人先坐进来，之后只有他能改房间人数。
	// 房主离开时把身份交给下一个还在座的人，见 leaveLocked。
	hostID    uint
	landlord  int             // 地主座位，没定出来时是 -1
	base      int             // 地主叫出的底分
	round     int             // 第几局，从 1 开始
	firstSeat int             // 本局第一个叫分的人
	hands     [][]engine.Card // 叫分阶段的手牌；出牌阶段以 trick 为准
	bottom    []engine.Card   // 底牌，叫分结束前不下发
	bidding   *engine.Bidding
	trick     *engine.Trick
	settle    *engine.Settlement
	turnEnds  time.Time // 当前这一手什么时候超时，机器人回合为零值
	timer     *time.Timer
	turnGen   int
	// watchers 是观战连接。观战不占座、不参与轮转，只收状态与聊天。
	watchers []Conn
	// lastActive 是最后一次状态变化的时间，给回收空桌用。
	lastActive time.Time
	closed     bool
}

// NewTable 创建一张牌桌。capacity 是房间能坐几个真人（2~4）。
//
// 开局时的实际人数就等于容量：两人房是单挑（各 17 张、底牌 3 张），
// 三人房与四人房在人数不足时由机器人补位凑成整桌。
func NewTable(id uint, capacity int, opts Options) (*Table, error) {
	if capacity < 2 || capacity > MaxSeats {
		return nil, fmt.Errorf("ddz: 牌桌容量必须在 2~%d 之间，收到 %d", MaxSeats, capacity)
	}
	if opts.BidTimeout <= 0 {
		opts.BidTimeout = DefaultBidTimeout
	}
	if opts.PlayTimeout <= 0 {
		opts.PlayTimeout = DefaultPlayTimeout
	}
	if opts.BotDelay <= 0 {
		opts.BotDelay = DefaultBotDelay
	}
	if opts.Seed == 0 {
		opts.Seed = time.Now().UnixNano()
	}
	return &Table{
		id:         id,
		capacity:   capacity,
		opts:       opts,
		rng:        rand.New(rand.NewSource(opts.Seed)),
		phase:      PhaseWaiting,
		players:    make([]*player, MaxSeats),
		landlord:   -1,
		firstSeat:  -1,
		timer:      nil,
		lastActive: time.Now(),
	}, nil
}

// ID 返回牌桌编号。
func (t *Table) ID() uint { return t.id }

// Capacity 返回房间能坐几个真人。
func (t *Table) Capacity() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.capacity
}

// SetHost 指定房主。建桌接口在占座之后调用一次。
func (t *Table) SetHost(userID uint) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.hostID = userID
}

// HostID 返回房主账号，没有房主时为 0。用例与 REST 层读它做提示。
func (t *Table) HostID() uint {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.hostID
}

// IsHost 判断这个座位是不是房主。REST 层按「我坐的位置」问它。
func (t *Table) IsHost(seat Seat) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.hostLocked(seat)
}

// hostLocked 判断这个座位是不是房主。调用方必须持有 t.mu。
//
// 观战（seat<0）、空位、机器人都不算：机器人没法点按钮，
// 让一个机器人的座位占着房主身份，等于这桌再也没人能改人数。
func (t *Table) hostLocked(seat Seat) bool {
	if seat < 0 || int(seat) >= len(t.players) {
		return false
	}
	p := t.players[seat]
	return p != nil && !p.bot && p.userID != 0 && p.userID == t.hostID
}

// nextHostLocked 找下一个可以当房主的人：第一个还坐着的真人。
// 一个人都不剩时返回 0，桌子会被回收，不需要新房东。
func (t *Table) nextHostLocked() uint {
	for _, p := range t.players {
		if p != nil && !p.bot && p.userID != 0 {
			return p.userID
		}
	}
	return 0
}

// SetCapacity 改房间能坐几个人。只有房主、只有准备阶段能做。
//
// 目标人数不能小于当前在座人数——把已经在等的人挤出去不是「改人数」，
// 那是请人离开。除此之外还要保证没有哪个已坐的座位落在新容量之外：
// 有人中途退出时座位会留下空洞，光比人数会漏掉「3 号位有人、容量改成 2」。
func (t *Table) SetCapacity(seat Seat, capacity int) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed {
		return ErrTableClosed
	}
	if !t.seatedLocked(seat) {
		return ErrNotSeated
	}
	if t.phase != PhaseWaiting {
		return ErrNotWaiting
	}
	if !t.hostLocked(seat) {
		return ErrNotHost
	}
	if capacity < 2 || capacity > MaxSeats {
		return ErrBadCapacity
	}
	if capacity == t.capacity {
		return nil
	}

	for index := capacity; index < len(t.players); index++ {
		if t.players[index] != nil {
			return ErrSeatBusy
		}
	}

	t.capacity = capacity
	t.broadcastLocked()
	return nil
}

// Code 返回六位房号。房号建桌时就定死了，见 Table.code 的说明。
func (t *Table) Code() string { return t.code }

// Watchers 返回当前观战连接数，大厅列表用它显示「N 人围观」。
func (t *Table) Watchers() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.watchers)
}

// Join 让一位玩家坐下，返回座位号。
//
// 同一个账号再点一次（刷新页面、换标签页）只是换连接，不另占座位；
// 座位满了返回 ErrTableFull，开局之后才来返回 ErrAlreadyStarted。
func (t *Table) Join(userID uint, nickname string, conn Conn) (Seat, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed {
		return Spectator, ErrTableClosed
	}
	// 先坐下再看牌：同一条连接从观战转成玩家时，不能再留在观战名单里，
	// 否则它会同时收到「本人手牌」与「观战视角」两份状态。
	t.unwatchLocked(conn)

	for seat := 0; seat < t.capacity; seat++ {
		p := t.players[seat]
		if p != nil && !p.bot && p.userID == userID {
			p.conn = conn
			p.nickname = nickname
			t.broadcastLocked()
			return Seat(seat), nil
		}
	}

	if t.phase != PhaseWaiting {
		return Spectator, ErrAlreadyStarted
	}
	for seat := 0; seat < t.capacity; seat++ {
		if t.players[seat] == nil {
			t.players[seat] = &player{
				userID:   userID,
				nickname: nickname,
				conn:     conn,
				bid:      -1,
			}
			t.broadcastLocked()
			return Seat(seat), nil
		}
	}
	return Spectator, ErrTableFull
}

// Watch 让一条连接以观战身份接入，返回接手时的一份快照。
//
// 名额按连接算而不是按账号：同一个人开两个标签页就是两份下行，
// 按账号算的话，一个页面反复重连能把名额吃光。
func (t *Table) Watch(conn Conn) (View, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed {
		return View{}, ErrTableClosed
	}
	if len(t.watchers) >= MaxWatchers {
		return View{}, ErrSpectatorFull
	}

	t.watchers = append(t.watchers, conn)
	view := t.viewLocked(Spectator)
	conn.Send(gamekit.Envelope{
		Type: TypeState,
		TS:   time.Now().UnixMilli(),
		Data: view,
	})
	return view, nil
}

// Unwatch 摘掉一条观战连接。重复摘、摘不存在的连接都无副作用。
func (t *Table) Unwatch(conn Conn) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.unwatchLocked(conn)
}

// unwatchLocked 是 Unwatch 的持锁版本。调用方必须持有 t.mu。
func (t *Table) unwatchLocked(conn Conn) {
	if conn == nil {
		return
	}
	for i, c := range t.watchers {
		if c == conn {
			t.watchers = append(t.watchers[:i], t.watchers[i+1:]...)
			return
		}
	}
}

// Leave 让 seat 离开。
//
// 等待阶段把座位清空；开局之后座位转成机器人继续打——这一局还有别人在玩，
// 不能因为一个人走掉就把三个人一起晾着。真要走的人下次进来是新的一局。
func (t *Table) Leave(seat Seat) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed {
		return ErrTableClosed
	}
	if !t.seatedLocked(seat) {
		return ErrNotSeated
	}

	if t.phase == PhaseWaiting {
		leaving := t.userIDOfLocked(seat)
		t.players[seat] = nil
		// 房主走了就把身份交给还在的人：不然这桌再也没人能改人数，
		// 而剩下的人明明还坐在这儿。
		if leaving != 0 && leaving == t.hostID {
			t.hostID = t.nextHostLocked()
		}
		t.broadcastLocked()
		return nil
	}

	p := t.players[seat]
	p.bot = true
	p.nickname = botName(int(seat))
	p.ready = true
	p.conn = nil
	// 开局之后座位交给了机器人，房主身份不能跟着机器人走，换下一个真人。
	if p.userID != 0 && p.userID == t.hostID {
		t.hostID = t.nextHostLocked()
	}
	// 可能正好轮到他，换成机器人之后读秒也要换成机器人思考。
	t.scheduleLocked()
	t.broadcastLocked()
	return nil
}

// Ready 标记准备。所有在座的真人都准备好就自动开局。
func (t *Table) Ready(seat Seat) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed {
		return ErrTableClosed
	}
	if !t.seatedLocked(seat) {
		return ErrNotSeated
	}
	if t.phase != PhaseWaiting {
		return ErrNotWaiting
	}

	t.players[seat].ready = true
	if err := t.maybeStartLocked(); err != nil {
		return err
	}
	t.broadcastLocked()
	return nil
}

// Unready 取消准备。
//
// 点了准备才发现少一个人、或者想换桌子，总得能退回来：没有这条路，
// 玩家只能关掉页面重进，而重进之后座位还是他的、准备状态却已经生效。
//
// 本来就没准备时直接返回 nil 而不是报错：前端按钮是同一个位置切换的，
// 双击、或者两台设备同时点一下，第二次调用不该弹一条红条。
func (t *Table) Unready(seat Seat) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed {
		return ErrTableClosed
	}
	if !t.seatedLocked(seat) {
		return ErrNotSeated
	}
	if t.phase != PhaseWaiting {
		return ErrNotWaiting
	}
	if !t.players[seat].ready {
		return nil
	}

	t.players[seat].ready = false
	t.broadcastLocked()
	return nil
}

// Bid 记录 seat 的叫分：0 不叫，1~3 叫几分。必须严格高于当前最高分。
func (t *Table) Bid(seat Seat, score int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.bidLocked(seat, score)
}

// Play 让 seat 出这几张牌。
//
// 牌面只信 rank 与 suit，value 一律由服务端重算：比大小只认 value，
// 客户端改一个数字就能出「比手上更大」的牌。
func (t *Table) Play(seat Seat, cards []engine.Card) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.playLocked(seat, cards)
}

// Pass 让 seat 过牌。场上没有待压的牌时不能过。
func (t *Table) Pass(seat Seat) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.passLocked(seat)
}

// Chat 把一条聊天发给桌上所有人。
func (t *Table) Chat(seat Seat, text string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed {
		return ErrTableClosed
	}
	if !t.seatedLocked(seat) {
		return ErrNotSeated
	}

	p := t.players[seat]
	text = gamekit.CleanChat(text)
	if text == "" {
		return nil
	}
	now := time.Now()
	if !p.chatAt.IsZero() && now.Sub(p.chatAt) < gamekit.ChatInterval {
		return ErrChatTooFast
	}
	p.chatAt = now

	// 聊天是独立事件，不走状态广播的裁剪：收件人一律看到原文。
	// 观战者以后接进来也走这条。
	message := gamekit.Envelope{
		Type: gamekit.TypeChat,
		TS:   now.UnixMilli(),
		Data: ChatView{
			Seat:     seat,
			UserID:   p.userID,
			Nickname: p.nickname,
			Text:     text,
		},
	}
	t.eachConnLocked(func(conn Conn) { conn.Send(message) })
	return nil
}

// Snapshot 返回 seat 视角的牌桌快照。观战传 Spectator。
func (t *Table) Snapshot(seat Seat) View {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.viewLocked(seat)
}

// Hint 返回 seat 现在能出的最小一手，给前端的「提示」按钮用。
//
// 跟牌时压不住返回 nil（前端据此显示「要不起」），领出时至少给一张。
// 提示不看「该不该让队友」，那是出牌策略；这里只回答规则上能出什么。
func (t *Table) Hint(seat Seat) ([]engine.Card, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed {
		return nil, ErrTableClosed
	}
	if !t.seatedLocked(seat) {
		return nil, ErrNotSeated
	}
	if t.phase != PhasePlaying {
		return nil, ErrNotPlaying
	}
	return engine.Hint(t.trick.Hand(int(seat)), t.trick.Snapshot().Last), nil
}

// Disconnect 处理一条连接断开。
//
// 等待阶段直接腾出座位：还没有牌局在打，重新点链接进来就能再坐下，
// 留一个空壳座位只会让别人等一个不会回来的人。
//
// 开局之后只把连接摘掉，座位与手牌都留着：网络抖一下就判负、把位置让给机器人，
// 是玩家最不能接受的。断了的人轮到时照样按读秒走（叫分算不叫、出牌算过），
// 这一局不会因为他不在了而卡住，他重连回来还能接着打。
func (t *Table) Disconnect(seat Seat, conn Conn) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed || !t.seatedLocked(seat) {
		return
	}
	p := t.players[seat]
	// 重连之后旧连接才断：别把新连接顶掉。
	if p.conn != conn {
		return
	}

	if t.phase == PhaseWaiting {
		t.players[seat] = nil
	} else {
		p.conn = nil
		// 他可能正好轮到：读秒从「等人的 30 秒」换成机器人应答的短等待。
		t.scheduleLocked()
	}
	t.broadcastLocked()
}

// Restart 把打完的一局翻回准备阶段，等大家重新点准备。
//
// 机器人座位在这里清掉：下一局的人可能比这一局多，位置要重新算。
// 中途离开被转成机器人的座位也一样会被清掉——那个人已经不在这一桌了。
func (t *Table) Restart() error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed {
		return ErrTableClosed
	}
	if t.phase != PhaseSettled {
		return ErrNotSettled
	}

	for seat := 0; seat < len(t.players); seat++ {
		p := t.players[seat]
		if p == nil {
			continue
		}
		if p.bot {
			t.players[seat] = nil
			continue
		}
		p.ready = false
		p.bid = -1
		p.played = nil
	}

	t.phase = PhaseWaiting
	t.seats = 0
	t.landlord = -1
	t.base = 0
	t.hands = nil
	t.bottom = nil
	t.bidding = nil
	t.trick = nil
	t.settle = nil
	t.stopTimerLocked()
	t.broadcastLocked()
	return nil
}

// Close 关掉牌桌：停掉定时器，断开所有连接。重复调用无副作用。
func (t *Table) Close() {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	t.closed = true
	t.stopTimerLocked()

	conns := make([]Conn, 0, len(t.players)+len(t.watchers))
	for _, p := range t.players {
		if p != nil && p.conn != nil {
			conns = append(conns, p.conn)
			p.conn = nil
		}
	}
	conns = append(conns, t.watchers...)
	t.watchers = nil
	t.mu.Unlock()

	// 关连接放在锁外：Close 会让读协程退出，那边可能回头调本桌的方法。
	for _, conn := range conns {
		if conn != nil {
			conn.Close()
		}
	}
}

// seatedLocked 判断这个座位有没有人。
func (t *Table) seatedLocked(seat Seat) bool {
	return seat >= 0 && int(seat) < len(t.players) && t.players[seat] != nil
}

// userIDOfLocked 返回这个座位上那个人的账号，空位或机器人返回 0。
func (t *Table) userIDOfLocked(seat Seat) uint {
	if !t.seatedLocked(seat) {
		return 0
	}
	if t.players[seat].bot {
		return 0
	}
	return t.players[seat].userID
}

// maybeStartLocked 在「所有在座真人都已准备」时开局。调用方是 Ready，
// 那里已经挡掉了非准备阶段，这里不再重复判。
//
// 要求至少两个真人：一个人的牌桌没有意义，直接单人打不如去做练习模式。
func (t *Table) maybeStartLocked() error {
	humans, ready := 0, 0
	for seat := 0; seat < t.capacity; seat++ {
		p := t.players[seat]
		if p == nil || p.bot {
			continue
		}
		humans++
		if p.ready {
			ready++
		}
	}
	if humans < 2 || ready != humans {
		return nil
	}
	return t.startLocked()
}

// startLocked 补齐机器人并发出第一局。
//
// 座位数就等于房间容量：两人房就是两人单挑（各 17 张、底牌 3 张、余 17 张作废），
// 三人房里只有两个人时补一个机器人凑成标准局，四人房缺几个补几个。
// 两人房不补位是改过的规则——原来为了凑标准局把两人房也补成三人，
// 结果是「明明写着 2 人房，桌上却坐着机器人」。
func (t *Table) startLocked() error {
	t.seats = t.capacity
	for seat := 0; seat < t.seats; seat++ {
		if t.players[seat] == nil {
			t.players[seat] = &player{
				nickname: botName(seat),
				bot:      true,
				ready:    true,
				bid:      -1,
			}
		}
	}

	// 第一局随机决定谁先叫；之后每局由上一局赢家先叫（见 finishLocked）。
	if t.firstSeat < 0 || t.firstSeat >= t.seats {
		t.firstSeat = t.rng.Intn(t.seats)
	}
	t.round++
	t.landlord = -1
	if err := t.dealLocked(); err != nil {
		return err
	}
	t.scheduleLocked()
	return nil
}

// dealLocked 洗牌发牌并进入叫地主阶段。
func (t *Table) dealLocked() error {
	hands, bottom, err := engine.Distribute(t.seats, t.rng)
	if err != nil {
		return err
	}
	bidding, err := engine.NewBidding(t.seats, t.firstSeat)
	if err != nil {
		return err
	}

	t.hands = hands
	t.bottom = bottom
	t.bidding = bidding
	t.trick = nil
	t.settle = nil
	t.landlord = -1
	t.base = 0
	t.phase = PhaseBidding

	// 每一局都重新发牌，上一局的叫分与出牌记录不能留在界面上。
	for seat := 0; seat < t.seats; seat++ {
		t.players[seat].bid = -1
		t.players[seat].played = nil
	}
	return nil
}

// bidLocked 是 Bid 的实现体，供公开方法与定时器共用。
func (t *Table) bidLocked(seat Seat, score int) error {
	if t.closed {
		return ErrTableClosed
	}
	if !t.seatedLocked(seat) {
		return ErrNotSeated
	}
	if t.phase != PhaseBidding {
		return ErrNotBidding
	}
	if err := t.bidding.Bid(int(seat), score); err != nil {
		return err
	}

	t.players[seat].bid = score
	t.afterBidLocked()
	return nil
}

// afterBidLocked 在有人叫分之后推进流程：没叫完就等下一个，
// 流局就重发，定出地主就进亮底牌与出牌阶段。
func (t *Table) afterBidLocked() {
	if !t.bidding.Over() {
		t.scheduleLocked()
		t.broadcastLocked()
		return
	}

	if t.bidding.Redeal() {
		// 三个人都不叫：换下一个人先叫，重新洗牌。
		t.firstSeat = (t.firstSeat + 1) % t.seats
		if err := t.dealLocked(); err != nil {
			slog.Error("ddz: 流局重发失败", "table_id", t.id, "err", err)
			return
		}
		t.scheduleLocked()
		t.broadcastLocked()
		return
	}

	// 叫地主已经结束又不是流局，就一定定出了地主，所以不必再判 ok。
	landlord, base, _ := t.bidding.Landlord()
	t.landlord = landlord
	t.base = base
	t.hands[landlord] = engine.TakeBottom(t.hands[landlord], t.bottom)

	trick, err := engine.NewTrick(t.hands, landlord)
	if err != nil {
		slog.Error("ddz: 开始出牌失败", "table_id", t.id, "err", err)
		return
	}
	t.trick = trick
	t.phase = PhasePlaying
	t.scheduleLocked()
	t.broadcastLocked()
}

// playLocked 是 Play 的实现体。
func (t *Table) playLocked(seat Seat, cards []engine.Card) error {
	if t.closed {
		return ErrTableClosed
	}
	if !t.seatedLocked(seat) {
		return ErrNotSeated
	}
	if t.phase != PhasePlaying {
		return ErrNotPlaying
	}

	normalized := make([]engine.Card, len(cards))
	for i, card := range cards {
		normalized[i] = engine.NewCard(card.Rank, card.Suit)
	}
	if err := t.trick.Play(int(seat), normalized); err != nil {
		return err
	}
	t.players[seat].played = normalized

	if t.trick.Over() {
		t.finishLocked()
		return nil
	}
	t.scheduleLocked()
	t.broadcastLocked()
	return nil
}

// passLocked 是 Pass 的实现体。过牌不动 played：界面上那家的牌留到他再出一次。
func (t *Table) passLocked(seat Seat) error {
	if t.closed {
		return ErrTableClosed
	}
	if !t.seatedLocked(seat) {
		return ErrNotSeated
	}
	if t.phase != PhasePlaying {
		return ErrNotPlaying
	}
	if err := t.trick.Pass(int(seat)); err != nil {
		return err
	}

	// 过牌不会让任何人出完手牌，所以这里不必判结束，直接交给下一家。
	t.scheduleLocked()
	t.broadcastLocked()
	return nil
}

// finishLocked 结算这一局。下一局由这一局的赢家先叫。
func (t *Table) finishLocked() {
	settlement, err := engine.Settle(t.trick, t.landlord, t.base)
	if err != nil {
		slog.Error("ddz: 结算失败", "table_id", t.id, "err", err)
		return
	}

	t.settle = settlement
	t.firstSeat = settlement.Winner
	t.phase = PhaseSettled
	t.stopTimerLocked()
	t.broadcastLocked()
}

// stopTimerLocked 停掉当前定时器，并让已经排队的回调作废。
func (t *Table) stopTimerLocked() {
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	t.turnEnds = time.Time{}
	t.turnGen++
}

// scheduleLocked 安排下一步的定时动作。
//
// 轮到机器人就安排「思考」时长，轮到真人就安排超时；等待与结算阶段什么
// 都不排。全场同一时刻只有一个定时器，因为一桌同时只有一手在进行。
func (t *Table) scheduleLocked() {
	t.stopTimerLocked()

	var seat int
	var wait time.Duration
	var human bool
	switch t.phase {
	case PhaseBidding:
		seat = t.bidding.Snapshot().Current
		// 断线的真人按机器人节奏走短等待：没人看着屏幕，让他干等 20 秒
		// 只会把另外两个人一起拖住。
		human = !t.players[seat].bot && t.players[seat].conn != nil
		wait = t.opts.BidTimeout
	case PhasePlaying:
		seat = t.trick.Snapshot().Current
		human = !t.players[seat].bot && t.players[seat].conn != nil
		wait = t.opts.PlayTimeout
	default:
		return
	}
	if !human {
		wait = t.opts.BotDelay
	} else {
		t.turnEnds = time.Now().Add(wait)
	}

	t.turnGen++
	gen := t.turnGen
	t.timer = time.AfterFunc(wait, func() { t.onTimer(gen) })
}

// onTimer 是定时器到点的统一入口。
//
// gen 与当前回合代号不一致说明这条回调属于上一手，直接丢掉：
// 玩家提前出牌之后，原本排着的那次超时不能落到下一个人头上。
func (t *Table) onTimer(gen int) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.closed || gen != t.turnGen {
		return
	}

	switch t.phase {
	case PhaseBidding:
		seat := t.bidding.Snapshot().Current
		if t.players[seat].bot {
			t.botBidLocked(seat)
			return
		}
		// 超时就是不叫。这里不再问一次，叫分本来就可以不叫。
		_ = t.bidLocked(Seat(seat), 0)
	case PhasePlaying:
		seat := t.trick.Snapshot().Current
		if t.players[seat].bot {
			t.botPlayLocked(seat)
			return
		}
		t.timeoutPlayLocked(seat)
	}
}

// timeoutPlayLocked 是真人出牌超时的处理。
//
// 场上有牌就过：留着牌总比替他乱出一手强。领出时没有「过」这个选项，
// 只能替他出最小的一手——Hint 的领出分支保证至少给一张（手牌非空时），
// 所以这里不会拿到空牌去出。
func (t *Table) timeoutPlayLocked(seat int) {
	if !t.trick.Snapshot().Free {
		_ = t.passLocked(Seat(seat))
		return
	}
	_ = t.playLocked(Seat(seat), engine.Hint(t.trick.Hand(seat), nil))
}

// handOf 返回 seat 现在的手牌。出牌阶段以 trick 为准，它是唯一的所有者；
// 叫分阶段还没建 trick，读发牌时存下来的那份。
func (t *Table) handOf(seat int) []engine.Card {
	if seat < 0 || seat >= len(t.hands) {
		return nil
	}
	if t.trick != nil {
		return t.trick.Hand(seat)
	}
	return t.hands[seat]
}

// eachConnLocked 给每个在线的真人连接与观战连接投递一条消息。
func (t *Table) eachConnLocked(send func(conn Conn)) {
	for _, p := range t.players {
		if p != nil && p.conn != nil {
			send(p.conn)
		}
	}
	for _, conn := range t.watchers {
		send(conn)
	}
}

// broadcastLocked 把当前状态按座位裁剪后推给每个人。
//
// 调用点覆盖每一次状态变化：坐下、离开、准备、叫分、出牌、过牌、结算、重开。
// 广播里不带「刚发生了什么」的事件，前端靠对比前后两份快照决定播什么动画。
// 观战者拿的是 Spectator 视角：没有手牌，其余与玩家一样。
func (t *Table) broadcastLocked() {
	now := time.Now()
	t.lastActive = now

	for seat := 0; seat < len(t.players); seat++ {
		p := t.players[seat]
		if p == nil || p.conn == nil {
			continue
		}
		p.conn.Send(gamekit.Envelope{
			Type: TypeState,
			TS:   now.UnixMilli(),
			Data: t.viewLocked(Seat(seat)),
		})
	}
	if len(t.watchers) == 0 {
		return
	}
	// 观战视角全场统一，只组装一次。
	view := t.viewLocked(Spectator)
	for _, conn := range t.watchers {
		conn.Send(gamekit.Envelope{Type: TypeState, TS: now.UnixMilli(), Data: view})
	}
}

// idleSince 返回这张桌子最后一次活动的时间，以及现在是不是「没有真人在线」。
// 两者合起来才能判回收：一桌人都还在，空闲再久也不能动它。
func (t *Table) idleSince() (time.Time, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()

	for _, p := range t.players {
		if p != nil && !p.bot && p.conn != nil {
			return time.Time{}, false
		}
	}
	return t.lastActive, true
}
