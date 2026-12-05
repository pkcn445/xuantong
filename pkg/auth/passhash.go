package auth

import (
	"crypto/subtle"
	"errors"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"xuantong/pkg/crypto"
)

// BcryptCost 是口令哈希的计算强度。
//
// bcrypt 的 cost 每 +1 计算量翻倍。10 是社区惯例的默认值：单次校验约
// 50–100 毫秒，足以让离线爆破的每条口令成本上升到有意义的量级，同时
// 登录仍是交互操作、不会让人等得不耐烦。
const BcryptCost = 10

// BcryptMaxPasswordBytes 是 bcrypt 能完整消化的口令字节上限。
//
// bcrypt 只看输入的前 72 字节，超出部分被静默丢弃——那会让「前 72 字节
// 相同」的两条口令等价，是不该留的口令等价性漏洞。因此超长口令在写入
// 路径上直接拒绝，不做截断。
const BcryptMaxPasswordBytes = 72

// ErrPasswordTooLong 表示口令超过 bcrypt 可完整消化的长度上限。
var ErrPasswordTooLong = errors.New("口令过长")

// bcryptPrefix 是 bcrypt 哈希串的固定前缀（$2a$ / $2b$ / $2y$）。
//
// 存储格式用它区分：库里存的是 bcrypt 哈希还是旧格式的 AES 密文。
// 旧格式是确定性加密，密文是纯十六进制串；bcrypt 哈希以 "$2" 开头，
// 两者不会混淆，因此存量库无需改写即可继续登录。
const bcryptPrefix = "$2"

// HashPassword 计算口令哈希（bcrypt）。
//
// 返回值可直接落库。bcrypt 自带随机盐，同一口令每次的哈希都不同，
// 因此库里的口令密文不泄露「哪些账号用了同一个口令」。
func HashPassword(password string) (string, error) {
	if password == "" {
		return "", errors.New("口令不能为空")
	}
	if len(password) > BcryptMaxPasswordBytes {
		return "", ErrPasswordTooLong
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), BcryptCost)
	if err != nil {
		return "", err
	}
	return string(hashed), nil
}

// VerifyPassword 校验口令是否与库里的存储值匹配。
//
// 同时支持两种存储格式：
//   - bcrypt 哈希（新）：正常路径；
//   - 旧 AES 密文（存量库）：解密后比对，让存量部署平滑过渡。
//
// secureKey 只在旧格式路径上用到——新格式不再依赖 master 的对称密钥。
func VerifyPassword(stored, password, secureKey string) bool {
	if stored == "" || password == "" {
		return false
	}
	if IsLegacyPassword(stored) {
		expected := crypto.AESEncrypt(password, secureKey)
		if expected == "" {
			return false
		}
		// 常量时间比较：避免逐字节早退泄露密文前缀。
		return subtle.ConstantTimeCompare([]byte(stored), []byte(expected)) == 1
	}
	return bcrypt.CompareHashAndPassword([]byte(stored), []byte(password)) == nil
}

// IsLegacyPassword 判断库里的口令值是否为旧格式（AES 密文）。
//
// 旧格式可逆——拿到 master.db 与 secure_key 就能解出全部明文口令。
// 存量库里用公开默认口令的账号要在启动时轮换，那需要能解出口令明文，
// 只有旧格式才解得开；新格式账号本来就不可能是公开默认口令
// （写入路径已强制校验），因此轮换覆盖面没有缺口。
func IsLegacyPassword(stored string) bool {
	return stored != "" && !strings.HasPrefix(stored, bcryptPrefix)
}

// LegacyPlaintext 解出旧格式口令的明文。
//
// 新格式返回空串：bcrypt 不可逆，没有明文可取。
func LegacyPlaintext(stored, secureKey string) string {
	if !IsLegacyPassword(stored) {
		return ""
	}
	return crypto.AESDecrypt(stored, secureKey)
}
