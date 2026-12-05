//go:build linux

package sysinfo

import (
	"net"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	sampleWindow = 200 * time.Millisecond
	cacheTTL     = 2 * time.Second
	clockTicks   = 100.0 // Linux 用户态通常为 100 Hz
)

var (
	cacheMu  sync.Mutex
	cached   SnapshotData
	cachedAt time.Time
)

// Snapshot 返回最近一次采样；缓存有效时直接复用。
func Snapshot() SnapshotData {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if !cachedAt.IsZero() && time.Since(cachedAt) < cacheTTL {
		return cached
	}
	cached = collect()
	cachedAt = time.Now()
	return cached
}

// Summary 返回轻量系统摘要（worker GetStatus 使用）。
func Summary() SummaryData {
	return Snapshot().Summary()
}

type pidSample struct {
	stat procStatLine
	rss  int64
	name string
	cmd  string
	user string
}

func collect() SnapshotData {
	snap := SnapshotData{Available: true}
	snap.Master = collectHost()
	snap.Mem = collectMem()
	snap.Disks = collectDisks()

	stat1Text := readFile("/proc/stat")
	stat1, ok1 := parseCPUStat(stat1Text)
	if !ok1 {
		snap.Available = false
		snap.Error = "无法读取 /proc/stat"
	}

	cpuinfo := readFile("/proc/cpuinfo")
	model, threads := parseCPUInfo(cpuinfo)
	if threads == 0 {
		threads = runtime.NumCPU()
	}
	cores := runtime.NumCPU()
	l1, l5, l15 := parseLoadavg(readFile("/proc/loadavg"))

	iface := parseDefaultRoute(readFile("/proc/net/route"))
	net1 := parseNetDev(readFile("/proc/net/dev"))
	pids1 := collectPids()

	time.Sleep(sampleWindow)

	stat2, ok2 := parseCPUStat(readFile("/proc/stat"))
	net2 := parseNetDev(readFile("/proc/net/dev"))
	pids2 := collectPids()

	if ok1 && ok2 {
		dTotal := float64(stat2.total - stat1.total)
		dIdle := float64(stat2.idle - stat1.idle)
		if dTotal > 0 {
			snap.CPU.Used = round1((dTotal - dIdle) / dTotal * 100)
		}
	}
	snap.CPU.Model = model
	snap.CPU.Cores = cores
	snap.CPU.Threads = threads
	snap.CPU.Load1, snap.CPU.Load5, snap.CPU.Load15 = l1, l5, l15

	snap.Net = collectNet(iface, net1, net2)
	snap.Processes = collectProcesses(pids1, pids2, snap.Mem.TotalMB)
	return snap
}

func collectHost() Host {
	name, _ := os.Hostname()
	uptime := parseUptime(readFile("/proc/uptime"))
	return Host{
		Name:      name,
		IP:        firstIP(),
		OS:        parseOSRelease(readFile("/etc/os-release")),
		Kernel:    strings.TrimSpace(readFile("/proc/sys/kernel/osrelease")),
		Arch:      runtime.GOARCH,
		Uptime:    formatUptime(uptime),
		GoVersion: runtime.Version(),
	}
}

func collectMem() Mem {
	total, available, swapTotal, swapFree := parseMeminfo(readFile("/proc/meminfo"))
	used := uint64(0)
	if total > available {
		used = total - available
	}
	return Mem{
		TotalMB: int64(total / 1024), UsedMB: int64(used / 1024),
		SwapTotalMB: int64(swapTotal / 1024), SwapUsedMB: int64((swapTotal - swapFree) / 1024),
	}
}

func collectDisks() []Disk {
	entries := parseMounts(readFile("/proc/mounts"))
	out := make([]Disk, 0, len(entries))
	for _, e := range entries {
		var st syscall.Statfs_t
		if err := syscall.Statfs(e.mount, &st); err != nil {
			continue
		}
		total := float64(st.Blocks) * float64(st.Bsize)
		if total <= 0 {
			continue
		}
		used := float64(st.Blocks-st.Bfree) * float64(st.Bsize)
		out = append(out, Disk{
			Mount: e.mount, FS: e.fs,
			UsedGB: round1(used / (1 << 30)), TotalGB: round1(total / (1 << 30)),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mount < out[j].Mount })
	return out
}

func collectNet(iface string, before, after map[string]netCounter) Net {
	if iface == "" {
		for name := range before {
			if name != "lo" {
				iface = name
				break
			}
		}
	}
	if iface == "" {
		return Net{}
	}
	a, okA := before[iface]
	b, okB := after[iface]
	if !okA || !okB {
		return Net{Iface: iface}
	}
	seconds := sampleWindow.Seconds()
	return Net{
		Iface:  iface,
		RxKBps: round1(float64(delta(b.rx, a.rx)) / 1024 / seconds),
		TxKBps: round1(float64(delta(b.tx, a.tx)) / 1024 / seconds),
	}
}

func collectPids() map[int]pidSample {
	out := make(map[int]pidSample)
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return out
	}
	passwd := parsePasswd(readFile("/etc/passwd"))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		base := "/proc/" + entry.Name()
		line, ok := parseProcStatLine(readFile(base + "/stat"))
		if !ok {
			continue
		}
		_, uid, rssKB := parseProcStatus(readFile(base + "/status"))
		cmd := strings.TrimSpace(strings.ReplaceAll(readFile(base+"/cmdline"), "\x00", " "))
		user := passwd[uid]
		if user == "" {
			user = uid
		}
		out[pid] = pidSample{stat: line, rss: int64(rssKB), name: line.comm, cmd: cmd, user: user}
	}
	return out
}

func collectProcesses(before, after map[int]pidSample, memTotalMB int64) []Process {
	out := make([]Process, 0, len(after))
	seconds := sampleWindow.Seconds()
	for pid, cur := range after {
		prev, ok := before[pid]
		if !ok {
			continue
		}
		dTicks := float64(delta(cur.stat.utime+cur.stat.stime, prev.stat.utime+prev.stat.stime))
		cpu := dTicks / (seconds * clockTicks) * 100
		mem := 0.0
		if memTotalMB > 0 {
			mem = float64(cur.rss) / 1024 / float64(memTotalMB) * 100
		}
		name := cur.name
		if name == "" {
			name = cur.cmd
		}
		out = append(out, Process{
			PID: pid, Name: name, Cmd: cur.cmd, User: cur.user,
			CPU: round1(cpu), Mem: round1(mem),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CPU == out[j].CPU {
			return out[i].Mem > out[j].Mem
		}
		return out[i].CPU > out[j].CPU
	})
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

func firstIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipnet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			if ip4 := ipnet.IP.To4(); ip4 != nil {
				return ip4.String()
			}
		}
	}
	return "127.0.0.1"
}

func readFile(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(raw)
}

func delta(after, before uint64) uint64 {
	if after < before {
		return 0
	}
	return after - before
}

func round1(v float64) float64 {
	return float64(int64(v*10+0.5)) / 10
}
