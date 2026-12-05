package routes

import (
	"os"
	"strings"

	"xuantong/sdk/util"
)

// RandomPrefix 生成一个不可预测的路由前缀（8 位字母数字，crypto/rand）。
// 前缀与业务语义无关，仅用于隐藏 worker 端点；已在配置中的前缀不会被替换。
func RandomPrefix() string {
	return util.RandomKey(8)
}

// PrefixOf 从 /<prefix>/<id> 形状的完整路由中提取前缀。
// 非法输入（不以 / 开头、缺少任一段、中间为空段）返回空串。
func PrefixOf(path string) string {
	if !strings.HasPrefix(path, "/") {
		return ""
	}
	rest := strings.TrimPrefix(path, "/")
	i := strings.IndexByte(rest, '/')
	if i <= 0 || i == len(rest)-1 {
		return ""
	}
	return rest[:i]
}

// Generate 生成 count 条随机路由（纯函数，不落盘）。
// 返回值为注册用的完整路径，形如 /<prefix>/<uuid>。
func Generate(prefix string, count int) []string {
	list := make([]string, count)
	for i := 0; i < count; i++ {
		list[i] = "/" + prefix + "/" + util.CreateUUID()
	}
	return list
}

// Ensure 生成或复用随机路由表。
//
// 每个 worker 实例各自持有一份路由文件；
// 文件存在则读取复用（重启后后门仍能回连），不存在则生成 count 条并落盘。
// 返回值为注册用的完整路径，形如 /<prefix>/<uuid>。
func Ensure(prefix string, count int, file string) ([]string, error) {
	list := make([]string, count)

	data, err := os.ReadFile(file)
	switch {
	case err == nil:
		i := 0
		for _, v := range strings.Split(string(data), ",") {
			if v == "" {
				continue
			}
			if i >= count {
				break
			}
			list[i] = "/" + prefix + "/" + v
			i++
		}
		if i > 0 {
			return list, nil
		}
		// 文件存在但内容为空，落到生成分支重新生成
	case !os.IsNotExist(err):
		return nil, err
	}

	var sb strings.Builder
	for i := 0; i < count; i++ {
		id := util.CreateUUID()
		list[i] = "/" + prefix + "/" + id
		sb.WriteString(id)
		sb.WriteString(",")
	}
	if err := os.WriteFile(file, []byte(sb.String()), 0600); err != nil {
		return nil, err
	}
	return list, nil
}
