package gamekit

import (
	"strings"
	"testing"
)

// TestCleanChatTrimsAndKeepsInnerBreaks 只去首尾空白，中间的换行是用户自己排的版。
func TestCleanChatTrimsAndKeepsInnerBreaks(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "首尾空白", in: "  hi  ", want: "hi"},
		{name: "全是空白", in: " \n\t ", want: ""},
		{name: "空串", in: "", want: ""},
		{name: "中间换行保留", in: "  第一行\n第二行 ", want: "第一行\n第二行"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := CleanChat(c.in); got != c.want {
				t.Fatalf("清洗 %q 得到 %q，期望 %q", c.in, got, c.want)
			}
		})
	}
}

// TestCleanChatCutsByRunes 上限按字符算而不是字节：
// 一句中文 20 个字是 60 字节，按字节限长会把正常中文截成半句。
func TestCleanChatCutsByRunes(t *testing.T) {
	long := strings.Repeat("中", ChatMaxRunes+30)
	got := CleanChat(long)
	if runes := []rune(got); len(runes) != ChatMaxRunes {
		t.Fatalf("应当截到 %d 个字符，实际 %d", ChatMaxRunes, len(runes))
	}
	// 截断不能切出半个字：每个字符都还应当是完整的「中」。
	for i, r := range []rune(got) {
		if r != '中' {
			t.Fatalf("第 %d 个字符被切坏了：%q", i, r)
		}
	}
}
