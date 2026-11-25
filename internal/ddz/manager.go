package ddz

import "sync"

// Manager 是进程内所有牌桌的登记表。
//
// 和 pool.Manager 一样，它只负责「按编号找到桌子」和「关停时别漏掉谁」，
// 牌桌状态在各自的锁里。这里不持有任何游戏逻辑，也就不需要知道规则。
type Manager struct {
	mu     sync.RWMutex
	tables map[uint]*Table
}

// NewManager 创建一张空的登记表，装配层建一次，全局共用。
func NewManager() *Manager {
	return &Manager{tables: make(map[uint]*Table)}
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

// Remove 摘掉一张牌桌并关掉它。
func (m *Manager) Remove(id uint) {
	m.mu.Lock()
	table, ok := m.tables[id]
	delete(m.tables, id)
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
	m.mu.Unlock()

	for _, table := range tables {
		table.Close()
	}
}
