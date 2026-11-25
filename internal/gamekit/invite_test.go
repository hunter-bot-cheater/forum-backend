package gamekit

import (
	"errors"
	"testing"
	"time"
)

// newTestInvites 造一份可以手动拨时钟的登记表。
func newTestInvites(now time.Time) *Invites {
	registry := NewInvites()
	registry.nowFunc = func() time.Time { return now }
	return registry
}

// 同一时间只能挂一条待接受的邀请。
func TestInvitesRejectSecondPending(t *testing.T) {
	registry := newTestInvites(time.Unix(1000, 0))

	if _, err := registry.Create(1, 2, 10, "000001"); err != nil {
		t.Fatalf("第一条邀请不该失败：%v", err)
	}
	if _, err := registry.Create(1, 3, 11, "000002"); !errors.Is(err, ErrInviteBusy) {
		t.Fatalf("err = %v，期望 ErrInviteBusy", err)
	}

	// 换个人发就允许：限制是按发起人算的，不是全局。
	if _, err := registry.Create(3, 4, 12, "000003"); err != nil {
		t.Errorf("别人发邀请不该被挡：%v", err)
	}
}

// 邀请过期后从待处理列表里消失，状态变 expired。
func TestInvitesExpire(t *testing.T) {
	now := time.Unix(1000, 0)
	registry := newTestInvites(now)
	invite, _ := registry.Create(1, 2, 10, "000001")

	if len(registry.PendingFor(2)) != 1 {
		t.Fatal("刚发的邀请应当在待处理列表里")
	}

	// 把时钟拨到过期之后。
	registry.nowFunc = func() time.Time { return now.Add(InviteTTL + time.Second) }

	if pending := registry.PendingFor(2); len(pending) != 0 {
		t.Errorf("过期的邀请不该还在列表里，实际 %d 条", len(pending))
	}

	got, ok := registry.Get(invite.ID)
	if !ok {
		t.Fatal("过期后短时间内还应当能查到，好回一句「邀请已失效」")
	}
	if got.Status != InviteExpired {
		t.Errorf("状态 = %s，期望 %s", got.Status, InviteExpired)
	}

	// 已经过期的邀请不能再被接受。
	if registry.SetStatus(invite.ID, InviteAccepted) {
		t.Error("过期邀请不该还能改成已接受")
	}
}

// 清理只删「过期很久」的，刚过期那几十秒还要留着给人看提示。
func TestInvitesSweepKeepsRecent(t *testing.T) {
	now := time.Unix(1000, 0)
	registry := newTestInvites(now)
	registry.Create(1, 2, 10, "000001")

	registry.nowFunc = func() time.Time { return now.Add(InviteTTL + time.Second) }
	if removed := registry.Sweep(); removed != 0 {
		t.Errorf("刚过期就清掉 %d 条，太快了", removed)
	}

	registry.nowFunc = func() time.Time { return now.Add(2*InviteTTL + time.Second) }
	if removed := registry.Sweep(); removed != 1 {
		t.Errorf("清掉 %d 条，期望 1 条", removed)
	}
}

// 只有 pending 能改状态，重复接受不会把已用过的邀请翻出来。
func TestInvitesStatusIsOneWay(t *testing.T) {
	registry := newTestInvites(time.Unix(1000, 0))
	invite, _ := registry.Create(1, 2, 10, "000001")

	if !registry.SetStatus(invite.ID, InviteAccepted) {
		t.Fatal("第一次接受应当成功")
	}
	if registry.SetStatus(invite.ID, InviteAccepted) {
		t.Error("重复接受不该成功")
	}
	if registry.SetStatus("不存在", InviteAccepted) {
		t.Error("不存在的邀请不该能改状态")
	}
}

// 房号必须是 6 位数字，前导 0 不能丢：它是字符串，不是数字。
func TestNewRoomCodeFormat(t *testing.T) {
	for i := 0; i < 50; i++ {
		code, err := NewRoomCode()
		if err != nil {
			t.Fatalf("生成房号失败：%v", err)
		}
		if len(code) != 6 {
			t.Fatalf("房号长度 = %d，期望 6（%q）", len(code), code)
		}
		for _, char := range code {
			if char < '0' || char > '9' {
				t.Fatalf("房号里出现非数字字符：%q", code)
			}
		}
	}
}

