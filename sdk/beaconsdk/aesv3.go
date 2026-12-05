package beaconsdk

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"sync"
)

// 数据面密文格式常量。
//
// 旧格式：hex(CBC(固定 IV=key[:16], PKCS7(明文)))，同一明文密文恒定。
// 新格式（v2）："v2:" + hex(随机 IV ‖ CBC(该 IV, PKCS7(明文)))，
// 每次加密的 IV 都来自 crypto/rand，同一明文两次加密得到不同密文。
//
// 本文件与后门模板的 tools/aestools.go 必须逐字节一致（仅包名不同），
// internal/httpworker/builder 下的守护测试会校验这一点。
const (
	// CipherV2Prefix 是新格式密文的 ASCII 前缀，解密侧据此自动判别格式。
	// 判别只能靠前缀，不能靠密文长度——CBC 没有认证，把旧密文当成新密文解
	// 会得到"长度合法但明文错误"的结果，静默更难发现。
	CipherV2Prefix = "v2:"

	// CipherHeader 是数据面请求头里的密文格式能力通告头。
	// 声明本端支持新格式的端点带上它，服务端据此选择回包格式。
	CipherHeader = "X-VB-Cipher"

	// CipherVersion2 是新格式的版本号（能力通告头的取值）。
	CipherVersion2 = "2"

	// CipherV3Prefix 是认证加密格式的 ASCII 前缀，解密侧据此自动判别格式。
	//
	// v3 是 AES-128-GCM：nonce(12) ‖ ciphertext ‖ tag(16)，每条消息独立 nonce。
	// 与 v1/v2 的本质区别是**有认证**——密文被篡改时 tag 校验失败，
	// 接收端直接拒收，不会把被篡改的内容当作有效明文交给上层。
	CipherV3Prefix = "v3:"

	// CipherVersion3 是认证加密格式的版本号（能力通告头的取值）。
	CipherVersion3 = "3"

	// CipherVersion3Int 是认证加密格式的版本号（数值形式）。
	//
	// 握手帧里的能力声明用数值（JSON 数字），请求头用字符串——两处载体
	// 不同，各自的常量分开定义，避免混用。
	CipherVersion3Int = 3

	// CipherV3NonceBytes 是 v3 格式的 nonce 字节数（GCM 标准 12 字节）。
	CipherV3NonceBytes = 12

	// CipherV3TagBytes 是 v3 格式的认证标签字节数（GCM 标准 16 字节）。
	CipherV3TagBytes = 16
)

// 加密函数
// 实例：AESEncrypt(字符串类型的数据，字符串类型加密密钥) 返回 16进制字符串
//
// 面对的是不可信输入（后门报文、伪装接口被扫描），因此任何异常
// （密钥长度不为 16 位）都返回空串，绝不 panic——旧版在这里 panic，
// 密钥长度配错时每条消息都会崩掉一次会话。
//
// 需要随机 IV 的新格式请显式调用 AESEncryptV2，不要改这里的输出格式——
// master 存储侧、代理转发隧道等未接入的调用点依赖旧格式的确定性。
func AESEncrypt(strData, key_str string) string {
	//判断密钥是否等于 16 位
	if len(key_str) != 16 {
		return ""
	}
	//将字符串转化为 byte
	origData := []byte(strData)
	key := []byte(key_str)
	//获取block块
	block, err := aes.NewCipher(key)
	if err != nil {
		return ""
	}
	//补码
	origData = PKCS7Padding(origData, block.BlockSize())
	//加密模式，
	blockMode := cipher.NewCBCEncrypter(block, key[:block.BlockSize()])
	//创建明文长度的数组
	crypted := make([]byte, len(origData))
	//加密明文
	blockMode.CryptBlocks(crypted, origData)
	//转化成 16 进制字符串，方便传输
	rst := hex.EncodeToString(crypted)
	return rst
}

