package pluginsdk

import (
	"fmt"
	"strings"
)

// Validate 是作者侧的严格校验：插件包出库前必须通过。
//
// 平台侧不调用本方法。平台的接受口径保持宽松——未知文件类型仍按普通插件受理、
// 插件名仍可不填——严格校验只发生在作者打包时，让不合规的包在出库前就暴露，
// 而不是等到上传到文件节点后被拒。
func (c *Config) Validate() error {
	if strings.TrimSpace(c.Pluginname) == "" {
		return fmt.Errorf("插件名不能为空")
	}
	if strings.TrimSpace(c.Category) == "" {
		return fmt.Errorf("插件分类不能为空：请在 config.json 声明 category（%s）", CategoryListText())
	}
	if NormalizeCategory(c.Category) == "" {
		return fmt.Errorf("不支持的插件分类 %q（仅支持 %s）", c.Category, CategoryListText())
	}
	switch c.Kind() {
	case KindBOF:
		if !strings.EqualFold(c.Executor, FileTypeBOF) {
			return fmt.Errorf("BOF 插件的 executor 必须为 %s", FileTypeBOF)
		}
		if _, err := c.Manifest(); err != nil {
			return fmt.Errorf("BOF 清单非法: %w", err)
		}
	case KindPE:
		if !strings.EqualFold(c.Executor, FileTypePE) {
			return fmt.Errorf("PE 插件的 executor 必须为 %s", FileTypePE)
		}
		// Manifest 的 Normalize 同样强制 arch=x64、校验入口名与参数表。
		if _, err := c.Manifest(); err != nil {
			return fmt.Errorf("PE 清单非法: %w", err)
		}
	case KindELF:
		switch c.Executor {
		case "", "sh", "bash":
		default:
			return fmt.Errorf("ELF 插件的执行方式 %q 不受支持（仅支持空、sh、bash）", c.Executor)
		}
		if c.Arch != "" && NormalizeArch(c.Arch) == "" {
			return fmt.Errorf("不支持的插件架构声明：%s", c.Arch)
		}
	default:
		if c.Filetype != FileTypeEXE {
			return fmt.Errorf("不支持的插件文件类型 %q（仅支持 %s、%s、%s、%s）",
				c.Filetype, FileTypeBOF, FileTypeELF, FileTypePE, FileTypeEXE)
		}
	}
	return nil
}
