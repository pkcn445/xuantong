// Command bofcheck 对 BOF（Windows x64 COFF 对象）做加载前的黑盒检查。
//
// 它只读取 COFF 字节，不需要 Windows 目标机，也不执行 BOF：
//
//   - 校验 COFF 头（x64、大小上限）与入口符号是否存在、是否已定义；
//   - 校验未定义的 Beacon API / 加载器符号是否在 SDK 的名单里
//     （旧后门或拼错的符号会在加载期失败，这里提前报出来）；
//   - 在能静态判定时，校验 BeaconRegisterCallback /
//     BeaconUnregisterCallback 使用的输出回调类型是否在头文件定义的集合里；
//   - 列出运行期依赖的系统导入，提醒表外 DLL 的符号会在加载期失败。
//
// 用法（在 sdk/ 目录）：
//
//	go run ./cmd/bofcheck -src ./examples/plugin-bof/hostinfo/dist/stage/hostinfo
//	go run ./cmd/bofcheck -file main.o -entry go -json
//
// 退出码：0=通过，1=发现问题，2=用法/读取/解析错误。
package main

import (
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"xuantong/sdk/bof"
	"xuantong/sdk/pluginsdk"
)

// 回调类型常量与头文件的 CALLBACK_* 定义、pluginsdk 的 Callback* 常量
// 同值。这里单独列出是为了让报告直接打印名字；主仓的
// beacon_api_header_test 会校验三处一致。
var callbackTypeNames = map[int32]string{
	pluginsdk.CallbackOutput:     "CALLBACK_OUTPUT",
	pluginsdk.CallbackError:      "CALLBACK_ERROR",
	pluginsdk.CallbackOutputOEM:  "CALLBACK_OUTPUT_OEM",
	pluginsdk.CallbackOutputUTF8: "CALLBACK_OUTPUT_UTF8",
	pluginsdk.CallbackScreenshot: "CALLBACK_SCREENSHOT",
	pluginsdk.CallbackKeystrokes: "CALLBACK_KEYSTROKES",
}

type issueLevel string

const (
	levelError issueLevel = "error"
	levelWarn  issueLevel = "warn"
	levelInfo  issueLevel = "info"
)

type issue struct {
	Level   issueLevel `json:"level"`
	Code    string     `json:"code"`
	Message string     `json:"message"`
}

type callbackUse struct {
	Function string `json:"function"`
	Section  string `json:"section"`
	Offset   uint32 `json:"offset"`
	Type     int32  `json:"type"`
	Known    bool   `json:"type_known"`
	Resolved bool   `json:"type_resolved"`
}

type report struct {
	OK               bool          `json:"ok"`
	File             string        `json:"file"`
	Entry            string        `json:"entry"`
	EntryFound       bool          `json:"entry_found"`
	BeaconImports    []string      `json:"beacon_imports"`
	QualifiedImports []string      `json:"qualified_imports"`
	SystemImports    []string      `json:"system_imports"`
	LoaderSymbols    []string      `json:"loader_symbols"`
	Callbacks        []callbackUse `json:"callbacks"`
	Issues           []issue       `json:"issues"`
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("bofcheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { usage(stderr) }
	var (
		file         = fs.String("file", "", "COFF 对象路径")
		src          = fs.String("src", "", "插件目录（内含 config.json 与已编译载荷，通常是 build.sh 的 dist/stage/<name>）")
		entry        = fs.String("entry", "", "入口符号（缺省取 config.json 的 entry，否则 go）")
		asJSON       = fs.Bool("json", false, "输出 JSON 报告")
		allowUnknown = fs.Bool("allow-unknown-callback-type", false, "把未知回调类型降级为警告")
	)
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if (*file == "") == (*src == "") {
		usage(stderr)
		return 2
	}

	path := *file
	entryName := *entry
	if *src != "" {
		raw, err := os.ReadFile(filepath.Join(*src, pluginsdk.ConfigFileName))
		if err != nil {
			fmt.Fprintln(stderr, "错误：读取插件配置失败:", err)
			return 2
		}
		cfg, err := pluginsdk.ParseConfig(raw)
		if err != nil {
			fmt.Fprintln(stderr, "错误：解析插件配置失败:", err)
			return 2
		}
		if cfg.Kind() != pluginsdk.KindBOF && cfg.Kind() != pluginsdk.KindPE {
			fmt.Fprintf(stderr, "错误：插件类型是 %s，bofcheck 只检查 BOF 与 PE 插件\n", cfg.Kind())
			return 2
		}
		path, err = pluginsdk.FindPayload(*src, cfg)
		if err != nil {
			fmt.Fprintln(stderr, "错误：定位 BOF 载荷失败:", err)
			fmt.Fprintln(stderr, "提示：先把 BOF 编译成 main.o 放进该目录（示例的 build.sh 会放到 dist/stage/<name>），或改用 -file 直接指定 COFF 对象。")
			return 2
		}
		if entryName == "" {
			entryName = cfg.Entry
		}
	}
	if entryName == "" {
		entryName = pluginsdk.DefaultBOFEntry
	}

	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(stderr, "错误：读取 COFF 对象失败:", err)
		return 2
	}
	rep := analyze(path, data, entryName, *allowUnknown)
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintln(stderr, "错误：输出 JSON 失败:", err)
			return 2
		}
	} else {
		printReport(stdout, rep)
	}
	if !rep.OK {
		return 1
	}
	return 0
}

