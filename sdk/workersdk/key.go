package workersdk

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"xuantong/sdk/util"
)

// KeyFile 是接入密钥的文件名（与配置文件同目录）。
const KeyFile = "key.txt"

// AccessKeyLen 是接入密钥长度（16 位，与既有密钥体系一致）。
const AccessKeyLen = 16

// KeyPath 返回与配置文件同目录的 key.txt 路径。
func KeyPath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), KeyFile)
}

// EnsureAccessKey 确保 key.txt 存在并返回其中的密钥。
// 文件缺失（首启）时生成一个；key 参数为配置里已记录的密钥，
// 与文件内容不一致时以文件为准（文件是唯一事实来源）。
// worker 每次启动都会在 gRPC 监听就绪后把该密钥输出到终端，
// 供操作员在 master 前端添加节点；重启之间保持不变。
// created 为 true 表示本次新生成了接入密钥。
func EnsureAccessKey(keyPath, key string) (accessKey string, created bool, err error) {
	if data, err := os.ReadFile(keyPath); err == nil {
		if v := strings.TrimSpace(string(data)); v != "" {
			// 既有 key.txt 可能因为复制/继承而是 0644；启动时顺手收紧。
			if err := os.Chmod(keyPath, 0600); err != nil {
				return "", false, fmt.Errorf("收紧接入密钥文件权限失败（%s）：%w", keyPath, err)
			}
			return v, false, nil
		}
	} else if !os.IsNotExist(err) {
		return "", false, err
	}

	if len(key) != AccessKeyLen {
		key = util.RandomKey(AccessKeyLen)
	}
	if err := os.WriteFile(keyPath, []byte(key+"\n"), 0600); err != nil {
		return "", false, err
	}
	if err := os.Chmod(keyPath, 0600); err != nil {
		return "", false, fmt.Errorf("收紧接入密钥文件权限失败（%s）：%w", keyPath, err)
	}
	return key, true, nil
}

// RegenAccessKey 重新生成接入密钥并覆写 key.txt。
// 旋转后旧密钥立即失效：需重启本 worker（写回配置），并在 master 前端
// 用新密钥重新添加该节点（台账按 kind+name 原地更新）。
func RegenAccessKey(keyPath string) (string, error) {
	key := util.RandomKey(AccessKeyLen)
	if err := os.WriteFile(keyPath, []byte(key+"\n"), 0600); err != nil {
		return "", err
	}
	return key, nil
}
