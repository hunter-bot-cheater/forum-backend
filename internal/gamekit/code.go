package gamekit

import (
	"crypto/rand"
	"encoding/hex"
	"math/big"
)

// NewToken 生成 16 位十六进制随机串，给邀请 id 这类会出现在 URL 里的标识用。
//
// 用 crypto/rand 而不是自增：可枚举的 id 等于让别人替你接受邀请。
func NewToken() (string, error) {
	buffer := make([]byte, 8)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return hex.EncodeToString(buffer), nil
}

// NewRoomCode 生成 6 位数字房号。
//
// 6 位是因为要能口头报出来、也能手输；纯数字省掉「0 和 O」这类歧义字符。
// 撞号由调用方的唯一索引兜住，撞了就换一个重试。
func NewRoomCode() (string, error) {
	limit := big.NewInt(1000000)
	number, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return "", err
	}
	// 前导 0 也要保留：房号是 6 位字符串，不是数字。
	code := number.String()
	for len(code) < 6 {
		code = "0" + code
	}
	return code, nil
}
