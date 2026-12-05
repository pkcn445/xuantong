package httpworker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xuantong/internal/httpworker/localcfg"
	"xuantong/pkg/beaconprofile"
)

// 配置文件是运维的主编辑面：节点运行期回写时只能改自己那一个字段，
// 否则运维在运行期的手工修改会被悄悄改回去——塑形配置段尤其经不起。

// TestRecordProfileSnapshotKeepsOperatorEdits 断言记录塑形快照时只写快照字段，
// 运维在运行期手改的塑形配置原样保留。
func TestRecordProfileSnapshotKeepsOperatorEdits(t *testing.T) {
	initProfileLogDB(t)
	path := filepath.Join(t.TempDir(), "config.json")

	// 落一份带塑形配置的配置文件。
	seed := &localcfg.Config{}
	seed.Profile = beaconprofile.Default()
	seed.Profile.Normalize()
	seed.Profile.Envelope.RequestDataField = "d1"
	if err := seed.Save(path); err != nil {
		t.Fatalf("准备配置失败：%v", err)
	}

	// 运维在节点运行期手改配置文件里的塑形段。
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}
	edited := strings.Replace(string(raw), `"request_data_field": "d1"`, `"request_data_field": "operator-edit"`, 1)
	if edited == string(raw) {
		t.Fatalf("测试前提不成立：配置里没找到 request_data_field，实际内容：%s", raw)
	}
	if err := os.WriteFile(path, []byte(edited), 0600); err != nil {
		t.Fatalf("写入运维修改失败：%v", err)
	}

	// 节点重启：进程内存里还是旧值，回写时按磁盘上的内容定点改。
	running := &localcfg.Config{}
	if err := json.Unmarshal(raw, running); err != nil {
		t.Fatalf("解析配置失败：%v", err)
	}
	recordProfileSnapshot(running, path)

	out := &localcfg.Config{}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("解析配置失败：%v", err)
	}
	if out.ProfileApplied == nil {
		t.Fatal("塑形快照应写入配置文件")
	}
	if out.Profile.Envelope.RequestDataField != "operator-edit" {
		t.Fatalf("运维手改的塑形配置被覆盖：%q", out.Profile.Envelope.RequestDataField)
	}
}

// TestPatchConfigOnlyTouchesTargetField 断言定点回写只改目标字段，
// 配置文件的其余内容逐字保留。
func TestPatchConfigOnlyTouchesTargetField(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	seed := &localcfg.Config{Name: "node-a", PublicAddr: "1.2.3.4:27001"}
	seed.Profile = beaconprofile.Default()
	seed.Profile.Normalize()
	if err := seed.Save(path); err != nil {
		t.Fatalf("准备配置失败：%v", err)
	}

	// 运维在运行期手改了一个与本次回写无关的字段。
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}
	edited := strings.Replace(string(raw), `"name": "node-a"`, `"name": "operator-edit"`, 1)
	if edited == string(raw) {
		t.Fatalf("测试前提不成立：配置里没找到 name，实际内容：%s", raw)
	}
	if err := os.WriteFile(path, []byte(edited), 0600); err != nil {
		t.Fatalf("写入运维修改失败：%v", err)
	}

	// 回写只改对外地址。
	if err := localcfg.PatchConfig(path, nil, func(c *localcfg.Config) error {
		c.PublicAddr = "5.6.7.8:27001"
		return nil
	}); err != nil {
		t.Fatalf("定点回写失败：%v", err)
	}

	out := &localcfg.Config{}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("解析配置失败：%v", err)
	}
	if out.PublicAddr != "5.6.7.8:27001" {
		t.Fatalf("目标字段未更新：%q", out.PublicAddr)
	}
	if out.Name != "operator-edit" {
		t.Fatalf("无关字段被覆盖：%q", out.Name)
	}
}
