// Command sdkguide 是玄同 Worker SDK 的「AI 可选项目录」入口。
//
// 它读取 ai/catalog.json 这一唯一事实来源，做三件事：
//
//   - 打印项目/功能包菜单（默认），供读取 SDK 的 AI agent 首轮展示给开发者；
//   - 按 id 打印项目/功能包提示词（show / pack）；
//   - 校验菜单与提示词的完整性（-check），并生成 ai/menu.md（-write-menu）。
//
// 设计约束：只用标准库，不引入依赖；不依赖当前目录名，从 cwd 向上找含
// ai/catalog.json + go.mod 的 SDK 根目录。
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	menuSchema     = "xt-sdk-menu/v1"
	catalogRelPath = "ai/catalog.json"
)

// Catalog 是 ai/catalog.json 的结构。
type Catalog struct {
	Schema          string            `json:"schema"`
	ContractVersion string            `json:"contract_version"`
	SDKVersionFile  string            `json:"sdk_version_file"`
	Entry           string            `json:"entry"`
	GeneratedMenu   string            `json:"generated_menu"`
	Intro           string            `json:"intro"`
	FirstStep       FirstStep         `json:"first_step"`
	Projects        []Project         `json:"projects"`
	Packs           []Pack            `json:"packs"`
	Documents       map[string]string `json:"documents"`
	Checks          []string          `json:"checks"`
}

// FirstStep 是「先列菜单再开发」的强制规则。
type FirstStep struct {
	Summary      string   `json:"summary"`
	Rules        []string `json:"rules"`
	Question     string   `json:"question"`
	NextCommands []string `json:"next_commands"`
}

// Project 是一个可开发的项目（节点、beacon、插件、链路或安装包）。
type Project struct {
	ID              string        `json:"id"`
	Title           string        `json:"title"`
	Group           string        `json:"group"`
	OneLiner        string        `json:"one_liner"`
	Deliverable     string        `json:"deliverable"`
	Kind            string        `json:"kind"`
	Spec            string        `json:"spec"`
	Service         string        `json:"service"`
	Methods         *MethodCounts `json:"methods"`
	MinLevel        string        `json:"min_level"`
	Acceptance      string        `json:"acceptance"`
	Prompt          string        `json:"prompt"`
	Packs           []string      `json:"packs"`
	RelatedProjects []string      `json:"related_projects"`
	RequiredDocs    []string      `json:"required_docs"`
	Examples        []string      `json:"examples"`
	Checks          []string      `json:"checks"`
	RPCMethods      []string      `json:"rpc_methods"`
	Features        []string      `json:"features"`
}

// MethodCounts 是某个固定服务的方法数（与 rpc-manifest.json 校验）。
type MethodCounts struct {
	Required int `json:"required"`
	Optional int `json:"optional"`
}

// Pack 是一个可附加的功能包。
type Pack struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	OneLiner   string   `json:"one_liner"`
	Audience   string   `json:"audience"`
	AppliesTo  []string `json:"applies_to"`
	Required   bool     `json:"required"`
	Prompt     string   `json:"prompt"`
	Specs      []string `json:"specs"`
	SDKSymbols []string `json:"sdk_symbols"`
	RPCMethods []string `json:"rpc_methods"`
	Features   []string `json:"features"`
	MasterGate string   `json:"master_gate"`
	Checks     []string `json:"checks"`
}

// Manifest 是 spec/rpc-manifest.json 中本工具关心的字段。
type Manifest struct {
	Schema          string          `json:"schema"`
	ContractVersion string          `json:"contract_version"`
	Services        []ManifestEntry `json:"services"`
}

// ManifestEntry 是一套 RPC 服务。
type ManifestEntry struct {
	Name    string           `json:"name"`
	Kind    string           `json:"kind"`
	Spec    string           `json:"spec"`
	Methods []ManifestMethod `json:"methods"`
}