func usage(w io.Writer) {
	fmt.Fprint(w, `用法：
  bofcheck -file <main.o> [-entry go] [-json]
  bofcheck -src <插件目录> [-entry go] [-json]

检查 BOF 的 COFF 头、入口符号、Beacon API 导入与回调类型。
  -file        直接检查一个 COFF 对象
  -src         读目录里的 config.json 并自动定位载荷（与 pluginbuild 同一套查找；
               目录里要有已编译的 main.o，通常是 build.sh 的 dist/stage/<name>）
  -entry       入口符号；缺省取 config.json 的 entry，否则 go
  -json        输出 JSON 报告
  -allow-unknown-callback-type
               把未定义的回调类型从错误降级为警告
`)
}

func analyze(path string, data []byte, entry string, allowUnknown bool) *report {
	// MZ 头 → bof-pe 形态，走 PE 检查路径。
	if len(data) >= 2 && data[0] == 'M' && data[1] == 'Z' {
		return analyzePE(path, data, entry, allowUnknown)
	}
	rep := &report{File: path, Entry: entry, OK: true}
	f, err := bof.Parse(data)
	if err != nil {
		rep.add(levelError, "parse", fmt.Sprintf("COFF 解析失败：%v", err))
		rep.OK = false
		return rep
	}
	if _, err := f.FindEntry(entry); err != nil {
		rep.add(levelError, "entry", err.Error())
	} else {
		rep.EntryFound = true
	}

	known := pluginsdk.BeaconAPIFunctionSet()
	seenBeacon := map[string]bool{}
	seenQualified := map[string]bool{}
	seenSystem := map[string]bool{}
	seenLoader := map[string]bool{}
	for _, sym := range f.Symbols {
		name, ok := undefinedImport(sym)
		if !ok {
			continue
		}
		switch {
		case isLoaderAPI(name):
			if !known[name] {
				rep.add(levelError, "beacon-api",
					fmt.Sprintf("BOF 引用了加载器不提供的 Beacon API %q；当前 SDK 名单有 %d 个（见 pluginsdk.BeaconAPIFunctions）",
						name, len(known)))
				continue
			}
			if !seenBeacon[name] {
				seenBeacon[name] = true
				rep.BeaconImports = append(rep.BeaconImports, name)
			}
		case loaderBuiltin(name):
			if !seenLoader[name] {
				seenLoader[name] = true
				rep.LoaderSymbols = append(rep.LoaderSymbols, name)
			}
		default:
			// CS 约定的 DLL$ 限定导入按「模块$导出」单独解析，不走 32-DLL 顺序搜索。
			if _, _, qualified := bof.SplitQualified(name); qualified {
				if !seenQualified[name] {
					seenQualified[name] = true
					rep.QualifiedImports = append(rep.QualifiedImports, name)
				}
			} else if !seenSystem[name] {
				seenSystem[name] = true
				rep.SystemImports = append(rep.SystemImports, name)
			}
		}
	}
	sort.Strings(rep.BeaconImports)
	sort.Strings(rep.QualifiedImports)
	sort.Strings(rep.SystemImports)
	sort.Strings(rep.LoaderSymbols)

	rep.Callbacks = findCallbacks(f)
	for _, cb := range rep.Callbacks {
		switch {
		case !cb.Resolved:
			rep.add(levelWarn, "callback-type",
				fmt.Sprintf("%s@%s+0x%x 的回调类型无法静态判定（可能来自寄存器或内存），运行期不做校验",
					cb.Function, cb.Section, cb.Offset))
		case cb.Known:
			// 已知类型，无需提示。
		case allowUnknown:
			rep.add(levelWarn, "callback-type",
				fmt.Sprintf("%s@%s+0x%x 注册了未定义的回调类型 0x%x；加载器会按值拦截，但平台不会渲染该类型",
					cb.Function, cb.Section, cb.Offset, uint32(cb.Type)))
		default:
			rep.add(levelError, "callback-type",
				fmt.Sprintf("%s@%s+0x%x 注册了未定义的回调类型 0x%x；头文件只定义了 CALLBACK_OUTPUT/ERROR/OUTPUT_OEM/OUTPUT_UTF8/SCREENSHOT/KEYSTROKES（确认是自定义类型时加 -allow-unknown-callback-type）",
					cb.Function, cb.Section, cb.Offset, uint32(cb.Type)))
		}
	}

	if len(rep.QualifiedImports) > 0 {
		rep.add(levelInfo, "qualified-imports",
			fmt.Sprintf("%d 个 DLL$ 限定导入按「模块$导出」直接解析（模块名自动补 .dll，优先 GetModuleHandle）；模块或导出拼错会在加载期失败（见 sdk/spec/plugin-development.md §7.2）",
				len(rep.QualifiedImports)))
	}
	if len(rep.SystemImports) > 0 {
		rep.add(levelInfo, "system-imports",
			fmt.Sprintf("%d 个未限定系统导入在运行期按 32 个系统 DLL 的顺序解析（限定写法 DLL$Symbol 优先于顺序搜索）；来自表外 DLL 的符号会加载失败（见 sdk/spec/plugin-development.md §7.2）",
				len(rep.SystemImports)))
	}

	rep.OK = true
	for _, it := range rep.Issues {
		if it.Level == levelError {
			rep.OK = false
		}
	}
	return rep
}

