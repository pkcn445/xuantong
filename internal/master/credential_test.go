package master

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"xuantong/internal/testutil"
	"xuantong/pkg/auth"
	"xuantong/pkg/config"
	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
)

const testSecureKey = "0123456789abcdef"

// setupCredentialDB 准备一份空的 master 库。
func setupCredentialDB(t *testing.T) {
	t.Helper()
	db := testutil.OpenDB(t, filepath.Join(t.TempDir(), "master.db"))
	if err := model.AutoMigrate(db, model.CenterModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
}

// newTestTokenService 起一份内置会话存储，返回令牌服务。
func newTestTokenService(t *testing.T) *auth.TokenService {
	t.Helper()
	return auth.New(testSecureKey, auth.NewSessionStore())
}

// captureLog 捕获标准日志，用于断言日志里不出现口令明文。
func captureLog(t *testing.T) *strings.Builder {
	t.Helper()
	buf := &strings.Builder{}
	old := log.Writer()
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(old) })
	return buf
}

// TestBootstrapCredentialsCreatesAdmin 断言空库启动时创建管理员并写引导文件。
func TestBootstrapCredentialsCreatesAdmin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不保留 POSIX 文件权限位")
	}
	setupCredentialDB(t)
	tokens := newTestTokenService(t)
	cfg := &config.Config{}
	cfg.Keys.SecureKey = testSecureKey

	dir := t.TempDir()
	configPath := filepath.Join(dir, "master.json")
	logs := captureLog(t)

	if err := bootstrapCredentials(cfg, tokens, configPath, ""); err != nil {
		t.Fatalf("引导初始口令失败：%v", err)
	}

	admin, err := model.FindUser("admin")
	if err != nil || admin == nil {
		t.Fatalf("管理员账号未创建：%v", err)
	}
	// 库里存的是单向哈希，明文取不回来；引导文件里的明文才是交付给用户的。
	entries, err := auth.ReadBootstrapEntries(auth.BootstrapPath(configPath))
	if err != nil {
		t.Fatalf("读引导文件失败：%v", err)
	}
	if len(entries) != 1 || entries[0].Username != "admin" {
		t.Fatalf("引导文件条目不正确：%+v", entries)
	}
	plain := entries[0].Password
	if plain == "" || plain == "12306.com" {
		t.Fatalf("管理员口令 = %q，期望随机口令", plain)
	}
	if auth.ValidatePassword(plain, "admin") != nil {
		t.Fatalf("生成的口令不合规：%q", plain)
	}
	// 引导文件里的口令必须能登进库里那条记录。
	if !auth.VerifyPassword(admin.Password, plain, testSecureKey) {
		t.Fatal("引导文件里的口令与库里记录不匹配")
	}

	// 引导文件权限 0600。
	info, err := os.Stat(auth.BootstrapPath(configPath))
	if err != nil {
		t.Fatalf("读引导文件属性失败：%v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("引导文件权限 = %o，期望 600", perm)
	}

	// 日志里不能出现口令明文。
	if strings.Contains(logs.String(), plain) {
		t.Fatal("日志里出现了口令明文")
	}
}