// AESEncryptV2 用随机 IV 加密，返回 "v2:" + hex(IV ‖ 密文)。
//
// 与 AESEncrypt 的差别只有 IV：IV 取自 crypto/rand 的 16 字节随机数，
// 因此同一明文两次加密得到不同密文，避免固定 IV 带来的密文可辨识与
// 首块可预测问题。密钥长度非 16 位或随机源失败时返回空串，绝不 panic。
func AESEncryptV2(strData, key_str string) string {
	if len(key_str) != 16 {
		return ""
	}
	key := []byte(key_str)
	block, err := aes.NewCipher(key)
	if err != nil {
		return ""
	}
	blockSize := block.BlockSize()
	iv := make([]byte, blockSize)
	if _, err := rand.Read(iv); err != nil {
		return ""
	}
	origData := PKCS7Padding([]byte(strData), blockSize)
	crypted := make([]byte, len(origData))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(crypted, origData)
	buf := make([]byte, 0, len(iv)+len(crypted))
	buf = append(buf, iv...)
	buf = append(buf, crypted...)
	return CipherV2Prefix + hex.EncodeToString(buf)
}

// 解密
// AESDecrypt(字符串类型的数据，字符串类型的16位密钥) 返回 字符串数据
//
// 自动判别密文格式：以 "v2:" 开头的是随机 IV 新格式，否则按旧固定 IV 格式
// 处理，两种格式互不干扰。
//
// 面对的是不可信输入（后门报文、伪装接口被扫描），因此任何异常
// （密钥长度、非 hex、密文长度不是块大小整数倍、填充非法）都返回空串，
// 绝不 panic——旧版会在空载荷上越界 panic，被扫描器一打就是 500。
func AESDecrypt(hexdata, key_str string) string {
	plain, _ := AESDecryptSafe(hexdata, key_str)
	return plain
}

// AESDecryptSafe 是 AESDecrypt 的安全版本：显式校验 hex、块长度与 padding，
// 失败返回 ok=false。代理转发数据面必须使用该函数，避免畸形密文触发 panic；
// 随机 IV 新格式的解密也只能走这里——固定 IV 时代的宽松去补码会把随机噪声
// 当成合法明文返回。
func AESDecryptSafe(hexdata, key_str string) (string, bool) {
	if len(key_str) != 16 {
		return "", false
	}
	if strings.HasPrefix(hexdata, CipherV3Prefix) {
		// v3 的 AAD 必填：没有 AAD 就无法验证 tag，这里明确拒收而不是
		// 悄悄解出一个错误结果。带 AAD 的解密走 AESDecryptV3Safe。
		return "", false
	}
	if strings.HasPrefix(hexdata, CipherV2Prefix) {
		return aesDecryptV2Safe(strings.TrimPrefix(hexdata, CipherV2Prefix), key_str)
	}
	crypted, err := hex.DecodeString(hexdata)
	if err != nil || len(crypted) == 0 || len(crypted)%aes.BlockSize != 0 {
		return "", false
	}
	key := []byte(key_str)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", false
	}
	blockSize := block.BlockSize()
	blockMode := cipher.NewCBCDecrypter(block, key[:blockSize])
	origData := make([]byte, len(crypted))
	blockMode.CryptBlocks(origData, crypted)
	origData, ok := PKCS7UnPaddingSafe(origData)
	if !ok {
		return "", false
	}
	return string(origData), true
}

// aesDecryptV2Safe 解随机 IV 新格式密文（已去掉 "v2:" 前缀的十六进制串）。
func aesDecryptV2Safe(hexdata, key_str string) (string, bool) {
	if len(key_str) != 16 {
		return "", false
	}
	raw, err := hex.DecodeString(hexdata)
	if err != nil || len(raw) <= aes.BlockSize {
		return "", false
	}
	blockSize := aes.BlockSize
	iv := raw[:blockSize]
	crypted := raw[blockSize:]
	if len(crypted)%blockSize != 0 {
		return "", false
	}
	block, err := aes.NewCipher([]byte(key_str))
	if err != nil {
		return "", false
	}
	origData := make([]byte, len(crypted))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(origData, crypted)
	origData, ok := PKCS7UnPaddingSafe(origData)
	if !ok {
		return "", false
	}
	return string(origData), true
}

