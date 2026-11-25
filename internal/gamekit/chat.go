package gamekit

import (
	"strings"
	"time"
)

// 聊天的两条硬约束：正文字符上限，与同一座位两次发言的最小间隔。
//
// 上限按**字符**算而不是字节：一句中文 20 个字是 60 字节，按字节限长
// 会把正常中文截成半句。120 字够说清一件事，也不至于把面板撑成小作文。
// 间隔取 700ms 是「手快连发两句没问题、按住回车刷不了屏」的量级。
const (
	ChatMaxRunes = 120
	ChatInterval = 700 * time.Millisecond
)

// CleanChat 清洗一条聊天正文：去掉首尾空白，超长按字符截断。
// 返回空串表示这条消息不该发出去。
//
// 超长是截断而不是整条丢弃：发长文的多半是手滑粘贴，前面 120 字通常
// 就是他想说的那句话，截断比不发有用。
func CleanChat(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	runes := []rune(text)
	if len(runes) > ChatMaxRunes {
		return string(runes[:ChatMaxRunes])
	}
	return text
}