// ManifestMethod 是服务中的单个方法。
type ManifestMethod struct {
	Name     string `json:"name"`
	Optional bool   `json:"optional"`
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "sdkguide:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("sdkguide", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	rootFlag := fs.String("root", "", "SDK 根目录（缺省从当前目录向上自动查找）")
	asJSON := fs.Bool("json", false, "输出 ai/catalog.json 原文")
	check := fs.Bool("check", false, "校验目录、提示词、方法覆盖与 menu 一致性")
	writeMenu := fs.Bool("write-menu", false, "重新生成 ai/menu.md")
	menuMD := fs.Bool("menu-md", false, "以 Markdown 输出菜单（供生成 ai/menu.md）")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, `用法:
  sdkguide                     打印项目/功能包菜单
  sdkguide show <项目-id>       打印项目提示词
  sdkguide pack <功能包-id>     打印功能包提示词
  sdkguide -json               输出 catalog JSON
  sdkguide -check              校验（含 menu 是否最新）
  sdkguide -write-menu         生成 ai/menu.md
  sdkguide -menu-md            以 Markdown 打印菜单

通用参数:
  -root <dir>                  指定 SDK 根目录`)
	}
	if err := fs.Parse(args); err != nil {
		return err
	}

	root, err := resolveRoot(*rootFlag)
	if err != nil {
		return err
	}
	cat, err := loadCatalog(root)
	if err != nil {
		return err
	}
	manifest, err := loadManifest(root)
	if err != nil {
		return err
	}
	version := readTrimmed(filepath.Join(root, "VERSION"))

	switch {
	case *asJSON:
		raw, err := os.ReadFile(filepath.Join(root, catalogRelPath))
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(raw)
		if err == nil && len(raw) > 0 && raw[len(raw)-1] != '\n' {
			fmt.Println()
		}
		return err
	case *writeMenu:
		menu := renderMarkdown(cat, version)
		if err := os.WriteFile(filepath.Join(root, cat.GeneratedMenu), []byte(menu), 0o644); err != nil {
			return err
		}
		fmt.Printf("已生成 %s\n", cat.GeneratedMenu)
		return nil
	case *menuMD:
		fmt.Print(renderMarkdown(cat, version))
		return nil
	case *check:
		problems := checkAll(root, cat, manifest, version)
		if len(problems) > 0 {
			for _, p := range problems {
				fmt.Fprintln(os.Stderr, "✗", p)
			}
			return fmt.Errorf("校验失败：%d 项问题", len(problems))
		}
		fmt.Printf("✓ 菜单校验通过：%d 个项目、%d 个功能包、%d 个可选 RPC、%d 个行为特征，ai/menu.md 已是最新\n",
			len(cat.Projects), len(cat.Packs), countOptional(manifest), countFeatures(root))
		return nil
	}

	rest := fs.Args()
	switch len(rest) {
	case 0:
		printTerminalMenu(cat, version, countOptional(manifest))
		return nil
	case 2:
		switch rest[0] {
		case "show":
			return printPrompt(root, cat, rest[1], false)
		case "pack":
			return printPrompt(root, cat, rest[1], true)
		}
	}
	fs.Usage()
	return fmt.Errorf("未知参数：%s", strings.Join(rest, " "))
}

// resolveRoot 从 start（缺省 cwd）向上查找 SDK 根目录。
func resolveRoot(start string) (string, error) {
	if start == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		start = cwd
	}
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if fileExists(filepath.Join(dir, catalogRelPath)) && fileExists(filepath.Join(dir, "go.mod")) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("找不到 SDK 根目录（向上没有同时含 %s 与 go.mod 的目录）；可用 -root 指定", catalogRelPath)
		}
		dir = parent
	}
}

func loadCatalog(root string) (*Catalog, error) {
	raw, err := os.ReadFile(filepath.Join(root, catalogRelPath))
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败：%w", catalogRelPath, err)
	}
	var cat Catalog
	if err := json.Unmarshal(raw, &cat); err != nil {
		return nil, fmt.Errorf("解析 %s 失败：%w", catalogRelPath, err)
	}
	return &cat, nil
}

