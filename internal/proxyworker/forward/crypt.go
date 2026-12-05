package forward

import (
	"strconv"
	"strings"

	"xuantong/pkg/crypto"
)

// 数据面密文格式能力版本。
//
// 3 表示支持认证加密格式（v3）。能力声明经控制帧下发给后端——控制隧道
// 由 access_key 鉴权，链路上的攻击者无法伪造它，也就无法谎称对端
// 不支持新格式（明文请求头可以被剥掉，放在那里就等于没有声明）。
const ProxyCipherVersion = 3

// AAD 方向语义（收发两侧必须一致）：
//
//   - req：后端发往节点的数据（后端视角的「请求」）；
//   - rsp：节点发往后端的数据。
//
// 同一段数据在收发两侧算出的 AAD 必须相同，因此方向按「后端视角」定义，
// 而不是各按自己「发出 / 接收」来定。

// encryptFrame 把一段 TCP 数据加密为 hex 文本帧。
//
// cipherVer 是协商出的密文格式版本：>= 3 用认证加密格式（AAD 绑定方向
// 与 stream token，被篡改的帧无法跨 stream 或跨方向重放），否则用旧格式——
// 存量后端不受影响。
//
// direction 必须与接收侧的 decryptFrame 一致。
func encryptFrame(data []byte, key string, cipherVer int, subject, direction string) string {
	if cipherVer >= ProxyCipherVersion {
		return crypto.AESEncryptV3(string(data), key, crypto.CipherAAD(direction, subject))
	}
	return crypto.AESEncrypt(string(data), key)
}

// decryptFrame 解密数据帧；空串按失败处理（TCP 读循环不会产生空帧）。
//
// direction 必须与发送侧的 encryptFrame 一致。
func decryptFrame(hexData, key string, cipherVer int, subject, direction string) ([]byte, bool) {
	var plain string
	if cipherVer >= ProxyCipherVersion {
		// AESDecryptV3Safe 要的是去掉 "v3:" 前缀的十六进制串。
		p, ok := crypto.AESDecryptV3Safe(
			strings.TrimPrefix(hexData, crypto.CipherV3Prefix), key,
			crypto.CipherAAD(direction, subject))
		if !ok {
			return nil, false
		}
		plain = p
	} else {
		plain = crypto.AESDecrypt(hexData, key)
	}
	if plain == "" {
		return nil, false
	}
	return []byte(plain), true
}

// negotiatedCipherVer 返回本次传输协商出的密文格式版本。
//
// 双方都支持才用新格式：后端声明的版本低（或未声明）就回落到旧格式，
// 存量后端不受影响。
func negotiatedCipherVer(peerVer int) int {
	if peerVer >= ProxyCipherVersion {
		return ProxyCipherVersion
	}
	return peerVer
}

// openFrameFor 构造 open 控制帧。
//
// 段数随模式与后门能力协商结果变化：
//
//   - 固定模式（mode=port）：保持存量格式。后端未声明能力（存量后门）时发
//     **三段** `open|token|stream_key`，声明了能力才发四段（多一段密文格式版本）。
//     段数必须与后端的解析口径一致：旧后门只接受三段，给它带目标段会被丢弃。
//   - SOCKS5 模式（mode=socks5）：第 4 段固定为目标 host:port（动态目标经控制帧
//     下发，后门据此拨号）；后端声明能力时再追加第 5 段密文格式版本。
//
// 目标只可能出现在 SOCKS5 模式，而该模式要求后门具备 proxy_socks_v1 能力
// （master 在创建前校验），因此固定模式的存量后门永远不会收到带目标的帧。
func openFrameFor(peerVer int, socks5 bool, token, streamKey, target string) string {
	frame := "open|" + token + "|" + streamKey
	if socks5 {
		frame += "|" + target
	}
	if peerVer >= ProxyCipherVersion {
		frame += "|" + strconv.Itoa(ProxyCipherVersion)
	}
	return frame
}
