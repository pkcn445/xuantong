package rpcserver

import (
	"context"
	"strings"
	"testing"

	pb "xuantong/sdk/proto"
)

// TestProcessPluginPersistsArch 断言加工时把 config.json 声明的架构存进插件记录，
// 并经元数据列举的第 7 段回传给 master（用于与目标主机架构做前置比对）；
// 第 8 段是分类，缺省按 other 兜底。
func TestProcessPluginPersistsArch(t *testing.T) {
	cases := []struct {
		name string
		cfg  string
		want string
	}{
		{
			name: "声明 amd64",
			cfg:  `{"pluginname":"recon","filetype":"elf","executor":"","arch":"amd64"}`,
			want: "amd64",
		},
		{
			name: "声明 x64",
			cfg:  `{"pluginname":"recon","filetype":"elf","executor":"","arch":"x64"}`,
			want: "x64",
		},
		{
			name: "未声明架构",
			cfg:  `{"pluginname":"recon","filetype":"elf","executor":""}`,
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newTestServer(t)
			seedTempZip(t, s.Storage, "temp-obj-1", makePluginZip(t, tc.cfg, "main", testELFHeader(testEtExec, testEmX86_64)))
			ack, err := s.ProcessPlugin(context.Background(), &pb.ProcessPluginReq{ObjectKey: "temp-obj-1"})
			if err != nil || !ack.Ok {
				t.Fatalf("加工失败：ack=%+v err=%v", ack, err)
			}

			list, err := s.ListFileMeta(context.Background(), &pb.ListFileMetaReq{Kind: pb.FileMetaKind_FILE_META_PLUGIN})
			if err != nil || len(list.GetItems()) != 1 {
				t.Fatalf("列举失败：items=%d err=%v", len(list.GetItems()), err)
			}
			extra := list.GetItems()[0].GetExtra()
			parts := strings.Split(extra, "|")
			if len(parts) != 8 {
				t.Fatalf("extra 段数不符：%d（%q）", len(parts), extra)
			}
			if parts[6] != tc.want {
				t.Fatalf("extra 第 7 段（架构）=%q，期望 %q", parts[6], tc.want)
			}
			if parts[7] != "other" {
				t.Fatalf("extra 第 8 段（分类）=%q，期望 other", parts[7])
			}
		})
	}
}

// 描述文本里的分隔符不得挤动段位：架构必须仍在第 7 段，分类仍在第 8 段。
func TestPluginExtraSegmentAlignment(t *testing.T) {
	s, _ := newTestServer(t)
	cfg := `{"pluginname":"recon","filetype":"elf","executor":"","arch":"arm64","descript":"a|b|c"}`
	seedTempZip(t, s.Storage, "temp-obj-1", makePluginZip(t, cfg, "main", testELFHeader(testEtExec, testEmAArch64)))
	ack, err := s.ProcessPlugin(context.Background(), &pb.ProcessPluginReq{ObjectKey: "temp-obj-1"})
	if err != nil || !ack.Ok {
		t.Fatalf("加工失败：ack=%+v err=%v", ack, err)
	}
	list, err := s.ListFileMeta(context.Background(), &pb.ListFileMetaReq{Kind: pb.FileMetaKind_FILE_META_PLUGIN})
	if err != nil || len(list.GetItems()) != 1 {
		t.Fatalf("列举失败：items=%d err=%v", len(list.GetItems()), err)
	}
	parts := strings.Split(list.GetItems()[0].GetExtra(), "|")
	if len(parts) != 8 {
		t.Fatalf("extra 段数被描述文本挤动：%d（%q）", len(parts), list.GetItems()[0].GetExtra())
	}
	if parts[6] != "arm64" {
		t.Fatalf("架构段错位：%q", list.GetItems()[0].GetExtra())
	}
	if parts[7] != "other" {
		t.Fatalf("分类段错位：%q", list.GetItems()[0].GetExtra())
	}
}