// CipherVersionOf 判别一段密文所属的格式版本：2 = 随机 IV 新格式，
// 1 = 固定 IV 旧格式。判别只能看 ASCII 前缀，不能看长度——CBC 没有认证，
// 把旧密文按新格式解会得到"长度合法但明文错误"的结果，静默更难发现。
func CipherVersionOf(ciphertext string) int {
	if strings.HasPrefix(ciphertext, CipherV3Prefix) {
		return 3
	}
	if strings.HasPrefix(ciphertext, CipherV2Prefix) {
		return 2
	}
	return 1
}

// SupportsCipherV2 判断能力通告头的取值是否声明支持随机 IV 新格式。
// 头缺失或取值非法时返回 false，即按旧格式处理。
func SupportsCipherV2(header string) bool {
	v, err := strconv.Atoi(strings.TrimSpace(header))
	if err != nil {
		return false
	}
	return v >= 2
}

// CipherState 记录一条数据面连接上对端的密文格式能力。
//
// 服务端按对端的能力请求头设置（SetPeerV2）；后端侧每收到一条密文就观察
// 其格式，收到新格式即置位（Observe），之后本连接的上行帧改用
// AESEncryptV2。首帧仍用旧格式——旧服务端解不开新格式，上行贸然切换会让
// 存量后门立刻失去数据面能力。
//
// 每条连接各自持有一份，不得放在包级全局变量上。
type CipherState struct {
	mu     sync.Mutex
	peerV2 bool
	// peerV3 表示对端已观测到认证加密格式（收到过 v3 密文）。
	peerV3 bool
	// declared 是本端在握手里声明的能力版本（0 = 未声明新格式）。
	//
	// 声明即承诺：声明 v3 后收到 v1/v2 密文必须拒收，否则中间人只要剥掉
	// 能力声明就能让整条会话降级回无认证的 CBC。
	declared int
}

// NewCipherState 构造连接级状态：初始认为对端仍用旧格式。
func NewCipherState() *CipherState {
	return &CipherState{}
}

// SetPeerV2 直接设置对端能力（服务端按能力请求头调用）。
func (s *CipherState) SetPeerV2(v2 bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.peerV2 = v2
}

// Observe 观察收到的一条密文；是新格式则置位。
func (s *CipherState) Observe(ciphertext string) {
	if s == nil {
		return
	}
	version := CipherVersionOf(ciphertext)
	if version != 2 && version != 3 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.peerV2 = true
	if version == 3 {
		s.peerV3 = true
	}
}

// PeerV2 报告对端是否已切换到新格式。
func (s *CipherState) PeerV2() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.peerV2
}

// Encrypt 按当前协商结果加密上行内容。
func (s *CipherState) Encrypt(plain, key string) string {
	return s.EncryptAAD(plain, key, "")
}

// EncryptAAD 按协商结果加密，aad 绑定方向与内容标识。
//
// 协商顺序：双方都声明/观测到 v3 时用认证加密格式；否则回落到 v2；
// 都没有则用 v1（旧格式，供存量后端与存储侧使用）。
//
// aad 只在 v3 下生效——v1/v2 没有认证，AAD 传了也没人校验。
func (s *CipherState) EncryptAAD(plain, key string, aad string) string {
	if s.UsesV3() {
		return AESEncryptV3(plain, key, aad)
	}
	if s.PeerV2() {
		return AESEncryptV2(plain, key)
	}
	return AESEncrypt(plain, key)
}

// DecryptAAD 按协商结果解密，aad 必须与加密时完全一致。
//
// 返回空串表示解密失败（含被篡改、AAD 不匹配、格式不被接受）。
func (s *CipherState) DecryptAAD(ciphertext, key string, aad string) (string, bool) {
	// fail-closed：**对端**声明了 v3 就只接受 v3。收到更弱的格式即拒收——
	// 否则中间人只要让对端降级，整条会话就退回无认证的 CBC，
	// 而双方都以为还在用新格式。
	//
	// 判据是对端的能力（peerV3），不是本端的声明（declared）：本端声明
	// v3 只是「我支持」，对端声明 v3 才是「它会用」——只有后者才构成
	// 双方对格式的承诺。
	if s.peerV3 && CipherVersionOf(ciphertext) < 3 {
		return "", false
	}
	if s.UsesV3() {
		p, ok := AESDecryptV3Safe(strings.TrimPrefix(ciphertext, CipherV3Prefix), key, aad)
		if !ok {
		}
		return p, ok
	}
	plain, ok := AESDecryptSafe(ciphertext, key)
	if !ok {
		return "", false
	}
	return plain, true
}

