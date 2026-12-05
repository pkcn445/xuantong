package auth

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"xuantong/sdk/util"
)

const (
	// MinPasswordLength 是操作员口令的最小长度。
	MinPasswordLength = 8
	// GeneratedPasswordLength 是随机生成的初始口令长度。
	GeneratedPasswordLength = 16
)

// publicDefaultPasswords 是历史上公开过的默认口令。
//
// 这份口令曾写进 CLAUDE.md、README 与 build/README，任何拿到文档或仓库的人
// 都知道，因此用户库里还留着它们的账号一律视为已泄露：master 启动时轮换，
// 接口写入路径上直接拒绝。
var publicDefaultPasswords = []string{
	"12306.com", "admin", "123456", "12306", "password", "xuantong", "root",
}

// GeneratePassword 生成 n 位随机口令（crypto/rand）。
//
// 字符表去掉了容易混淆的 0/O/1/l/I——口令要被人从终端抄到浏览器里，
// 看错一个字符就登不进去。
func GeneratePassword(n int) string {
	if n <= 0 {
		n = GeneratedPasswordLength
	}
	return util.RandomKey(n)
}

// ValidatePassword 校验口令强度。
//
// 规则只有三条：够长、不是公开默认口令、不等于用户名。刻意不设复杂度
// 组合要求——真正起作用的是长度与不可猜测性，强制符号组合只会把口令
// 推向"写在便利贴上"的结果。
func ValidatePassword(password, username string) error {
	pwd := strings.TrimSpace(password)
	if pwd == "" {
		return fmt.Errorf("口令不能为空")
	}
	if utf8.RuneCountInString(pwd) < MinPasswordLength {
		return fmt.Errorf("口令长度不得少于 %d 位", MinPasswordLength)
	}
	if IsPublicDefaultPassword(pwd) {
		return fmt.Errorf("不得使用公开的默认口令")
	}
	if username != "" && pwd == strings.TrimSpace(username) {
		return fmt.Errorf("口令不得与用户名相同")
	}
	return nil
}

// IsPublicDefaultPassword 判断口令是否属于公开默认口令表。
func IsPublicDefaultPassword(password string) bool {
	pwd := strings.TrimSpace(password)
	for _, p := range publicDefaultPasswords {
		if strings.EqualFold(pwd, p) {
			return true
		}
	}
	return false
}
