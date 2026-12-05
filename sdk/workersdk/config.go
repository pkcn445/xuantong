// Package workersdk 是 worker 进程的公共 SDK：本地配置、接入密钥、
// gRPC 服务端装配。
//
// worker 按 RPC 通讯协议规范分类（见 docs/rpc-spec.md）：http_bind_worker 实现
// ListenerWorkerService，pty_worker 实现 PtyWorkerService，fileworker 实现
// FileWorkerService，nc_worker 实现 NcWorkerService。每个 worker 自持
// 配置（SDK 入口缺省 `<kind>_sdk.json`；安装包通过 `-c/--config` 指向
// `config.json`）与接入密钥（key.txt），启动时不发起注册，
// 由操作员在 master 前端按 IP、端口与 16 位接入密钥添加节点，
// 之后由 master 按需拨号调用，平时不保持连接。
//
// 官方内置 worker（cmd/http_bind_worker、cmd/fileworker）与本 SDK 同仓演进；
// 第三方 worker 按规范实现对应 gRPC 服务即可接入 master。
package workersdk

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// LoadConfig 读取 worker 本地配置（JSON）：
//   - 文件存在 → 解析进 cfg；
//   - 不存在 → 留空，由 applyDefaults 生成一份（created=true）。
//
// 随后调用 applyDefaults 补齐缺省项并校验，最后把结果回写文件（0600：含密钥）。
func LoadConfig(path string, cfg any, applyDefaults func() error) (created bool, err error) {
	return LoadConfigWithSets(path, cfg, applyDefaults, nil)
}

// LoadConfigWithSets 在 LoadConfig 的基础上应用 --set 覆盖。
//
// 覆盖在写盘之前完成：覆盖值非法时直接返回错误，配置文件保持原样
// （目标文件还不存在时也不会留下半成品）。
func LoadConfigWithSets(path string, cfg any, applyDefaults func() error, sets []string) (created bool, err error) {
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, cfg); err != nil {
			return false, fmt.Errorf("worker 配置解析失败（%s）：%w", path, err)
		}
	case os.IsNotExist(err):
		created = true
	default:
		return false, err
	}
	if err := applyDefaults(); err != nil {
		return false, err
	}
	if err := ApplySets(cfg, sets); err != nil {
		return false, err
	}
	return created, SaveConfig(path, cfg)
}

// SaveConfig 把配置写回磁盘（0600：含密钥）。
func SaveConfig(path string, cfg any) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
		return err
	}
	// os.WriteFile 只在创建时应用权限位；既有文件可能是 0644（例如手工
	// 复制模板、从旧部署继承），这里显式收紧。Windows 上 os.Chmod 只切换
	// 只读属性，真正的访问控制由 ACL 承担。
	if err := os.Chmod(path, 0600); err != nil {
		return fmt.Errorf("收紧配置文件权限失败（%s）：%w", path, err)
	}
	return nil
}

// ConfigDir 返回配置文件所在目录（key.txt 与它同目录）。
func ConfigDir(configPath string) string {
	return filepath.Dir(configPath)
}
