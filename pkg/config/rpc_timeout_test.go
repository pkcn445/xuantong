package config

import (
	"testing"
	"time"
)

// TestRPCTimeoutDefaultsWhenUnset 断言未配置时取缺省值（30 秒）。
//
// 缺省值要够大：主机列表在旧节点上会退化成整表拉取，8 秒这种上限
// 在节点规模上来后会直接让列表打不开。
func TestRPCTimeoutDefaultsWhenUnset(t *testing.T) {
	cfg := &Config{}
	if got := cfg.RPCTimeout(); got != time.Duration(DefaultRPCTimeoutSeconds)*time.Second {
		t.Fatalf("缺省超时 = %v，期望 %d 秒", got, DefaultRPCTimeoutSeconds)
	}
	cfg.Master.RPCTimeoutSeconds = 0
	if got := cfg.RPCTimeout(); got != time.Duration(DefaultRPCTimeoutSeconds)*time.Second {
		t.Fatalf("零值超时 = %v，期望回落缺省 %d 秒", got, DefaultRPCTimeoutSeconds)
	}
}

// TestRPCTimeoutHonoursConfiguredValue 断言显式配置生效。
func TestRPCTimeoutHonoursConfiguredValue(t *testing.T) {
	cfg := &Config{}
	cfg.Master.RPCTimeoutSeconds = 45
	if got := cfg.RPCTimeout(); got != 45*time.Second {
		t.Fatalf("配置超时 = %v，期望 45 秒", got)
	}
}
