package model

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// DB 是包级 ORM 句柄，由各进程启动时调用 Connect 设置。
// 每个进程持有自己的库文件，互不干扰。
var DB *gorm.DB

// SQLite 连接参数。
const (
	// DefaultBusyTimeoutMS 是写锁的忙等待毫秒数。
	//
	// SQLite 是单写库：并发写事务里后来者必须等前一个提交，等不到就报
	// "database is locked"。WAL 解掉的只是「读者挡写者」，两个写者之间
	// 仍然要靠 busy_timeout 排队。
	DefaultBusyTimeoutMS = 5000

	// DefaultSyncMode 是 WAL 下的同步级别。
	//
	// NORMAL：提交时不 fsync、checkpoint 时 fsync。进程崩溃不丢数据，
	// 断电可能丢最近几笔——本地台账类数据可以接受，换来写入吞吐不塌。
	DefaultSyncMode = "NORMAL"

	// CheckpointInterval 是 WAL checkpoint 的周期。
	//
	// SQLite 自带的自动 checkpoint 以页数为阈值，碰上长读事务就一直被
	// 推迟，-wal 文件随之增长；定时补一刀才能保证日志文件回落。
	CheckpointInterval = 5 * time.Minute

	// BusyTimeoutEnv 是忙等待毫秒数的环境变量名（覆盖 DefaultBusyTimeoutMS）。
	//
	// 写压力大的节点可以调大它，缩短失败等待；不合法或缺省时用缺省值。
	BusyTimeoutEnv = "XT_SQLITE_BUSY_TIMEOUT_MS"
)

// busyTimeout 返回本次连接使用的忙等待毫秒数。
func busyTimeout() int {
	raw := strings.TrimSpace(os.Getenv(BusyTimeoutEnv))
	if raw == "" {
		return DefaultBusyTimeoutMS
	}
	ms, err := strconv.Atoi(raw)
	if err != nil || ms < 0 {
		return DefaultBusyTimeoutMS
	}
	return ms
}

// sqliteDSN 给 DSN 补上连接级 PRAGMA 参数。
//
// 这些参数必须写进 DSN：它们在**每条连接**打开时生效，写进 DSN 才不会
// 漏掉连接池里后开的连接。
//
//   - _busy_timeout：写锁等不到时的忙等待毫秒数。
//   - _synchronous：同步级别（见 DefaultSyncMode）。
//   - _txlock=immediate：事务一开始（BEGIN IMMEDIATE）就取写锁。默认的
//     延迟事务先读后写，两个事务都读过再写时，后来者拿到的是 SQLite 明确
//     不重试的 SQLITE_BUSY——busy_timeout 对这种死锁风险无效。改成 immediate
//     后，后来者老老实实排队等锁。
//
// journal_mode 不在这里设置：它是库文件上的持久属性（改一次全库生效），
// 且在有并发读时切换会报 SQLITE_BUSY，由 Connect 里单独执行一次更稳。
func sqliteDSN(dsn string) string {
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	return fmt.Sprintf("%s%s_busy_timeout=%d&_synchronous=%s&_txlock=immediate",
		dsn, sep, busyTimeout(), DefaultSyncMode)
}

// Connect 打开 SQLite 库并设置包级 DB。
// 启用 WAL 模式避免多线程读写死锁，并设置连接池大小。
func Connect(dsn string, debug bool) (*gorm.DB, error) {
	db, err := gorm.Open(sqlite.Open(sqliteDSN(dsn)), &gorm.Config{})
	if err != nil {
		return nil, err
	}
	if err := db.Exec("PRAGMA journal_mode=WAL;").Error; err != nil {
		return nil, err
	}
	hardenDatabaseFiles(dsn)
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(100)
	if debug {
		db = db.Debug()
	}
	DB = db
	return DB, nil
}

// hardenDatabaseFiles 把库文件与 WAL/SHM 日志收紧为 0600。
//
// SQLite 按进程 umask 创建文件，缺省是 0644：同机其他用户能直接拷走整个库。
// 六类库里是口令密文、worker 接入密钥密文与全部台账，不需要对任何人可读；
// 即便密钥不在库里，可逆口令密文也经不起离线翻库（见 P0-2 / P1-3）。
//
// 带查询串的 DSN 与内存库跳过；收紧失败只告警、不影响启动——真正负责
// 拦人的是配置文件权限与部署边界，这里属于顺手把存量库一并纠正。
func hardenDatabaseFiles(dsn string) {
	if runtime.GOOS == "windows" {
		return
	}
	if dsn == "" || dsn == ":memory:" || strings.Contains(dsn, "?") {
		return
	}
	for _, path := range []string{dsn, dsn + "-wal", dsn + "-shm"} {
		info, err := os.Stat(path)
		if err != nil {
			continue // -wal/-shm 可能尚未创建
		}
		if info.Mode().Perm()&0077 == 0 {
			continue
		}
		if err := os.Chmod(path, 0600); err != nil {
			log.Printf("收紧库文件权限失败：%s：%v", path, err)
			continue
		}
		log.Printf("库文件权限已从 %o 收紧为 0600：%s", info.Mode().Perm(), path)
	}
}