// analyzePE 检查 bof-pe（整 PE 映像）：头校验 + 入口导出、导入表清单、
// Beacon API 注入面（导出占位与 beacon_compatibility 影子导入）。
func analyzePE(path string, data []byte, entry string, allowUnknown bool) *report {
	rep := &report{File: path, Entry: entry, OK: true}
	if err := bof.CheckPEHeader(data, entry); err != nil {
		rep.add(levelError, "pe-header", err.Error())
	} else {
		rep.EntryFound = true
	}
	f, err := bof.ParsePE(data)
	if err != nil {
		rep.OK = false
		return rep
	}

	known := pluginsdk.BeaconAPIFunctionSet()
	seenBeacon := map[string]bool{}
	seenSystem := map[string]bool{}
	for name := range f.ExportFuncs {
		if !isLoaderAPI(name) {
			continue
		}
		if !known[name] {
			if allowUnknown {
				rep.add(levelWarn, "beacon-api",
					fmt.Sprintf("PE 导出了加载器不提供的 %q；该导出不会被覆写，调用会落到占位实现", name))
			} else {
				rep.add(levelError, "beacon-api",
					fmt.Sprintf("PE 导出了加载器不提供的 %q；当前 SDK 名单有 %d 个（见 pluginsdk.BeaconAPIFunctions）", name, len(known)))
			}
			continue
		}
		if !seenBeacon[name] {
			seenBeacon[name] = true
			rep.BeaconImports = append(rep.BeaconImports, name+"（导出占位，加载时覆写）")
		}
	}

	imps, err := f.Imports()
	if err != nil {
		rep.add(levelError, "pe-imports", err.Error())
	} else {
		for _, imp := range imps {
			phantom := isBeaconCompatDLL(imp.DLL)
			for _, fn := range imp.Functions {
				what := imp.DLL + "!" + fn.Name
				if fn.IsOrdinal {
					what = fmt.Sprintf("%s!#%d", imp.DLL, fn.Ordinal)
				}
				if phantom {
					if fn.IsOrdinal {
						rep.add(levelError, "beacon-api", "beacon_compatibility 不支持按序数导入")
						continue
					}
					if !known[fn.Name] {
						rep.add(levelError, "beacon-api",
							fmt.Sprintf("beacon_compatibility 未提供 %q", fn.Name))
						continue
					}
					if !seenBeacon[fn.Name] {
						seenBeacon[fn.Name] = true
						rep.BeaconImports = append(rep.BeaconImports, fn.Name+"（影子导入）")
					}
					continue
				}
				if !seenSystem[what] {
					seenSystem[what] = true
					rep.SystemImports = append(rep.SystemImports, what)
				}
			}
		}
	}
	sort.Strings(rep.BeaconImports)
	sort.Strings(rep.SystemImports)
	if len(rep.SystemImports) > 0 {
		rep.add(levelInfo, "system-imports",
			fmt.Sprintf("%d 个 PE 导入在运行期按导入表解析（GetModuleHandle 优先）；DLL 或导出名拼错、目标机缺失会在加载期失败", len(rep.SystemImports)))
	}

	rep.OK = true
	for _, it := range rep.Issues {
		if it.Level == levelError {
			rep.OK = false
		}
	}
	return rep
}

