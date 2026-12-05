package rpcserver

import (
	"bytes"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"xuantong/internal/httpworker/hostmgr"
	lateralmgr "xuantong/internal/httpworker/lateral"
	"xuantong/internal/httpworker/localcfg"
	"xuantong/pkg/model"
	"xuantong/sdk/workersdk"
)

// relayFeatureServer 装配一个只带横向链路管理器的节点，用于断言 features。
func relayFeatureServer(t *testing.T, relayEnabled bool) *Server {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := model.AutoMigrate(db, model.EndpointModels()...); err != nil {
		t.Fatal(err)
	}
	mgr := lateralmgr.NewManager(lateralmgr.Options{
		DB: db, Secret: bytes.Repeat([]byte{0x21}, 32),
		Relay: localcfg.Relay{Enabled: relayEnabled, Allow: []string{"10.0.0.0/8:27003"}},
	})
	t.Cleanup(mgr.Close)
	return &Server{Hosts: hostmgr.New(), Lateral: mgr}
}

// TestLateralRelayFeatureFollowsConfig 断言 GetStatus 的 features 在
// lateral.relay.enabled 时自述 lateral_relay_v1，关闭时不声明。
func TestLateralRelayFeatureFollowsConfig(t *testing.T) {
	enabled := relayFeatureServer(t, true)
	if !hasFeature(featuresOf(t, enabled), workersdk.FeatureLateralV1) {
		t.Fatalf("启用横向链路的节点应声明 %s", workersdk.FeatureLateralV1)
	}
	if !hasFeature(featuresOf(t, enabled), workersdk.FeatureLateralRelayV1) {
		t.Fatalf("relay.enabled=true 时应声明 %s", workersdk.FeatureLateralRelayV1)
	}

	disabled := relayFeatureServer(t, false)
	if hasFeature(featuresOf(t, disabled), workersdk.FeatureLateralRelayV1) {
		t.Fatalf("relay.enabled=false 时不得声明 %s", workersdk.FeatureLateralRelayV1)
	}
}
