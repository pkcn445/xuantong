package auth

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"log"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/crypto"
)

// TokenTTL 是登录令牌在内置会话存储中的有效期。
const TokenTTL = 10800 * time.Second

// Token 是控制台登录令牌的明文结构，整体 AES 加密为 hex 串后放在 Authorization 头里传递。
type Token struct {
	Username string
	Role     string
	Sign     string
}

// TokenService 负责签发、校验、注销控制台令牌。
// 服务中心持有内置会话存储与 SessionKey，直接本地校验；
// 内置 worker 没有会话存储，其操作员面走 master 铸发的临时凭证，不经此路径；
// 自定义 worker 的操作员 HTTP 接口需要远程校验操作员令牌时，改为直连 master 控制台 HTTP 面。
type TokenService struct {
	SessionKey string
	Sessions   SessionStore
}

// New 构造令牌服务。
func New(sessionKey string, store SessionStore) *TokenService {
	return &TokenService{SessionKey: sessionKey, Sessions: store}
}

// Create 签发令牌：签名 = MD5(用户名+角色+时间戳)，时间戳同时写入内置会话存储作为有效期依据。
func (s *TokenService) Create(username, role string) string {
	if username == "" && role == "" {
		log.Println("信息不能为空！")
		return ""
	}
	if s == nil || s.Sessions == nil {
		return ""
	}
	token := Token{Username: username, Role: role}
	// 时间戳加随机抖动保证同秒多次签发的签名互不相同；抖动取自 crypto/rand，
	// 避免会话签名的输入可预测。读取失败时退化为纯时间戳（仅影响唯一性）。
	jitter := int64(0)
	var jb [8]byte
	if _, err := rand.Read(jb[:]); err == nil {
		jitter = int64(binary.BigEndian.Uint64(jb[:])&(1<<63-1)) % 100000
	}
	timestr := strconv.Itoa(int(time.Now().Unix() + jitter))
	sum := md5.Sum([]byte(username + role + timestr))
	token.Sign = hex.EncodeToString(sum[:])

	raw, err := json.Marshal(token)
	if err != nil {
		log.Println("json格式化错误", err)
		return ""
	}
	encrypted := crypto.AESEncrypt(string(raw), s.SessionKey)
	if encrypted == "" {
		log.Println("生成密钥错误")
		return ""
	}
	if err := s.Sessions.Set(token.Username, timestr, TokenTTL); err != nil {
		log.Println("内置会话存储设置 key 错误", err)
		return ""
	}
	return encrypted
}

// Delete 注销某个用户的令牌。
func (s *TokenService) Delete(username string) bool {
	if username == "" {
		log.Println("释放 key 参数不能为空")
		return false
	}
	if s == nil || s.Sessions == nil {
		return false
	}
	return s.Sessions.Del(username) == nil
}

// Verify 校验加密令牌串，成功返回用户名与角色。
// 供本进程直接校验（服务中心），或由 ValidateToken RPC 复用。
func (s *TokenService) Verify(tokenString string) (username, role string, ok bool) {
	if tokenString == "" {
		return "", "", false
	}
	if s == nil || s.Sessions == nil {
		return "", "", false
	}
	plain := crypto.AESDecrypt(tokenString, s.SessionKey)
	if plain == "" {
		return "", "", false
	}
	var token Token
	if err := json.Unmarshal([]byte(plain), &token); err != nil {
		return "", "", false
	}
	timestr, found, err := s.Sessions.Get(token.Username)
	if err != nil {
		log.Println("查询错误！", err)
		return "", "", false
	}
	if !found {
		return "", "", false
	}
	sum := md5.Sum([]byte(token.Username + token.Role + timestr))
	if hex.EncodeToString(sum[:]) != token.Sign {
		return "", "", false
	}
	return token.Username, token.Role, true
}

// Middleware 是 gin 鉴权中间件，校验通过后把 username/role 写入上下文。
func (s *TokenService) Middleware(c *gin.Context) {
	tokenString := c.Request.Header.Get("Authorization")
	if tokenString == "" {
		c.JSON(200, gin.H{"code": 401, "message": "无效信息！token应为 RSA 加密串"})
		c.Abort()
		return
	}
	username, role, ok := s.Verify(tokenString)
	if !ok {
		c.JSON(200, gin.H{"code": 401, "message": "无效 token"})
		c.Abort()
		return
	}
	c.Set("username", username)
	c.Set("role", role)
	c.Next()
}