// StartCheckpointLoop 启动 WAL 定期 checkpoint 协程，返回停止函数。
//
// WAL 的日志文件靠 checkpoint 回收：没有它，写入多的库会让 -wal 一路增长，
// 打开库时要回放更长的日志。SQLite 自带的自动 checkpoint 以页数为阈值，
// 碰上长读事务就一直被推迟——显式定时补一刀才能保证回落。
//
// 停止函数幂等。进程直接退出时协程随进程结束，无需显式停止。
func StartCheckpointLoop(db *gorm.DB) func() {
	stop := make(chan struct{})
	var once sync.Once
	go func() {
		ticker := time.NewTicker(CheckpointInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				busy, err := Checkpoint(db)
				if err != nil {
					if isClosedErr(err) {
						return // 库已关闭（测试清理或进程收尾），静默退出
					}
					log.Printf("WAL checkpoint 失败：%v", err)
					continue
				}
				if busy {
					// 有活跃读事务，本轮没能完成：不是错误，下个周期重试。
					log.Println("WAL checkpoint 未完成（有活跃读事务），下个周期重试")
				}
			}
		}
	}()
	return func() { once.Do(func() { close(stop) }) }
}

// Checkpoint 执行一次 WAL checkpoint（TRUNCATE 模式：回写主库并截断日志文件）。
//
// busy 为真表示此刻有活跃读事务、checkpoint 没能完成（不是错误）。
func Checkpoint(db *gorm.DB) (bool, error) {
	if db == nil {
		return false, nil
	}
	var busy, logFrames, checkpointed int
	row := db.Raw("PRAGMA wal_checkpoint(TRUNCATE)").Row()
	if err := row.Scan(&busy, &logFrames, &checkpointed); err != nil {
		return false, err
	}
	return busy != 0, nil
}

// isClosedErr 判断错误是否是「库已关闭」。
func isClosedErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "database is closed")
}

// AutoMigrate 逐个迁移模型表，幂等可重复调用。
//
// 必须逐个调用而不是 db.AutoMigrate(models...)：HostInfo 与 HostInfoProc
// 映射同一张 c2_hostinfo（一个含 current_process、一个含 process），
// 合并成一次调用会丢失列。
func AutoMigrate(db *gorm.DB, models ...interface{}) error {
	for _, m := range models {
		if err := db.AutoMigrate(m); err != nil {
			return err
		}
	}
	return nil
}

// CenterModels 服务中心库：用户、角色、三类日志、worker 台账、MCP 接入面、仪表盘统计、横向投递台账与代理 TOP 编排。
func CenterModels() []interface{} {
	return []interface{}{&UserInfoDb{}, &UserRoleDb{}, &SystemLogModel{}, &UserLoginLog{}, &UserOptLog{}, &Worker{}, &TaskStat{}, &DashboardDaily{}, &PayloadArtifact{}, &McpKey{}, &McpApproval{}, &McpSetting{}, &McpCallStat{}, &LateralDelivery{}, &ProxyTopPlan{}}
}

// EndpointModels 端点库：上线主机、目录缓存、任务日志、载荷绑定与自身系统日志。
//
// 横向凭据本已迁至文件节点（凭据本是平台级资产，持有方唯一化为文件节点），
// lateral_credential 表退出迁移清单——存量数据留在旧库文件里不动，不迁移。
func EndpointModels() []interface{} {
	return []interface{}{&HostInfo{}, &HostInfoProc{}, &HostFileManager{}, &TaskLog{}, &PayloadBinding{}, &LateralLink{}, &SystemLogModel{}}
}

// ResourceModels 文件 worker 库：回传文件、插件、木马产物、存储文件、凭据本与自身系统日志。
func ResourceModels() []interface{} {
	return []interface{}{&SyncFile{}, &Plugin{}, &CreateTrojan{}, &FileStore{}, &FileCredential{}, &SystemLogModel{}}
}

// PtyModels 终端节点库：只有自身系统日志。
// 终端会话是纯内存态（与文件节点的一次性授权表同理），不落库。
func PtyModels() []interface{} {
	return []interface{}{&SystemLogModel{}}
}

// NcModels nc 监听器节点库：反弹主机历史 + 自身系统日志。
// 终端占用、操作员凭证与输出滚动缓存是纯内存态，不落库。
func NcModels() []interface{} {
	return []interface{}{&NcHost{}, &SystemLogModel{}}
}

// ProxyModels 代理节点库：端口转发记录、互通通道记录 + 自身系统日志。
// 控制隧道、数据 stream、流量与 16 位 key 明文是纯内存/密文态，不落明文。
func ProxyModels() []interface{} {
	return []interface{}{&ProxyForward{}, &ProxyUpstream{}, &SystemLogModel{}}
}