// SetPeerV3 标记对端支持认证加密格式。
func (s *CipherState) SetPeerV3(v3 bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.peerV3 = v3
}

// SetDeclared 记录本端在握手里声明的能力版本（0 = 未声明新格式）。
func (s *CipherState) SetDeclared(version int) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.declared = version
}

// Declared 返回本端声明的能力版本。
func (s *CipherState) Declared() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.declared
}

// PeerV3 报告是否已观测到对端使用认证加密格式。
func (s *CipherState) PeerV3() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.peerV3
}

// UsesV3 报告本连接是否使用认证加密格式。
//
// 条件：双方都声明 v3（declared >= 3）且已观测到对端使用 v3 密文。
// 只声明不用是不行的——对端可能不支持，发 v3 会让会话直接断掉。
func (s *CipherState) UsesV3() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.declared >= 3 && s.peerV3
}

// PKCS7 的填充方式
// 去补码（非法输入返回 nil，不 panic）。
func PKCS7UnPadding(origData []byte) []byte {
	out, _ := PKCS7UnPaddingSafe(origData)
	return out
}

// PKCS7UnPaddingSafe 校验并去除 PKCS7 填充。
func PKCS7UnPaddingSafe(origData []byte) ([]byte, bool) {
	length := len(origData)
	if length == 0 {
		return nil, false
	}
	unpadding := int(origData[length-1])
	if unpadding <= 0 || unpadding > length || unpadding > aes.BlockSize {
		return nil, false
	}
	for _, b := range origData[length-unpadding:] {
		if int(b) != unpadding {
			return nil, false
		}
	}
	return origData[:length-unpadding], true
}

// 补码
func PKCS7Padding(origData []byte, blockSize int) []byte {
	//计算需要补几位数
	padding := blockSize - len(origData)%blockSize
	//在切片后面追加char数量的byte(char)
	padtext := bytes.Repeat([]byte{byte(padding)}, padding)
	return append(origData, padtext...)
}

// DeriveKey 按固定顺序拼接材料并做 SHA-256，取前 16 个原始字节作为 AES-128 密钥。
//
// 各数据面的帧密钥改由目标节点按会话或按 stream 直接铸发，不再经本函数派生。
// 本函数保留为通用派生原语；后门模板的 tools.DeriveKey 必须与此实现完全一致。
// 返回的是 16 字节原始串（不是 16 个 hex 字符）。
func DeriveKey(material ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(material, "|")))
	return string(sum[:16])
}

// ---------------- v3：认证加密格式 ----------------
//
// v1/v2 都是 AES-CBC 且**没有认证**：密文被翻转一位，解密方只会在
// "padding 非法"时察觉，而且成功与失败的返回路径不同——这既是可篡改的
// 来源（改 Offset/Index 字段），也是 padding oracle 的来源。
//
// v3 改用 AES-128-GCM：密文带认证标签，改一位就会被 tag 校验拒绝。
// AAD 额外绑定方向与内容标识，使被篡改的帧无法跨方向、跨对象重放。
//
// 格式："v3:" + hex(nonce12 ‖ ciphertext ‖ tag16)
//
// nonce 每条消息独立取自 crypto/rand：GCM 的 nonce 复用是灾难性的
// （同密钥下会泄露明文并使伪造变得可行）。

// AESEncryptV3 用 AES-128-GCM 加密，返回 "v3:" + hex(nonce‖ct‖tag)。
//
// aad 是附加认证数据：它不加密，但参与认证。把它绑定到方向与内容标识
// （如 "vb3|req|objkey"），被篡改的帧就无法被挪用到另一个方向或对象上。
//
// 密钥必须是 16 位；非法输入返回空串，绝不 panic——本包面对的是不可信输入。
func AESEncryptV3(plaintext string, keyStr string, aad string) string {
	if len(keyStr) != 16 {
		return ""
	}
	block, err := aes.NewCipher([]byte(keyStr))
	if err != nil {
		return ""
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return ""
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return ""
	}
	sealed := gcm.Seal(nil, nonce, []byte(plaintext), []byte(aad))
	out := make([]byte, 0, len(nonce)+len(sealed))
	out = append(out, nonce...)
	out = append(out, sealed...)
	return CipherV3Prefix + hex.EncodeToString(out)
}