// 两个人互相邀请：后发的那条要被拦下来，让发起者去接受对方那条。
//
// 不拦的后果是两边各开一间房，谁先接受谁就把另一间作废，
// 后点的人必然进不去，两个页面还各显示一间自己的房。
func TestInvitesRejectMutual(t *testing.T) {
	registry := newTestInvites(time.Unix(1000, 0))

	if _, err := registry.Create(1, 2, 10, "000001"); err != nil {
		t.Fatalf("第一条邀请不该失败：%v", err)
	}
	if _, err := registry.Create(2, 1, 11, "000002"); !errors.Is(err, ErrInviteMutual) {
		t.Fatalf("err = %v，期望 ErrInviteMutual", err)
	}

	// 反方向发完就作废的话（比如 1 号的邀请过期），2 号应该能正常发。
	registry.nowFunc = func() time.Time { return time.Unix(1000, 0).Add(InviteTTL + time.Second) }
	if _, err := registry.Create(2, 1, 12, "000003"); err != nil {
		t.Errorf("对方的邀请过期后应当可以发：%v", err)
	}
}

// 接受别人的邀请之后，自己发出去的那条要跟着作废。
//
// 不作废的话，对方页面上还留着一张看起来能点的卡片，
// 点下去只会收到「房间已被占用」。
func TestCancelOutgoingMarksPendingExpired(t *testing.T) {
	registry := newTestInvites(time.Unix(1000, 0))

	first, err := registry.Create(1, 2, 10, "000001")
	if err != nil {
		t.Fatalf("创建邀请失败：%v", err)
	}
	// 另一个人发出去的那条不该被连累。
	other, err := registry.Create(3, 4, 11, "000002")
	if err != nil {
		t.Fatalf("创建邀请失败：%v", err)
	}

	if canceled := registry.CancelOutgoing(1); canceled != 1 {
		t.Fatalf("canceled = %d，期望 1", canceled)
	}

	got, ok := registry.Get(first.ID)
	if !ok {
		t.Fatal("邀请不该消失，只该改状态")
	}
	if got.Status != InviteExpired {
		t.Errorf("status = %q，期望 %q", got.Status, InviteExpired)
	}
	if len(registry.PendingFor(2)) != 0 {
		t.Error("作废的邀请不该还留在对方的待处理列表里")
	}

	kept, _ := registry.Get(other.ID)
	if kept.Status != InvitePending {
		t.Errorf("别人的邀请被误改：%q", kept.Status)
	}
}

// TestGetReportsMissing 不存在的 id 直接返回 false，别让调用方以为拿到了一条空邀请。
func TestGetReportsMissing(t *testing.T) {
	registry := newTestInvites(time.Unix(1500, 0))
	if _, ok := registry.Get("not-a-real-id"); ok {
		t.Fatal("不存在的邀请应当返回 false")
	}
}

// TestGetMarksExpiredOnFirstLook 过期后第一次查就该把状态标成 expired。
// 这条用例不先走 PendingFor：那条路会顺手标掉，Get 自己的分支就测不到了。
func TestGetMarksExpiredOnFirstLook(t *testing.T) {
	now := time.Unix(1600, 0)
	registry := newTestInvites(now)
	invite, err := registry.Create(1, 2, 10, "000001")
	if err != nil {
		t.Fatalf("建邀请失败：%v", err)
	}

	registry.nowFunc = func() time.Time { return now.Add(InviteTTL + time.Second) }
	got, ok := registry.Get(invite.ID)
	if !ok {
		t.Fatal("刚过期还应当能查到，好回一句「邀请已失效」")
	}
	if got.Status != InviteExpired {
		t.Fatalf("状态应当被标成 %s，实际 %s", InviteExpired, got.Status)
	}
}

// TestPendingForSortsNewestFirst 同时收到多条时按时间倒序。
// 现在 Create 会挡住同一个发起人的第二条，所以换个人发；排序逻辑是给
// 「将来放开同时收多条」留的，行为得先钉住。
func TestPendingForSortsNewestFirst(t *testing.T) {
	now := time.Unix(1700, 0)
	registry := newTestInvites(now)

	if _, err := registry.Create(1, 9, 10, "000001"); err != nil {
		t.Fatalf("第一条邀请失败：%v", err)
	}
	registry.nowFunc = func() time.Time { return now.Add(10 * time.Second) }
	if _, err := registry.Create(2, 9, 11, "000002"); err != nil {
		t.Fatalf("第二条邀请失败：%v", err)
	}
	registry.nowFunc = func() time.Time { return now.Add(20 * time.Second) }
	if _, err := registry.Create(3, 9, 12, "000003"); err != nil {
		t.Fatalf("第三条邀请失败：%v", err)
	}

	// map 的遍历顺序是随机的，三条一起排才真正走一遍交换逻辑。
	pending := registry.PendingFor(9)
	if len(pending) != 3 {
		t.Fatalf("应当有 3 条待接受邀请，实际 %d 条", len(pending))
	}
	want := []uint{12, 11, 10}
	for i, id := range want {
		if pending[i].MatchID != id {
			t.Fatalf("第 %d 条应当是 %d，实际 %d", i, id, pending[i].MatchID)
		}
	}
}
