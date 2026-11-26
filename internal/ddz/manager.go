package ddz

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"forum-backend/internal/gamekit"
)

// Manager 是进程内所有牌桌的登记表。
//
// 和 pool.Manager 一样，它只负责「按编号找到桌子」和「关停时别漏掉谁」，
// 牌桌状态在各自的锁里。这里也不持有游戏逻辑，所以不需要知道规则。
//
// 斗地主的牌桌只存在内存里，不落库：一局几分钟就结束，没有战绩要留，
// 也没有「刷新页面还能回到原来那桌」的需求——牌桌在等人都能重开一局。
// 所以编号用进程内自增，房号用随机六位数字，两边都不需要持久化。
type Manager struct {
	mu     sync.RWMutex
	seq    uint
	tables map[uint]*Table
	// codes 是房号到牌桌的索引。房号只用于「口头报号进桌」，
	// 与编号是两条路：链接走编号，手输走房号。
	codes map[string]*Table
}

// NewManager 创建一张空的登记表，装配层建一次，全局共用。
func NewManager() *Manager {
	return &Manager{
		tables: make(map[uint]*Table),
		codes:  make(map[string]*Table),
	}
}

// IdleTimeout 是空桌保留多久之后被回收。
//
// 十分钟够一个人从输了一局到再点一次链接；再久就只是占内存——
// 斗地主的牌桌不落库，回收之后没有任何东西会丢。
const IdleTimeout = 10 * time.Minute

// Create 新建一张牌桌并登记，返回牌桌与它的六位房号。
//
// 编号由这里分配而不是调用方给：牌桌一建好就应该能被链接指向，
// 让调用方自己造号只会出现两张桌子撞号。
//
// 顺手回收一次空桌，不再单独起一个清理协程：开新桌的人一定会经过这里，
// 而没有新桌的时候，内存里也不会多出新的垃圾。
func (m *Manager) Create(capacity int, opts Options) (*Table, string, error) {
	m.reap()

	m.mu.Lock()
	defer m.mu.Unlock()

	// 房号是六位随机数，百万分之一的碰撞概率仍然存在，撞了就换一个。
	// 查重与落表在同一把锁里，两个请求同时建桌也不会抢到同一个房号。
	var code string
	for attempt := 0; attempt < 8; attempt++ {
		candidate, err := gamekit.NewRoomCode()
		if err != nil {
			return nil, "", fmt.Errorf("ddz: 生成房号失败: %w", err)
		}
		if _, exists := m.codes[candidate]; !exists {
			code = candidate
			break
		}
	}
	if code == "" {
		return nil, "", fmt.Errorf("ddz: 房号连续撞号，稍后再试")
	}

	// 编号在 NewTable 成功之后才记账：参数不对的建桌不该浪费掉一个号，
	// 否则编号与实际建成的桌数对不上，排障时容易误判。
	table, err := NewTable(m.seq+1, capacity, opts)
	if err != nil {
		return nil, "", err
	}
	// 房号写进牌桌本身：邀请要带上房号（对方可能不看链接，只看到六个数字），
	// 而大厅列表里也要显示它。登记之后再写就会有并发读者。
	table.code = code
	m.seq++
	m.tables[table.id] = table
	m.codes[code] = table
	return table, code, nil
}

// reap 关掉没有人连着、并且已经空闲很久的牌桌，返回关掉的张数。
//
// 空闲判定要看牌桌自己的锁（谁知道有没有人在线），所以在遍历时逐张问；
// 关桌放在 Manager 锁外，关的过程会断连、可能有协程回头调本表的方法。
func (m *Manager) reap() int {
	m.mu.RLock()
	stale := make([]*Table, 0, len(m.tables))
	for _, table := range m.tables {
		since, empty := table.idleSince()
		if empty && time.Since(since) > IdleTimeout {
			stale = append(stale, table)
		}
	}
	m.mu.RUnlock()

	for _, table := range stale {
		m.Remove(table.id)
	}
	return len(stale)
}

// Add 登记一张牌桌。同一个编号重复登记会顶掉旧的并把它关掉。
func (m *Manager) Add(table *Table) {
	m.mu.Lock()
	old, exists := m.tables[table.id]
	m.tables[table.id] = table
	m.mu.Unlock()

	// 关旧的放在锁外：关的过程会断连，没必要握着登记表的锁做这件事。
	if exists && old != table {
		old.Close()
	}
}

// Get 按编号取牌桌，第二个返回值是 false 表示这张桌子不在内存里。
func (m *Manager) Get(id uint) (*Table, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	table, ok := m.tables[id]
	return table, ok
}

// List 返回当前所有牌桌的指针快照，大厅的「正在打」列表用它。
//
// 只有指针，不带状态：每张桌的阶段与人数要各自在牌桌的锁里读，
// 在这里顺手拷一份会拿到互相矛盾的字段（这张桌在这一刻刚好开了局）。
// 顺序按编号升序，列表不会因为 map 遍历顺序而每次刷新都换个排法。
func (m *Manager) List() []*Table {
	m.mu.RLock()
	tables := make([]*Table, 0, len(m.tables))
	for _, table := range m.tables {
		tables = append(tables, table)
	}
	m.mu.RUnlock()

	sort.Slice(tables, func(i, j int) bool {
		return tables[i].id < tables[j].id
	})
	return tables
}

// ByCode 按六位房号取牌桌。
func (m *Manager) ByCode(code string) (*Table, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	table, ok := m.codes[code]
	return table, ok
}

// Remove 摘掉一张牌桌并关掉它。房号索引一并清掉，否则新桌会撞上一个
// 已经被关掉的老桌。
func (m *Manager) Remove(id uint) {
	m.mu.Lock()
	table, ok := m.tables[id]
	if ok {
		delete(m.tables, id)
		for code, candidate := range m.codes {
			if candidate == table {
				delete(m.codes, code)
				break
			}
		}
	}
	m.mu.Unlock()

	if ok {
		table.Close()
	}
}

// Count 返回当前内存里的牌桌数，指标面板用。
func (m *Manager) Count() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.tables)
}

// CloseAll 关掉全部牌桌，供进程退出时调用。
func (m *Manager) CloseAll() {
	m.mu.Lock()
	tables := make([]*Table, 0, len(m.tables))
	for _, table := range m.tables {
		tables = append(tables, table)
	}
	m.tables = make(map[uint]*Table)
	m.codes = make(map[string]*Table)
	m.mu.Unlock()

	for _, table := range tables {
		table.Close()
	}
}