// isBeaconCompatDLL 与加载器 peloader_windows.go 的同名判定一致。
func isBeaconCompatDLL(dll string) bool {
	name := strings.ToLower(strings.TrimSpace(dll))
	name = strings.TrimSuffix(name, ".dll")
	return name == "beacon_compatibility"
}

func (r *report) add(level issueLevel, code, message string) {
	r.Issues = append(r.Issues, issue{Level: level, Code: code, Message: message})
}

// undefinedImport 返回符号的解析名（去掉 __imp_ 前缀）与它是否需要在加载期
// 由 Resolver 解析。已定义的节符号、ABSOLUTE、COMMON、FILE 与 __ImageBase
// 都不需要。
func undefinedImport(sym *bof.Symbol) (string, bool) {
	if sym == nil || sym.SectionNumber != bof.SymUndefined {
		return "", false
	}
	if sym.StorageClass == bof.SymClassFile {
		return "", false
	}
	if strings.HasPrefix(sym.Name, "__imp_") {
		name := strings.TrimPrefix(sym.Name, "__imp_")
		return name, name != ""
	}
	// 未定义但 Value>0 的是 COMMON，加载器会分配空间。
	if sym.Value > 0 {
		return "", false
	}
	if sym.Name == "__ImageBase" {
		return "", false
	}
	return sym.Name, sym.Name != ""
}

// isLoaderAPI 与加载器 winResolver.isLoaderAPIName 保持一致：这类名字只可能
// 由后门提供，未命中时加载器报「旧版后门需重新编译部署」。
func isLoaderAPI(name string) bool {
	return strings.HasPrefix(name, "Beacon") || name == "toWideChar"
}

// loaderBuiltin 是加载器自己补齐、不属于 Beacon API 名单的符号。
func loaderBuiltin(name string) bool {
	switch name {
	case "__security_cookie", "__security_check_cookie",
		"_fltused", "__fltused", "__ImageBase":
		return true
	}
	return false
}

