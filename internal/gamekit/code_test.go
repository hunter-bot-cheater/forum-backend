package gamekit

import (
	"encoding/hex"
	"testing"
)

// TestNewTokenLooksRandom 邀请 id 会出现在 URL 里，可枚举等于让别人替你接受邀请。
// 这里钉住形状：16 位十六进制，两次生成不能撞。
func TestNewTokenLooksRandom(t *testing.T) {
	first, err := NewToken()
	if err != nil {
		t.Fatalf("生成失败：%v", err)
	}
	if len(first) != 16 {
		t.Fatalf("应当是 16 位十六进制，实际 %d 位：%s", len(first), first)
	}
	if _, err := hex.DecodeString(first); err != nil {
		t.Fatalf("不是合法十六进制：%v", err)
	}

	second, err := NewToken()
	if err != nil {
		t.Fatalf("生成失败：%v", err)
	}
	if first == second {
		t.Fatalf("两次生成撞了同一个 id：%s", first)
	}
}