// AESDecryptV3Safe 解认证加密格式密文（已去掉 "v3:" 前缀的十六进制串）。
//
// aad 必须与加密时**完全一致**，否则 tag 校验失败——这是有意的：
// 收发两侧对 AAD 的构造不一致会立刻暴露，而不是静默解出错误内容。
//
// 失败返回 ok=false：密文非法、tag 校验不通过、AAD 不匹配。
func AESDecryptV3Safe(hexdata, keyStr string, aad string) (string, bool) {
	if len(keyStr) != 16 {
		return "", false
	}
	raw, err := hex.DecodeString(hexdata)
	if err != nil {
		return "", false
	}
	block, err := aes.NewCipher([]byte(keyStr))
	if err != nil {
		return "", false
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", false
	}
	if len(raw) < gcm.NonceSize()+gcm.Overhead() {
		return "", false
	}
	nonce := raw[:gcm.NonceSize()]
	sealed := raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, sealed, []byte(aad))
	if err != nil {
		return "", false
	}
	return string(plain), true
}

// SealV3Raw 用 AES-128-GCM 封装明文，返回 nonce12‖密文‖tag16 的**原始字节**。
//
// 与 AESEncryptV3 的区别：后者把结果编码成 "v3:" + 十六进制串，线上要多付
// 一倍字节；本函数直接给原始字节，供二进制帧协议（长度前缀 + 密文）使用。
//
// aad 是附加认证数据：它不加密，但参与认证。把它绑定到方向与内容标识
// （如 "vb2fs|req|<会话标识>"），被篡改的帧就无法被挪用到另一个方向或会话上。
//
// 密钥必须是 16 位；非法输入返回错误，绝不 panic——本包面对的是不可信输入。
func SealV3Raw(plaintext, key []byte, aad string) ([]byte, error) {
	if len(key) != 16 {
		return nil, errors.New("密钥长度非法")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nil, nonce, plaintext, []byte(aad))
	out := make([]byte, 0, len(nonce)+len(sealed))
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

// OpenV3Raw 打开 SealV3Raw 的输出，返回明文。
//
// aad 必须与加密时**完全一致**，否则 tag 校验失败——这是有意的：
// 收发两侧对 AAD 的构造不一致会立刻暴露，而不是静默解出错误内容。
//
// 失败返回错误：密文过短、tag 校验不通过或 AAD 不匹配。
func OpenV3Raw(sealed, key []byte, aad string) ([]byte, error) {
	if len(key) != 16 {
		return nil, errors.New("密钥长度非法")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(sealed) < gcm.NonceSize()+gcm.Overhead() {
		return nil, errors.New("密文长度非法")
	}
	nonce := sealed[:gcm.NonceSize()]
	ct := sealed[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ct, []byte(aad))
	if err != nil {
		return nil, errors.New("认证失败")
	}
	return plain, nil
}

// SupportsCipherV3 判断能力通告头的取值是否声明支持认证加密格式。
//
// 头缺失或取值非法时返回 false，即按旧格式处理。
func SupportsCipherV3(header string) bool {
	v, err := strconv.Atoi(strings.TrimSpace(header))
	if err != nil {
		return false
	}
	return v >= 3
}

// AcceptsCipherVersion 判断一段密文的格式版本是否被本端接受。
//
// 用于「声明能力后拒绝降级」：本端一旦声明支持 v3，收到 v1/v2 密文就必须
// 拒绝——否则中间人只要剥掉能力通告头就能让整条会话降级回无认证的 CBC。
//
// declared 为本端声明的能力版本（0 表示未声明任何新格式）：
//   - declared == 0：未声明新格式，v1/v2 照常接受（兼容存量后端）；
//   - declared >= 3：只接受 v3 及更高版本，v1/v2 一律拒收。
//
// 收到高于 declared 的版本时也拒收：本端没有更高版本的解密实现，
// 静默按低版本解会得到"长度合法但明文错误"的结果。
func AcceptsCipherVersion(declared int, ciphertext string) bool {
	version := CipherVersionOf(ciphertext)
	if declared <= 0 {
		// 未声明新格式：只接受旧格式（v3 需要 AAD，不在此路径处理）。
		return version < 3
	}
	if declared >= 3 {
		return version >= 3
	}
	return version == declared
}

// ---------------- v3 的 AAD 构造 ----------------
//
// AAD（附加认证数据）不加密，但参与认证：把它绑定到方向与内容标识，
// 被篡改的帧就无法跨方向、跨对象重放。
//
// 构造放在这里（而不是各调用点自己拼）：服务端与四棵后端模板树必须
// 逐字节一致——AAD 差一个字符，收发两侧就解不开。pkg/crypto 与
// tools/aestools.go 的 parity 测试守护这一点。

// CipherAADDirectionRequest 是请求方向标识。
const CipherAADDirectionRequest = "req"

// CipherAADDirectionResponse 是响应方向标识。
const CipherAADDirectionResponse = "rsp"

// CipherAAD 构造数据面 v3 帧的 AAD。
//
// 格式："vb3|<方向>|<内容标识>"。方向取 req/rsp；内容标识是对象 key、
// stream token 之类——同一把密钥下的不同内容因此互不接受对方的帧。
func CipherAAD(direction, subject string) string {
	return "vb3|" + direction + "|" + subject
}

// AESDecryptV3 解认证加密格式密文（接受带 "v3:" 前缀的完整密文）。
//
// 与 AESDecryptV3Safe 的区别：后者要的是去掉前缀的十六进制串，这个直接
// 吃完整密文——调用点不必各自记得剥前缀（漏一处就是解不开）。
func AESDecryptV3(ciphertext, keyStr string, aad string) (string, bool) {
	return AESDecryptV3Safe(strings.TrimPrefix(ciphertext, CipherV3Prefix), keyStr, aad)
}

// ---------------- 终端面的能力声明帧 ----------------
//
// 终端面没有凭据握手（会话密钥由 pty_worker 铸发、经 0xB3 任务下发），
// 但**双方都知道会话密钥**——因此能力声明可以走一条加密的首帧：
// 后门连上后先用会话密钥发一条声明帧，pty_worker 尝试解密：
//   - 解密成功且内容符合声明帧格式 → 按声明的能力走；
//   - 解不开 → 视为旧格式数据帧（存量后门），按旧格式走。
//
// 这样能力声明既不可伪造（攻击者没有会话密钥），又向后兼容。

// CipherCapabilityMagic 是能力声明帧的固定前缀。
//
// 用可打印 ASCII 且不会与终端输入混淆：终端输入是任意字节，前缀带
// 明确的结构标记，解不开时它只是一段无效的 shell 输入。
const CipherCapabilityMagic = "XVB3CAP"

// CipherCapabilityFrame 构造能力声明帧的明文。
//
// 内容是本端声明的密文格式能力版本。
func CipherCapabilityFrame(declaredVer int) string {
	return CipherCapabilityMagic + "|" + strconv.Itoa(declaredVer)
}

// ParseCipherCapabilityFrame 解析能力声明帧的明文。
//
// 返回声明的版本与是否识别为能力声明帧。识别失败时 ok=false，
// 调用方按旧格式数据帧处理。
func ParseCipherCapabilityFrame(plain string) (int, bool) {
	if !strings.HasPrefix(plain, CipherCapabilityMagic) {
		return 0, false
	}
	rest := strings.TrimPrefix(plain, CipherCapabilityMagic)
	if !strings.HasPrefix(rest, "|") {
		return 0, false
	}
	v, err := strconv.Atoi(strings.TrimPrefix(rest, "|"))
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

// CipherSubjectFromKey 由会话密钥派生 AAD 的内容标识。
//
// 终端面的 AAD 需要一个**双方都知道**的标识：pty_worker 铸发会话密钥、
// 经 0xB3 任务下发给后端，双方都持有同一把密钥，因此用它的指纹做标识。
//
// 用指纹而不是密钥本身：AAD 会出现在密文的认证计算里，虽不泄露密钥，
// 但指纹让 AAD 与密钥脱钩——密钥轮换时标识不必跟着变。
func CipherSubjectFromKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:8])
}
