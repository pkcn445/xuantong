package sysinfo

import (
	"strconv"
	"strings"
)

// cpuStat 是 /proc/stat 中 cpu 汇总行的累计计数。
type cpuStat struct {
	idle  uint64
	total uint64
}

// parseCPUStat 解析 /proc/stat 的 "cpu " 汇总行。
// 返回 idle（idle+iowait）与 total（前 8 个字段之和）。
func parseCPUStat(text string) (cpuStat, bool) {
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[0] != "cpu" {
			continue
		}
		values := make([]uint64, 0, 8)
		for _, f := range fields[1:] {
			v, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				break
			}
			values = append(values, v)
			if len(values) == 8 {
				break
			}
		}
		if len(values) < 4 {
			return cpuStat{}, false
		}
		var total uint64
		for _, v := range values {
			total += v
		}
		return cpuStat{idle: values[3] + values[4], total: total}, true
	}
	return cpuStat{}, false
}

// parseMeminfo 解析 /proc/meminfo 的四个关键字段（单位 KB）。
func parseMeminfo(text string) (total, available, swapTotal, swapFree uint64) {
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		v, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSuffix(fields[0], ":") {
		case "MemTotal":
			total = v
		case "MemAvailable":
			available = v
		case "SwapTotal":
			swapTotal = v
		case "SwapFree":
			swapFree = v
		}
	}
	return
}

// parseLoadavg 解析 /proc/loadavg 的前三个负载值。
func parseLoadavg(text string) (l1, l5, l15 float64) {
	fields := strings.Fields(text)
	if len(fields) < 3 {
		return
	}
	l1, _ = strconv.ParseFloat(fields[0], 64)
	l5, _ = strconv.ParseFloat(fields[1], 64)
	l15, _ = strconv.ParseFloat(fields[2], 64)
	return
}

// netCounter 是网卡累计收发字节数。
type netCounter struct {
	rx uint64
	tx uint64
}

// parseNetDev 解析 /proc/net/dev，返回网卡名到累计字节数的映射。
func parseNetDev(text string) map[string]netCounter {
	out := make(map[string]netCounter)
	for _, line := range strings.Split(text, "\n") {
		if !strings.Contains(line, ":") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		name := strings.TrimSpace(parts[0])
		fields := strings.Fields(parts[1])
		if name == "" || len(fields) < 9 {
			continue
		}
		rx, err1 := strconv.ParseUint(fields[0], 10, 64)
		tx, err2 := strconv.ParseUint(fields[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		out[name] = netCounter{rx: rx, tx: tx}
	}
	return out
}

// parseDefaultRoute 从 /proc/net/route 找出默认路由的网卡名。
func parseDefaultRoute(text string) string {
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if fields[1] == "00000000" {
			return fields[0]
		}
	}
	return ""
}

// mountEntry 是一个挂载点。
type mountEntry struct {
	device string
	mount  string
	fs     string
}

// pseudoFS 是不参与磁盘统计的伪文件系统。
var pseudoFS = map[string]bool{
	"proc": true, "sysfs": true, "devtmpfs": true, "devpts": true,
	"tmpfs": true, "cgroup": true, "cgroup2": true, "pstore": true,
	"debugfs": true, "tracefs": true, "securityfs": true, "fusectl": true,
	"efivarfs": true,
	"configfs": true, "mqueue": true, "hugetlbfs": true, "autofs": true,
	"binfmt_misc": true, "rpc_pipefs": true, "nsfs": true, "squashfs": true,
}

// parseMounts 解析 /proc/mounts，过滤伪文件系统与重复挂载点。
func parseMounts(text string) []mountEntry {
	var out []mountEntry
	seen := make(map[string]bool)
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		fs := fields[2]
		if pseudoFS[fs] || seen[fields[1]] {
			continue
		}
		seen[fields[1]] = true
		out = append(out, mountEntry{device: fields[0], mount: fields[1], fs: fs})
	}
	return out
}