// TestBootstrapCredentialsRotatesPublicDefault 断言存量公开默认口令在启动时被轮换。
func TestBootstrapCredentialsRotatesPublicDefault(t *testing.T) {
	setupCredentialDB(t)
	tokens := newTestTokenService(t)
	cfg := &config.Config{}
	cfg.Keys.SecureKey = testSecureKey

	// 造一个仍用公开默认口令的存量账号，并给它签发一个会话。
	legacy := model.UserInfoDb{
		Id: "legacy-1", Username: "admin", Rolename: "admin",
		Password: crypto.AESEncrypt("12306.com", testSecureKey),
	}
	if err := model.DB.Create(&legacy).Error; err != nil {
		t.Fatalf("造存量账号失败：%v", err)
	}
	token := tokens.Create("admin", "admin")
	if token == "" {
		t.Fatal("签发令牌失败")
	}

	dir := t.TempDir()
	configPath := filepath.Join(dir, "master.json")
	if err := bootstrapCredentials(cfg, tokens, configPath, ""); err != nil {
		t.Fatalf("引导初始口令失败：%v", err)
	}

	admin, _ := model.FindUser("admin")
	// 公开默认口令必须不再能通过校验。
	if auth.VerifyPassword(admin.Password, "12306.com", testSecureKey) {
		t.Fatal("公开默认口令未被轮换")
	}
	// 轮换出的新口令在引导文件里。
	rotatedEntries, err := auth.ReadBootstrapEntries(auth.BootstrapPath(configPath))
	if err != nil {
		t.Fatalf("读引导文件失败：%v", err)
	}
	if len(rotatedEntries) != 1 {
		t.Fatalf("引导文件条目不正确：%+v", rotatedEntries)
	}
	newPlain := rotatedEntries[0].Password
	if auth.ValidatePassword(newPlain, "admin") != nil {
		t.Fatalf("轮换出的口令不合规：%q", newPlain)
	}
	if !auth.VerifyPassword(admin.Password, newPlain, testSecureKey) {
		t.Fatal("轮换出的口令与库里记录不匹配")
	}

	// 挂在旧口令上的会话必须一起作废。
	if _, _, ok := tokens.Verify(token); ok {
		t.Fatal("轮换口令后旧会话仍然有效")
	}
}

// TestBootstrapCredentialsOverridePassword 断言运维显式指定的口令生效。
func TestBootstrapCredentialsOverridePassword(t *testing.T) {
	setupCredentialDB(t)
	tokens := newTestTokenService(t)
	cfg := &config.Config{}
	cfg.Keys.SecureKey = testSecureKey

	dir := t.TempDir()
	configPath := filepath.Join(dir, "master.json")
	if err := bootstrapCredentials(cfg, tokens, configPath, "Specified9Pass"); err != nil {
		t.Fatalf("引导初始口令失败：%v", err)
	}
	admin, _ := model.FindUser("admin")
	if !auth.VerifyPassword(admin.Password, "Specified9Pass", testSecureKey) {
		t.Fatal("指定的口令未生效")
	}
}

// TestBootstrapCredentialsRejectsWeakOverride 断言不合规的指定口令被拒绝。
func TestBootstrapCredentialsRejectsWeakOverride(t *testing.T) {
	setupCredentialDB(t)
	tokens := newTestTokenService(t)
	cfg := &config.Config{}
	cfg.Keys.SecureKey = testSecureKey

	configPath := filepath.Join(t.TempDir(), "master.json")
	err := bootstrapCredentials(cfg, tokens, configPath, "12306.com")
	if err == nil {
		t.Fatal("公开默认口令应被拒绝")
	}
	if !strings.Contains(err.Error(), "不合规") {
		t.Fatalf("错误信息 = %q，期望包含“不合规”", err.Error())
	}
	// 拒绝时不留下半成品账号。
	if admin, _ := model.FindUser("admin"); admin != nil {
		t.Fatal("口令不合规时不应创建账号")
	}
}

// TestBootstrapCredentialsKeepsStrongPassword 断言强口令的存量账号不被轮换。
func TestBootstrapCredentialsKeepsStrongPassword(t *testing.T) {
	setupCredentialDB(t)
	tokens := newTestTokenService(t)
	cfg := &config.Config{}
	cfg.Keys.SecureKey = testSecureKey

	if _, err := model.EnsureAdminUser(testSecureKey, "Vb7kQ2mZr9xW"); err != nil {
		t.Fatalf("造账号失败：%v", err)
	}
	configPath := filepath.Join(t.TempDir(), "master.json")
	if err := bootstrapCredentials(cfg, tokens, configPath, ""); err != nil {
		t.Fatalf("引导初始口令失败：%v", err)
	}
	admin, _ := model.FindUser("admin")
	if !auth.VerifyPassword(admin.Password, "Vb7kQ2mZr9xW", testSecureKey) {
		t.Fatal("强口令账号被改动了")
	}
	// 没有需要交付的口令时不应生成引导文件。
	if _, err := os.Stat(auth.BootstrapPath(configPath)); !os.IsNotExist(err) {
		t.Fatal("无口令需要交付时不应生成引导文件")
	}
}