// findCallbacks 找出所有引用 BeaconRegisterCallback/BeaconUnregisterCallback
// 的调用点，并尽最大努力取出第一个参数（ECX）里的回调类型。
func findCallbacks(f *bof.File) []callbackUse {
	var out []callbackUse
	for _, sec := range f.Sections {
		if !sec.IsLoadable() {
			continue
		}
		for _, rel := range sec.Relocs {
			sym := f.SymbolByIndex(rel.SymbolTableIndex)
			if sym == nil {
				continue
			}
			fn := strings.TrimPrefix(sym.Name, "__imp_")
			if fn != "BeaconRegisterCallback" && fn != "BeaconUnregisterCallback" {
				continue
			}
			base := callbackUse{
				Function: fn,
				Section:  sec.Name,
				Offset:   rel.VirtualAddress,
			}
			sites := callSites(sec.Data, int(rel.VirtualAddress))
			if len(sites) == 0 {
				out = append(out, base)
				continue
			}
			for _, callOff := range sites {
				use := base
				use.Offset = uint32(callOff)
				use.Type, use.Resolved = callbackTypeBefore(sec.Data, callOff)
				if use.Resolved {
					_, use.Known = callbackTypeNames[use.Type]
				}
				out = append(out, use)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Section != out[j].Section {
			return out[i].Section < out[j].Section
		}
		return out[i].Offset < out[j].Offset
	})
	return out
}

// callSites 把 IAT 重定位位置映射回调用指令的起始偏移。
//
// 常见形态：
//   - call qword ptr [rip+disp32]   FF 15 <rel32>  → 重定位在 disp32
//   - jmp  qword ptr [rip+disp32]   FF 25 <rel32>
//   - mov  reg, qword ptr [rip+disp32] 48/4C 8B <modrm> <rel32>，随后
//     call/jmp reg（GCC 的尾调用优化会把 call 变成 jmp reg，且可能先把
//     reg 复制到另一个寄存器再 jmp）
func callSites(code []byte, reloc int) []int {
	if reloc < 0 || reloc > len(code) {
		return nil
	}
	if reloc >= 2 {
		op := code[reloc-2 : reloc]
		if op[0] == 0xFF && (op[1] == 0x15 || op[1] == 0x25) {
			return []int{reloc - 2}
		}
	}
	if reloc >= 3 {
		rex := code[reloc-3]
		if rex&0xF8 == 0x48 && code[reloc-2] == 0x8B {
			modrm := code[reloc-1]
			// mod=00, rm=101：RIP 相对寻址。
			if modrm&0xC7 == 0x05 {
				reg := int((modrm >> 3) & 7)
				if rex&0x04 != 0 {
					reg += 8
				}
				return followingCalls(code, reloc+4, reg)
			}
		}
	}
	return nil
}

// followingCalls 从 start 开始向后找通过目标寄存器（或其复制品）调用的
// call/jmp（FF /2 与 FF /4）。它只跟踪 64 位寄存器之间的 mov，窗口限制为
// 128 字节，遇到未识别的 jmp/ret 就停止，避免跨函数误判。
func followingCalls(code []byte, start, reg int) []int {
	tracked := map[int]bool{reg: true}
	var sites []int
	limit := start + 128
	if limit > len(code) {
		limit = len(code)
	}
	for i := start; i+1 < limit; i++ {
		// 64 位寄存器间 mov：48/4C 89 <modrm>（mov r/m, reg）或
		// 48/4C 8B <modrm>（mov reg, r/m）。mod=11 才是寄存器。
		if code[i]&0xF8 == 0x48 && i+2 < limit {
			rex := code[i]
			op := code[i+1]
			modrm := code[i+2]
			if (op == 0x89 || op == 0x8B) && modrm&0xC0 == 0xC0 {
				r := int((modrm >> 3) & 7)
				if rex&0x04 != 0 {
					r += 8
				}
				rm := int(modrm & 7)
				if rex&0x01 != 0 {
					rm += 8
				}
				src, dst := r, rm
				if op == 0x8B {
					src, dst = rm, r
				}
				if tracked[src] {
					tracked[dst] = true
				}
			}
		}
		if code[i] != 0xFF {
			// 未识别的 ret / 无条件 jmp 说明控制流已离开当前基本块。
			if code[i] == 0xC3 || code[i] == 0xC2 || code[i] == 0xE9 || code[i] == 0xEB {
				break
			}
			continue
		}
		modrm := code[i+1]
		if modrm&0xC0 != 0xC0 {
			continue
		}
		op := (modrm >> 3) & 7
		if op != 2 && op != 4 {
			continue
		}
		rm := int(modrm & 7)
		if i > start && code[i-1]&0xF0 == 0x40 && code[i-1]&0x01 != 0 {
			rm += 8
		}
		if !tracked[rm] {
			continue
		}
		sites = append(sites, i)
		if op == 4 { // jmp：尾调用，函数到此结束
			break
		}
	}
	return sites
}

// callbackTypeBefore 从调用点向前扫描，取第一个写入 ECX 的常见指令。
//
// 这是有意的保守启发式：只识别 mov ecx, imm32 / xor ecx,ecx /
// mov rcx, imm32 / xor ecx,ecx + mov cl, imm8；遇到 ret/call/jmp 就停止，
// 不跨基本块。识别不出来时返回 resolved=false，由调用方降级为警告。
func callbackTypeBefore(code []byte, callOff int) (int32, bool) {
	if callOff <= 0 || callOff > len(code) {
		return 0, false
	}
	start := callOff - 64
	if start < 0 {
		start = 0
	}
	for i := callOff - 1; i >= start; i-- {
		switch {
		case code[i] == 0xB9 && i+5 <= callOff:
			if i >= 2 && code[i-2] == 0xC7 && code[i-1] == 0xC1 {
				continue // 这是 C7 C1 imm32 的立即数，不是 mov ecx
			}
			return int32(binary.LittleEndian.Uint32(code[i+1 : i+5])), true
		case (code[i] == 0x31 || code[i] == 0x33) && i+2 <= callOff && code[i+1] == 0xC9:
			return 0, true
		case code[i] == 0x48 && i+7 <= callOff && code[i+1] == 0xC7 && code[i+2] == 0xC1:
			return int32(binary.LittleEndian.Uint32(code[i+3 : i+7])), true
		case code[i] == 0xB1 && i+2 <= callOff:
			// mov cl, imm8 只有在前一条是 xor ecx,ecx 时才能确定整个 ECX。
			if i >= 2 && (code[i-2] == 0x31 || code[i-2] == 0x33) && code[i-1] == 0xC9 {
				return int32(code[i+1]), true
			}
		case code[i] == 0xC3 || code[i] == 0xC2 || code[i] == 0xE8 ||
			code[i] == 0xE9 || code[i] == 0xEB || code[i] == 0xCC:
			return 0, false
		}
	}
	return 0, false
}

func printReport(w io.Writer, r *report) {
	fmt.Fprintln(w, "bofcheck xt-plugin-bof/v1")
	fmt.Fprintf(w, "file    %s\n", r.File)
	fmt.Fprintf(w, "entry   %s", r.Entry)
	if r.EntryFound {
		fmt.Fprintln(w, "（已定义）")
	} else {
		fmt.Fprintln(w, "（缺失）")
	}
	if len(r.BeaconImports) > 0 {
		fmt.Fprintf(w, "beacon  %s\n", strings.Join(r.BeaconImports, ", "))
	}
	if len(r.QualifiedImports) > 0 {
		fmt.Fprintf(w, "qualif  %s\n", strings.Join(r.QualifiedImports, ", "))
	}
	if len(r.LoaderSymbols) > 0 {
		fmt.Fprintf(w, "loader  %s\n", strings.Join(r.LoaderSymbols, ", "))
	}
	if len(r.SystemImports) > 0 {
		fmt.Fprintf(w, "system  %s\n", strings.Join(r.SystemImports, ", "))
	}
	for _, cb := range r.Callbacks {
		typ := "无法判定"
		if cb.Resolved {
			name := callbackTypeNames[cb.Type]
			if name == "" {
				name = "未定义"
			}
			typ = fmt.Sprintf("%s (0x%x)", name, uint32(cb.Type))
		}
		fmt.Fprintf(w, "callback %s@%s+0x%x  %s\n", cb.Function, cb.Section, cb.Offset, typ)
	}
	fmt.Fprintln(w)
	for _, it := range r.Issues {
		fmt.Fprintf(w, "[%-5s] %-14s %s\n", it.Level, it.Code, it.Message)
	}
	if len(r.Issues) == 0 {
		fmt.Fprintln(w, "[ok   ] 未发现问题")
	}
	fmt.Fprintln(w)
	if r.OK {
		fmt.Fprintln(w, "结论：通过")
	} else {
		fmt.Fprintln(w, "结论：发现问题")
	}
}