func loadManifest(root string) (*Manifest, error) {
	raw, err := os.ReadFile(filepath.Join(root, "spec", "rpc-manifest.json"))
	if err != nil {
		return nil, fmt.Errorf("读取 spec/rpc-manifest.json 失败：%w", err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("解析 spec/rpc-manifest.json 失败：%w", err)
	}
	return &m, nil
}

func printTerminalMenu(cat *Catalog, version string, optionalRPC int) {
	var b strings.Builder
	fmt.Fprintf(&b, "玄同 Worker SDK %s · 契约 %s\n", version, cat.ContractVersion)
	fmt.Fprintf(&b, "AI 使用规则：%s\n\n", cat.FirstStep.Summary)

	b.WriteString("== 项目（选一个；跨项目工作拆成多个阶段） ==\n")
	for _, p := range cat.Projects {
		fmt.Fprintf(&b, "[%s] %s\n", p.ID, p.Title)
		fmt.Fprintf(&b, "    用途：%s\n", p.OneLiner)
		fmt.Fprintf(&b, "    交付：%s\n", p.Deliverable)
		if p.MinLevel != "" {
			fmt.Fprintf(&b, "    最低合规：%s\n", p.MinLevel)
		} else if p.Acceptance != "" {
			fmt.Fprintf(&b, "    验收：%s\n", p.Acceptance)
		}
		fmt.Fprintf(&b, "    提示词：%s\n", p.Prompt)
		if len(p.Packs) > 0 {
			fmt.Fprintf(&b, "    可选功能包：%s\n", strings.Join(p.Packs, ", "))
		}
		b.WriteString("\n")
	}

	b.WriteString("== 功能包（选定项目后按需附加，可多选） ==\n")
	for _, pk := range cat.Packs {
		tag := ""
		if pk.Required {
			tag = "（必选）"
		}
		fmt.Fprintf(&b, "[%s] %s%s\n", pk.ID, pk.Title, tag)
		fmt.Fprintf(&b, "    用途：%s\n", pk.OneLiner)
		fmt.Fprintf(&b, "    适用：%s\n", strings.Join(pk.AppliesTo, ", "))
		fmt.Fprintf(&b, "    提示词：%s\n", pk.Prompt)
		if pk.MasterGate != "" {
			fmt.Fprintf(&b, "    master 侧效果：%s\n", pk.MasterGate)
		}
		b.WriteString("\n")
	}

	b.WriteString("下一步：\n")
	b.WriteString("  go run ./cmd/sdkguide show <项目-id>        # 打印项目提示词\n")
	b.WriteString("  go run ./cmd/sdkguide pack <功能包-id>      # 打印功能包提示词\n")
	b.WriteString("  go run ./cmd/sdkguide -json                # 机读目录\n")
	fmt.Fprintf(&b, "\n本 SDK 共 %d 个可选 RPC 方法（由 spec/rpc-manifest.json 派生）。\n", optionalRPC)
	fmt.Print(b.String())
}

func renderMarkdown(cat *Catalog, version string) string {
	var b strings.Builder
	b.WriteString("<!-- 本文件由 `go run ./cmd/sdkguide -write-menu` 从 ai/catalog.json 生成，不要手改。 -->\n\n")
	fmt.Fprintf(&b, "# 玄同 Worker SDK 可选项菜单（%s）\n\n", version)
	fmt.Fprintf(&b, "契约版本：`%s`。%s\n\n", cat.ContractVersion, cat.Intro)
	b.WriteString("> 本文件位于 `ai/` 下；文中出现的路径（如 `ai/prompts/...`、`spec/...`）均相对 **SDK 根目录**。\n\n")
	fmt.Fprintf(&b, "## 0. AI 先做这一步\n\n%s\n\n", cat.FirstStep.Summary)
	for i, rule := range cat.FirstStep.Rules {
		fmt.Fprintf(&b, "%d. %s\n", i+1, rule)
	}
	fmt.Fprintf(&b, "\n> %s\n\n", cat.FirstStep.Question)

	b.WriteString("## 1. 项目（选一个）\n\n")
	b.WriteString("| id | 项目 | 一句话 | 功能包 | 提示词 | 最低合规 |\n")
	b.WriteString("|---|---|---|---|---|---|\n")
	for _, p := range cat.Projects {
		level := p.MinLevel
		if level == "" {
			level = "验收清单"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s | `%s` | %s |\n",
			p.ID, p.Title, escapeCell(p.OneLiner), packList(p.Packs), p.Prompt, level)
	}

	b.WriteString("\n## 2. 功能包（按需附加，可多选）\n\n")
	b.WriteString("| id | 功能包 | 适用项目 | 一句话 | 提示词 |\n")
	b.WriteString("|---|---|---|---|---|\n")
	for _, pk := range cat.Packs {
		title := pk.Title
		if pk.Required {
			title += "（必选）"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s | `%s` |\n",
			pk.ID, title, strings.Join(pk.AppliesTo, ", "), escapeCell(pk.OneLiner), pk.Prompt)
	}

	b.WriteString("\n## 3. 项目明细\n\n")
	for _, p := range cat.Projects {
		fmt.Fprintf(&b, "### %s（`%s`）\n\n", p.Title, p.ID)
		fmt.Fprintf(&b, "- **一句话**：%s\n", p.OneLiner)
		fmt.Fprintf(&b, "- **交付物**：%s\n", p.Deliverable)
		if p.Kind != "" {
			fmt.Fprintf(&b, "- **类别 / 规范标识**：`%s` / `%s`\n", p.Kind, p.Spec)
		}
		if p.Service != "" {
			fmt.Fprintf(&b, "- **RPC 服务**：%s\n", p.Service)
		}
		if p.Methods != nil {
			fmt.Fprintf(&b, "- **方法数**：必需 %d、可选 %d（以 `spec/rpc-manifest.json` 为准）\n", p.Methods.Required, p.Methods.Optional)
		}
		if p.MinLevel != "" {
			fmt.Fprintf(&b, "- **最低合规**：%s\n", p.MinLevel)
		}
		if p.Acceptance != "" {
			fmt.Fprintf(&b, "- **验收**：%s\n", p.Acceptance)
		}
		fmt.Fprintf(&b, "- **提示词**：`%s`\n", p.Prompt)
		if len(p.Packs) > 0 {
			fmt.Fprintf(&b, "- **可用功能包**：%s\n", packList(p.Packs))
		}
		if len(p.RelatedProjects) > 0 {
			fmt.Fprintf(&b, "- **关联项目**：%s\n", strings.Join(p.RelatedProjects, ", "))
		}
		if len(p.RequiredDocs) > 0 {
			fmt.Fprintf(&b, "- **必读**：%s\n", p.RequiredDocs)
		}
		if len(p.Examples) > 0 {
			fmt.Fprintf(&b, "- **参考示例**：%s\n", strings.Join(p.Examples, ", "))
		}
		if len(p.Checks) > 0 {
			fmt.Fprintf(&b, "- **验收命令**：%s\n", strings.Join(p.Checks, "；"))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 4. 功能包明细\n\n")
	for _, pk := range cat.Packs {
		fmt.Fprintf(&b, "### %s（`%s`）\n\n", pk.Title, pk.ID)
		fmt.Fprintf(&b, "- **一句话**：%s\n", pk.OneLiner)
		fmt.Fprintf(&b, "- **适用项目**：%s\n", strings.Join(pk.AppliesTo, ", "))
		fmt.Fprintf(&b, "- **面向**：%s\n", pk.Audience)
		fmt.Fprintf(&b, "- **提示词**：`%s`\n", pk.Prompt)
		if len(pk.RPCMethods) > 0 {
			fmt.Fprintf(&b, "- **新增 RPC**：%s\n", strings.Join(pk.RPCMethods, ", "))
		}
		if len(pk.Features) > 0 {
			fmt.Fprintf(&b, "- **行为特征**：%s\n", strings.Join(pk.Features, ", "))
		}
		if len(pk.Specs) > 0 {
			fmt.Fprintf(&b, "- **规范**：%s\n", strings.Join(pk.Specs, ", "))
		}
		if pk.MasterGate != "" {
			fmt.Fprintf(&b, "- **master 侧效果**：%s\n", pk.MasterGate)
		}
		b.WriteString("\n")
	}

	b.WriteString("## 5. 文档与工具\n\n")
	keys := make([]string, 0, len(cat.Documents))
	for k := range cat.Documents {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "- `%s`：%s\n", k, cat.Documents[k])
	}
	b.WriteString("\n## 6. 维护校验\n\n")
	for _, c := range cat.Checks {
		fmt.Fprintf(&b, "- `%s`\n", c)
	}
	return b.String()
}

func printPrompt(root string, cat *Catalog, id string, wantPack bool) error {
	var prompt, title, kind string
	if wantPack {
		for _, pk := range cat.Packs {
			if pk.ID == id {
				prompt, title, kind = pk.Prompt, pk.Title, "功能包"
				break
			}
		}
		if prompt == "" {
			return fmt.Errorf("未知功能包 %q；可用：%s", id, strings.Join(allIDs(cat, true), ", "))
		}
	} else {
		for _, p := range cat.Projects {
			if p.ID == id {
				prompt, title, kind = p.Prompt, p.Title, "项目"
				break
			}
		}
		if prompt == "" {
			return fmt.Errorf("未知项目 %q；可用：%s", id, strings.Join(allIDs(cat, false), ", "))
		}
	}
	raw, err := os.ReadFile(filepath.Join(root, prompt))
	if err != nil {
		return fmt.Errorf("读取提示词失败：%w", err)
	}
	fmt.Printf("== %s：%s ==\n", kind, title)
	fmt.Printf("提示词文件：%s\n\n", prompt)
	fmt.Print(string(raw))
	return nil
}

func allIDs(cat *Catalog, packs bool) []string {
	var out []string
	if packs {
		for _, p := range cat.Packs {
			out = append(out, p.ID)
		}
		return out
	}
	for _, p := range cat.Projects {
		out = append(out, p.ID)
	}
	return out
}

// checkAll 返回全部问题；空表示通过。
func checkAll(root string, cat *Catalog, manifest *Manifest, version string) []string {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	if cat.Schema != menuSchema {
		add("catalog.schema=%q，期望 %q", cat.Schema, menuSchema)
	}
	if cat.ContractVersion != manifest.ContractVersion {
		add("catalog 契约版本 %q 与 rpc-manifest 的 %q 不一致", cat.ContractVersion, manifest.ContractVersion)
	}
	if cat.Entry == "" || !fileExists(filepath.Join(root, cat.Entry)) {
		add("catalog.entry 缺失或文件不存在：%q", cat.Entry)
	}
	if version == "" {
		add("VERSION 文件为空")
	}
	if cat.GeneratedMenu == "" {
		add("catalog.generated_menu 为空")
	}

	projectIDs := map[string]bool{}
	packIDs := map[string]bool{}
	idRe := regexp.MustCompile(`^[a-z][a-z0-9-]{1,40}$`)

	for _, p := range cat.Projects {
		if !idRe.MatchString(p.ID) {
			add("项目 id 非法：%q", p.ID)
		}
		if projectIDs[p.ID] {
			add("项目 id 重复：%q", p.ID)
		}
		projectIDs[p.ID] = true
		for _, path := range append(append([]string{}, p.RequiredDocs...), p.Examples...) {
			if path != "" && !fileExists(filepath.Join(root, path)) {
				add("项目 %s 引用的路径不存在：%s", p.ID, path)
			}
		}
		if p.Prompt != "ai/prompts/"+p.ID+".md" {
			add("项目 %s 的 prompt 应为 ai/prompts/%s.md，实际 %q", p.ID, p.ID, p.Prompt)
		}
		if !fileExists(filepath.Join(root, p.Prompt)) {
			add("项目 %s 缺少提示词文件：%s", p.ID, p.Prompt)
		} else {
			if err := checkFrontMatter(filepath.Join(root, p.Prompt), p.ID, "project"); err != nil {
				add("项目 %s 提示词头校验失败：%v", p.ID, err)
			}
		}
		if p.Methods != nil {
			if err := checkMethodCounts(manifest, p.Kind, p.Methods); err != nil {
				add("项目 %s 方法数不符：%v", p.ID, err)
			}
		}
	}

	for _, pk := range cat.Packs {
		if !idRe.MatchString(pk.ID) {
			add("功能包 id 非法：%q", pk.ID)
		}
		if packIDs[pk.ID] {
			add("功能包 id 重复：%q", pk.ID)
		}
		packIDs[pk.ID] = true
		for _, path := range pk.Specs {
			if path != "" && !fileExists(filepath.Join(root, path)) {
				add("功能包 %s 引用的规范不存在：%s", pk.ID, path)
			}
		}
		if pk.Prompt != "ai/packs/"+pk.ID+".md" {
			add("功能包 %s 的 prompt 应为 ai/packs/%s.md，实际 %q", pk.ID, pk.ID, pk.Prompt)
		}
		if !fileExists(filepath.Join(root, pk.Prompt)) {
			add("功能包 %s 缺少提示词文件：%s", pk.ID, pk.Prompt)
		} else {
			if err := checkFrontMatter(filepath.Join(root, pk.Prompt), pk.ID, "pack"); err != nil {
				add("功能包 %s 提示词头校验失败：%v", pk.ID, err)
			}
		}
		for _, project := range pk.AppliesTo {
			if !projectIDs[project] {
				add("功能包 %s 的 applies_to 引用了未知项目：%q", pk.ID, project)
			}
		}
	}

	for _, p := range cat.Projects {
		for _, pack := range p.Packs {
			if !packIDs[pack] {
				add("项目 %s 引用了未知功能包：%q", p.ID, pack)
			}
		}
		for _, related := range p.RelatedProjects {
			if !projectIDs[related] {
				add("项目 %s 的 related_projects 引用了未知项目：%q", p.ID, related)
			}
		}
	}

	// 可选 RPC 覆盖：rpc-manifest 里每个 optional 方法都必须能在目录里找到归属。
	allMethods := map[string]bool{}
	for _, svc := range manifest.Services {
		for _, m := range svc.Methods {
			allMethods[m.Name] = true
		}
	}
	covered := map[string]bool{}
	for _, p := range cat.Projects {
		for _, m := range p.RPCMethods {
			if !allMethods[m] {
				add("项目 %s 声明了 rpc-manifest 中不存在的方法：%q", p.ID, m)
			}
			covered[m] = true
		}
	}
	for _, pk := range cat.Packs {
		for _, m := range pk.RPCMethods {
			if !allMethods[m] {
				add("功能包 %s 声明了 rpc-manifest 中不存在的方法：%q", pk.ID, m)
			}
			covered[m] = true
		}
	}
	for _, svc := range manifest.Services {
		for _, m := range svc.Methods {
			if m.Optional && !covered[m.Name] {
				add("可选方法 %s（%s）没有任何项目/功能包覆盖，菜单不完整", m.Name, svc.Kind)
			}
		}
	}

	// 行为特征覆盖：workersdk 里声明的每个 Feature 常量都必须在目录里出现。
	features, err := scanFeatureConstants(filepath.Join(root, "workersdk"))
	if err != nil {
		add("扫描 workersdk 的 Feature 常量失败：%v", err)
	} else {
		mentioned := map[string]bool{}
		for _, p := range cat.Projects {
			for _, f := range p.Features {
				mentioned[f] = true
			}
		}
		for _, pk := range cat.Packs {
			for _, f := range pk.Features {
				mentioned[f] = true
			}
		}
		for _, f := range features {
			if !mentioned[f] {
				add("行为特征 %s 没有任何项目/功能包覆盖，菜单不完整", f)
			}
		}
	}

	// AGENTS.md 必须保留「先列菜单」的强制入口。
	agents, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
	if err != nil {
		add("读取 AGENTS.md 失败：%v", err)
	} else {
		content := string(agents)
		for _, marker := range []string{"go run ./cmd/sdkguide", "先", "ai/menu.md", "ai/prompts/", "功能包"} {
			if !strings.Contains(content, marker) {
				add("AGENTS.md 缺少 AI 入口标记：%q", marker)
			}
		}
	}

	// 文档索引里的路径必须存在（目录以 / 结尾时按目录校验）。
	for path := range cat.Documents {
		if !fileExists(filepath.Join(root, path)) {
			add("documents 引用的路径不存在：%s", path)
		}
	}

	// menu 必须与生成结果逐字节一致。
	if cat.GeneratedMenu != "" {
		want := renderMarkdown(cat, version)
		got, err := os.ReadFile(filepath.Join(root, cat.GeneratedMenu))
		if err != nil {
			add("读取 %s 失败：%v（运行 -write-menu 生成）", cat.GeneratedMenu, err)
		} else if string(got) != want {
			add("%s 与 catalog 不一致（运行 -write-menu 重新生成）", cat.GeneratedMenu)
		}
	}

	return problems
}

func checkMethodCounts(manifest *Manifest, kind string, want *MethodCounts) error {
	for _, svc := range manifest.Services {
		if svc.Kind != kind {
			continue
		}
		required, optional := 0, 0
		for _, m := range svc.Methods {
			if m.Optional {
				optional++
			} else {
				required++
			}
		}
		if required != want.Required || optional != want.Optional {
			return fmt.Errorf("catalog 写的是必需 %d / 可选 %d，rpc-manifest 是必需 %d / 可选 %d",
				want.Required, want.Optional, required, optional)
		}
		return nil
	}
	return fmt.Errorf("rpc-manifest 中没有 kind=%q 的服务", kind)
}

var (
	frontMatterRe = regexp.MustCompile(`(?s)\A---\s*\n(.*?)\n---\s*\n`)
	featureRe     = regexp.MustCompile(`Feature[A-Za-z0-9_]+\s*=\s*"([a-z0-9_]+)"`)
)

// checkFrontMatter 校验提示词文件头：
//
//	---
//	id: <与目录 id 一致>
//	type: project | pack
//	title: <非空>
//	---
func checkFrontMatter(path, wantID, wantType string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	m := frontMatterRe.FindStringSubmatch(string(raw))
	if m == nil {
		return errors.New("缺少 YAML 头（--- id/type/title ---）")
	}
	fields := map[string]string{}
	for _, line := range strings.Split(m[1], "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			return fmt.Errorf("头部行无法解析：%q", line)
		}
		fields[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	if fields["id"] != wantID {
		return fmt.Errorf("头部 id=%q，期望 %q", fields["id"], wantID)
	}
	if fields["type"] != wantType {
		return fmt.Errorf("头部 type=%q，期望 %q", fields["type"], wantType)
	}
	if fields["title"] == "" {
		return errors.New("头部 title 不能为空")
	}
	return nil
}

// scanFeatureConstants 扫描 workersdk 下的 Feature 常量值。
func scanFeatureConstants(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		for _, m := range featureRe.FindAllStringSubmatch(string(raw), -1) {
			if !seen[m[1]] {
				seen[m[1]] = true
				out = append(out, m[1])
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

func countFeatures(root string) int {
	features, err := scanFeatureConstants(filepath.Join(root, "workersdk"))
	if err != nil {
		return 0
	}
	return len(features)
}

func countOptional(manifest *Manifest) int {
	n := 0
	for _, svc := range manifest.Services {
		for _, m := range svc.Methods {
			if m.Optional {
				n++
			}
		}
	}
	return n
}

func packList(ids []string) string { return strings.Join(ids, ", ") }

func escapeCell(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	return strings.ReplaceAll(s, "\n", " ")
}

func readTrimmed(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	if _, err := os.Stat(path); err == nil {
		return true
	}
	return false
}
