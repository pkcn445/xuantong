package rpcserver

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xuantong/internal/fileworker/meta"
	"xuantong/internal/fileworker/storage"
	"xuantong/sdk/pluginsdk"
	pb "xuantong/sdk/proto"
)

func makePluginZip(t *testing.T, config string, binaryName string, binary []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if _, err := zw.Create("whoami/"); err != nil {
		t.Fatal(err)
	}
	w, err := zw.Create("whoami/config.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(config)); err != nil {
		t.Fatal(err)
	}
	if binaryName != "" {
		w, err = zw.Create("whoami/" + binaryName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(binary); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func seedTempZip(t *testing.T, st storage.Driver, key string, data []byte) {
	t.Helper()
	w, err := st.NewWriter(storage.BucketTemp, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteAt(data, 0); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := st.Truncate(storage.BucketTemp, key, int64(len(data))); err != nil {
		t.Fatal(err)
	}
}

func sampleBOF(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../../../sdk/bof/testdata/sample_bof.o")
	if err != nil {
		t.Fatalf("读取样本 BOF 失败: %v", err)
	}
	return data
}

func processZip(t *testing.T, config string, name string, binary []byte) (*pb.Ack, storage.Driver) {
	t.Helper()
	s, st := newTestServer(t)
	key := "temp-obj-1"
	seedTempZip(t, st, key, makePluginZip(t, config, name, binary))
	ack, err := s.ProcessPlugin(context.Background(), &pb.ProcessPluginReq{ObjectKey: key})
	if err != nil {
		t.Fatal(err)
	}
	return ack, st
}

func TestProcessPluginBOF(t *testing.T) {
	cfg := `{"pluginname":"whoami","filetype":"bof","executor":"bof","category":"credential_access",
		"version":"1","author":"t","descript":"d","arch":"x64","entry":"go",
		"args":[{"name":"who","type":"Z"}]}`
	ack, st := processZip(t, cfg, "main.o", sampleBOF(t))
	if !ack.Ok {
		t.Fatalf("ack=%+v", ack)
	}
	if _, err := st.Stat(storage.BucketTemp, "temp-obj-1"); err == nil {
		t.Fatal("temp zip should be deleted")
	}
	list, err := meta.ListPlugins()
	if err != nil || len(list) != 1 {
		t.Fatalf("plugins=%d err=%v", len(list), err)
	}
	if list[0].Filetype != "bof" || list[0].Executor != "bof" {
		t.Fatalf("plugin=%+v", list[0])
	}
	if list[0].Category != "credential_access" {
		t.Fatalf("插件分类=%q，期望 credential_access", list[0].Category)
	}
	if !strings.Contains(list[0].Manifest, `"arch":"x64"`) || !strings.Contains(list[0].Manifest, `"who"`) {
		t.Fatalf("manifest=%q", list[0].Manifest)
	}
	if _, err := st.Stat(storage.BucketPlugin, list[0].Id); err != nil {
		t.Fatalf("plugin object missing: %v", err)
	}
}

// TestListFileMetaPluginExtraCategory 断言分类作为第 8 段回传，前 7 段位置不变。
func TestListFileMetaPluginExtraCategory(t *testing.T) {
	s, st := newTestServer(t)
	cfg := `{"pluginname":"whoami","filetype":"bof","executor":"bof","category":"credential_access",
		"version":"1","author":"t","descript":"d","arch":"x64","entry":"go"}`
	seedTempZip(t, st, "temp-obj-1", makePluginZip(t, cfg, "main.o", sampleBOF(t)))
	ack, err := s.ProcessPlugin(context.Background(), &pb.ProcessPluginReq{ObjectKey: "temp-obj-1"})
	if err != nil || !ack.Ok {
		t.Fatalf("加工失败：ack=%+v err=%v", ack, err)
	}
	list, err := s.ListFileMeta(context.Background(), &pb.ListFileMetaReq{Kind: pb.FileMetaKind_FILE_META_PLUGIN})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("插件数=%d", len(list.Items))
	}
	parts := strings.Split(list.Items[0].Extra, "|")
	if len(parts) != 8 {
		t.Fatalf("extra 段数=%d（%q），期望 8", len(parts), list.Items[0].Extra)
	}
	if parts[0] != "whoami" || parts[1] != "bof" || parts[2] != "bof" || parts[6] != "x64" {
		t.Fatalf("前 7 段位置被破坏：%q", list.Items[0].Extra)
	}
	if parts[7] != "credential_access" {
		t.Fatalf("第 8 段=%q，期望 credential_access", parts[7])
	}
}

func TestProcessPluginBOFRejects(t *testing.T) {
	baseCfg := `{"pluginname":"bad","filetype":"bof","executor":"bof","arch":"x64","entry":"go"}`
	header := func(machine uint16) []byte {
		b := make([]byte, 20)
		binary.LittleEndian.PutUint16(b[0:2], machine)
		binary.LittleEndian.PutUint16(b[2:4], 1)
		return b
	}
	cases := []struct {
		name   string
		cfg    string
		binary []byte
	}{
		{"i386", baseCfg, header(0x014c)},
		{"arm64", baseCfg, header(0xaa64)},
		{"bigobj", baseCfg, header(0xffff)},
		{"mz", baseCfg, append([]byte("MZ"), make([]byte, 18)...)},
		{"arch-x86", `{"pluginname":"bad","filetype":"bof","executor":"bof","arch":"x86","entry":"go"}`, header(0x8664)},
		{"executor", `{"pluginname":"bad","filetype":"bof","executor":"exec","arch":"x64"}`, header(0x8664)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ack, st := processZip(t, tc.cfg, "main.o", tc.binary)
			if ack.Ok {
				t.Fatalf("expected rejection: %+v", ack)
			}
			list, _ := meta.ListPlugins()
			if len(list) != 0 {
				t.Fatalf("plugin row should not exist: %+v", list)
			}
			if _, err := st.Stat(storage.BucketPlugin, "any"); err == nil {
				t.Fatal("plugin bucket should be empty")
			}
		})
	}
}

func TestProcessPluginBOFMissingBinary(t *testing.T) {
	cfg := `{"pluginname":"bad","filetype":"bof","executor":"bof","arch":"x64"}`
	ack, _ := processZip(t, cfg, "", nil)
	if ack.Ok {
		t.Fatalf("expected missing binary rejection: %+v", ack)
	}
}

func TestProcessPluginLegacyBinary(t *testing.T) {
	cfg := `{"pluginname":"old","filetype":"exe","executor":"exec","version":"1","category":"lateral_movement"}`
	ack, st := processZip(t, cfg, "main.exe", []byte("MZfake"))
	if !ack.Ok {
		t.Fatalf("legacy plugin rejected: %+v", ack)
	}
	list, err := meta.ListPlugins()
	if err != nil || len(list) != 1 {
		t.Fatalf("plugins=%d err=%v", len(list), err)
	}
	if list[0].Manifest != "" {
		t.Fatalf("legacy manifest=%q", list[0].Manifest)
	}
	if list[0].Category != "lateral_movement" {
		t.Fatalf("插件分类=%q，期望 lateral_movement", list[0].Category)
	}
	if _, err := st.Stat(storage.BucketPlugin, list[0].Id); err != nil {
		t.Fatal(err)
	}
}

// TestProcessPluginAcceptsSDKBuiltPackage 端到端：插件 SDK 产出的包能被文件节点
// 受理并登记——平台侧与作者侧共用同一份格式实现，这条用例守住两端口径一致。
func TestProcessPluginAcceptsSDKBuiltPackage(t *testing.T) {
	src := t.TempDir()
	obj, err := os.ReadFile("../../../sdk/bof/testdata/sample_bof.o")
	if err != nil {
		t.Fatalf("读取样本 BOF 失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "main.o"), obj, 0644); err != nil {
		t.Fatal(err)
	}
	cfg := `{"pluginname":"sdk-built","filetype":"bof","executor":"bof","arch":"x64","entry":"go","binary":"main.o","category":"credential_access"}`
	if err := os.WriteFile(filepath.Join(src, "config.json"), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "sdk-built.zip")
	if _, err := pluginsdk.Build(src, archive); err != nil {
		t.Fatalf("SDK 出包失败：%v", err)
	}
	data, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}

	s, st := newTestServer(t)
	seedTempZip(t, st, "temp-obj-1", data)
	ack, err := s.ProcessPlugin(context.Background(), &pb.ProcessPluginReq{ObjectKey: "temp-obj-1"})
	if err != nil || !ack.Ok {
		t.Fatalf("SDK 产出的包未被受理：ack=%+v err=%v", ack, err)
	}
	list, err := meta.ListPlugins()
	if err != nil || len(list) != 1 {
		t.Fatalf("plugins=%d err=%v", len(list), err)
	}
	if list[0].Pluginname != "sdk-built" || list[0].Filetype != "bof" {
		t.Fatalf("登记结果不符：%+v", list[0])
	}
	if list[0].Category != "credential_access" {
		t.Fatalf("SDK 包分类未登记：%+v", list[0])
	}
	if _, err := st.Stat(storage.BucketPlugin, list[0].Id); err != nil {
		t.Fatalf("插件对象缺失：%v", err)
	}
}

// TestProcessPluginKeepsLenientAcceptance 守住平台的宽松接受口径：未知文件类型
// 仍按普通插件受理，插件名为空也不拒绝。
//
// SDK 的作者侧严格校验（Config.Validate）要求插件名必填、文件类型受限，但那是
// 出包前的检查；平台侧的口径必须保持宽松，存量插件包不受影响。
func TestProcessPluginKeepsLenientAcceptance(t *testing.T) {
	cases := []struct {
		name string
		cfg  string
	}{
		{"未知文件类型", `{"pluginname":"x","filetype":"whatever"}`},
		{"空插件名", `{"pluginname":"","filetype":"elf"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ack, st := processZip(t, tc.cfg, "main", testELFHeader(testEtExec, testEmX86_64))
			if !ack.Ok {
				t.Fatalf("宽松口径下应当受理：ack=%+v", ack)
			}
			list, err := meta.ListPlugins()
			if err != nil || len(list) != 1 {
				t.Fatalf("plugins=%d err=%v", len(list), err)
			}
			if list[0].Category != "other" {
				t.Fatalf("缺分类/未知分类应兜底 other，实际 %q", list[0].Category)
			}
			if _, err := st.Stat(storage.BucketPlugin, list[0].Id); err != nil {
				t.Fatalf("插件对象缺失：%v", err)
			}
		})
	}
}
