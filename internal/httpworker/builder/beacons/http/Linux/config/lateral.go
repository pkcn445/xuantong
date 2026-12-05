package config

// LateralConfig 是横向链路叶子配置；具体值由 builder 在编译期写入的
// init 函数覆盖。默认零值表示直连控制面。
type LateralConfig struct {
	Enabled        bool
	LinkID         string
	LinkKey        string
	Transport      string
	Direction      string
	Address        string
	ConnectTimeout int
	RetryInterval  int
	// SelfDelete 为真时叶子启动即删除自身二进制（Linux unlink 自删）。
	SelfDelete bool
}

var LATERAL = LateralConfig{}
