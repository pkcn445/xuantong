// 控制台初始口令的创建与轮换。
//
// 背景：控制台的管理员账号历史上以公开口令（admin / 12306.com）创建，
// 这份口令写在 CLAUDE.md、README 与 build/README 里，任何拿到文档的人
// 都能登录并接管整个平台。这里把初始口令改成随机生成的一次性口令，
// 经引导文件交付；存量库里还留着公开口令的账号在启动时一并轮换。
package master

import (
	"fmt"
	"log"
	"strings"

	"xuantong/pkg/auth"
	"xuantong/pkg/config"
	"xuantong/pkg/model"
)

// bootstrapCredentials 处理控制台初始口令：管理员账号不存在时创建，
// 存量账号仍用公开默认口令时轮换。
//
// override 是运维显式指定的管理员口令（命令行参数或环境变量），为空时
// 自动生成随机口令。口令明文只写进引导文件，不进日志、不进审计。
func bootstrapCredentials(cfg *config.Config, tokens *auth.TokenService,
	configPath, override string) error {
	secureKey := cfg.Keys.SecureKey
	bootstrapPath := auth.BootstrapPath(configPath)

	admin, err := model.FindUser("admin")
	if err != nil {
		return fmt.Errorf("查询管理员账号失败：%w", err)
	}

	var entries []auth.BootstrapEntry
	if admin == nil {
		password := strings.TrimSpace(override)
		if password == "" {
			password = auth.GeneratePassword(auth.GeneratedPasswordLength)
		} else if err := auth.ValidatePassword(password, "admin"); err != nil {
			return fmt.Errorf("指定的管理员口令不合规：%w", err)
		}
		if _, err := model.EnsureAdminUser(secureKey, password); err != nil {
			return fmt.Errorf("创建管理员账号失败：%w", err)
		}
		entries = append(entries, auth.BootstrapEntry{Username: "admin", Password: password})
		log.Printf("已创建管理员账号 admin，初始口令写入引导文件：%s", bootstrapPath)
		model.SystemLog("创建管理员账号", "初始口令随机生成，见引导文件 "+bootstrapPath)
	}

	// 存量账号处理：两件事，按顺序做。
	//
	// 一、公开默认口令轮换：默认口令等于凭据已泄露，升级即自愈。
	//    只有旧格式（可逆 AES 密文）解得出明文，新格式（bcrypt）不可逆；
	//    但新格式账号本来就经过口令强度校验，不可能是公开默认口令，
	//    因此覆盖面没有缺口。
	//
	// 二、存量口令哈希升级：旧格式口令可逆，拿到 master.db 与 secure_key
	//    就能解出全部明文口令。升级时把旧格式一次性改写成 bcrypt 哈希，
	//    用户口令本身不变（不需要改密、也不进引导文件）。
	users, err := model.ListUsers()
	if err != nil {
		return fmt.Errorf("查询用户账号失败：%w", err)
	}
	for i := range users {
		user := users[i]
		if !auth.IsLegacyPassword(user.Password) {
			// 已是 bcrypt 哈希：无需轮换，也无法解密比对。
			continue
		}
		plain := model.PlainPassword(&user, secureKey)
		if plain == "" {
			// 密文解不开（secure_key 不匹配）：保持原样，不动这条记录。
			continue
		}
		if auth.IsPublicDefaultPassword(plain) {
			password := auth.GeneratePassword(auth.GeneratedPasswordLength)
			hashed, hashErr := auth.HashPassword(password)
			if hashErr != nil {
				return fmt.Errorf("轮换账号 %s 的口令失败：%w", user.Username, hashErr)
			}
			if err := model.UpdatePassword(user.Username, hashed); err != nil {
				return fmt.Errorf("轮换账号 %s 的口令失败：%w", user.Username, err)
			}
			if tokens != nil {
				// 旧口令已失效，挂在它上面的会话必须一起作废。
				_ = tokens.Delete(user.Username)
			}
			entries = append(entries, auth.BootstrapEntry{Username: user.Username, Password: password})
			log.Printf("账号 %s 仍在使用公开默认口令，已轮换为随机口令", user.Username)
			model.SystemLog("轮换公开默认口令",
				"账号 "+user.Username+" 仍在使用公开默认口令，已轮换为随机口令，新口令见引导文件 "+bootstrapPath)
			continue
		}
		// 非默认口令：原地升级为 bcrypt 哈希，口令本身不变。
		hashed, hashErr := auth.HashPassword(plain)
		if hashErr != nil {
			return fmt.Errorf("升级账号 %s 的口令哈希失败：%w", user.Username, hashErr)
		}
		if err := model.UpdatePassword(user.Username, hashed); err != nil {
			return fmt.Errorf("升级账号 %s 的口令哈希失败：%w", user.Username, err)
		}
		log.Printf("账号 %s 的口令已从可逆密文升级为单向哈希", user.Username)
		model.SystemLog("升级口令存储格式",
			"账号 "+user.Username+" 的口令已从可逆密文升级为单向哈希（口令不变）")
	}

	if len(entries) == 0 {
		return nil
	}
	if err := auth.WriteBootstrapEntries(bootstrapPath, entries); err != nil {
		return fmt.Errorf("写初始口令引导文件失败：%w", err)
	}
	log.Printf("初始口令引导文件（仅授权用户可读）：%s", bootstrapPath)
	return nil
}