// procStatLine 是 /proc/<pid>/stat 中与排行相关的字段。
type procStatLine struct {
	comm  string
	utime uint64
	stime uint64
	rss   int64
}

// parseProcStatLine 解析 /proc/<pid>/stat。comm 可能包含空格与括号，
// 因此以最后一个 ')' 为界切分；其后字段从 state（第 3 字段）开始编号。
func parseProcStatLine(text string) (procStatLine, bool) {
	open := strings.Index(text, "(")
	close := strings.LastIndex(text, ")")
	if open < 0 || close <= open {
		return procStatLine{}, false
	}
	line := procStatLine{comm: text[open+1 : close]}
	rest := strings.Fields(text[close+1:])
	// rest[0] 是 state（字段 3）；utime 字段 14、stime 字段 15、rss 字段 24。
	if len(rest) < 22 {
		return line, true
	}
	line.utime, _ = strconv.ParseUint(rest[11], 10, 64)
	line.stime, _ = strconv.ParseUint(rest[12], 10, 64)
	line.rss, _ = strconv.ParseInt(rest[21], 10, 64)
	return line, true
}

// parseProcStatus 解析 /proc/<pid>/status 的 Name、Uid 与 VmRSS。
func parseProcStatus(text string) (name, uid string, rssKB uint64) {
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch strings.TrimSuffix(fields[0], ":") {
		case "Name":
			name = fields[1]
		case "Uid":
			uid = fields[1]
		case "VmRSS":
			rssKB, _ = strconv.ParseUint(fields[1], 10, 64)
		}
	}
	return
}

// parsePasswd 解析 /etc/passwd，返回 UID 到用户名的映射。
func parsePasswd(text string) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Split(line, ":")
		if len(fields) < 3 {
			continue
		}
		out[fields[2]] = fields[0]
	}
	return out
}

// parseOSRelease 从 /etc/os-release 提取可读系统名。
func parseOSRelease(text string) string {
	var name, version string
	for _, line := range strings.Split(text, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = strings.Trim(value, `"'`)
		switch key {
		case "PRETTY_NAME":
			return value
		case "NAME":
			name = value
		case "VERSION":
			version = value
		}
	}
	if name != "" && version != "" {
		return name + " " + version
	}
	return name
}

// parseUptime 解析 /proc/uptime 的第一列（秒）。
func parseUptime(text string) float64 {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(fields[0], 64)
	return v
}

// parseCPUInfo 从 /proc/cpuinfo 提取型号与逻辑处理器数量。
func parseCPUInfo(text string) (model string, logical int) {
	for _, line := range strings.Split(text, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		switch key {
		case "processor":
			logical++
		case "model name":
			if model == "" {
				model = value
			}
		}
	}
	return
}

// formatUptime 把秒数格式化为 "14d 06:22:41"。
func formatUptime(seconds float64) string {
	total := int64(seconds)
	days := total / 86400
	total %= 86400
	return strconv.FormatInt(days, 10) + "d " +
		pad2(total/3600) + ":" + pad2(total%3600/60) + ":" + pad2(total%60)
}

// parseUptimeString 是 formatUptime 的逆操作，用于从格式化字符串还原秒数。
func parseUptimeString(s string) int64 {
	var days int64
	if i := strings.Index(s, "d "); i > 0 {
		days, _ = strconv.ParseInt(s[:i], 10, 64)
		s = s[i+2:]
	}
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return days * 86400
	}
	h, _ := strconv.ParseInt(parts[0], 10, 64)
	m, _ := strconv.ParseInt(parts[1], 10, 64)
	sec, _ := strconv.ParseInt(parts[2], 10, 64)
	return days*86400 + h*3600 + m*60 + sec
}

func pad2(v int64) string {
	if v < 10 {
		return "0" + strconv.FormatInt(v, 10)
	}
	return strconv.FormatInt(v, 10)
}
