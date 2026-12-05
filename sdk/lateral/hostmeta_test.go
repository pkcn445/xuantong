package lateral

import (
	"encoding/json"
	"testing"
)

func TestValidState(t *testing.T) {
	for _, s := range States {
		if !ValidState(s) {
			t.Fatalf("合法状态 %s 判定为非法", s)
		}
	}
	if !ValidState("  ACTIVE  ") {
		t.Fatal("大小写与空白应被容忍")
	}
	for _, s := range []string{"", "unknown", "runing", "active1"} {
		if ValidState(s) {
			t.Fatalf("非法状态 %s 判定为合法", s)
		}
	}
}

// 主机横向元数据的 JSON 形状必须与内置实现（c2_hostinfo.lateral_json）一致：
// 字段名与嵌套层级都不能变，否则旧库里的元数据解不出来。
func TestHostLateralJSONShape(t *testing.T) {
	raw := `{"link_id":"aabb","parent_host_id":"p1","root_host_id":"p1","depth":1,` +
		`"transport":"smb","direction":"bind","parent_addr":"\\\\host\\pipe\\p","state":"active"}`
	meta, err := ParseHostLateral(raw)
	if err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	if meta.LinkID != "aabb" || meta.ParentHostID != "p1" || meta.RootHostID != "p1" ||
		meta.Depth != 1 || meta.Transport != TransportSMB || meta.Direction != DirectionBind ||
		meta.State != StateActive {
		t.Fatalf("解析结果不符：%+v", meta)
	}
	out, err := meta.JSON()
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	var back HostLateral
	if err := json.Unmarshal([]byte(out), &back); err != nil {
		t.Fatalf("回读失败：%v", err)
	}
	if back != *meta {
		t.Fatalf("往返后不一致：%+v vs %+v", back, *meta)
	}
}

func TestParseHostLateralEmpty(t *testing.T) {
	meta, err := ParseHostLateral("   ")
	if err != nil || meta != nil {
		t.Fatalf("空串应返回 nil,nil，得到 %v,%v", meta, err)
	}
	if _, err := ParseHostLateral("{不是 json"); err == nil {
		t.Fatal("非法 JSON 应返回错误")
	}
}

func TestHostLateralValidate(t *testing.T) {
	good := &HostLateral{
		LinkID: "aabb", Depth: 1, Transport: TransportSMB,
		Direction: DirectionBind, State: StateActive,
	}
	if err := good.Validate(); err != nil {
		t.Fatalf("合法元数据校验失败：%v", err)
	}
	cases := []struct {
		name string
		mut  func(*HostLateral)
	}{
		{"空链路标识", func(h *HostLateral) { h.LinkID = "" }},
		{"非法状态", func(h *HostLateral) { h.State = "running" }},
		{"非法传输", func(h *HostLateral) { h.Transport = "http" }},
		{"非法方向", func(h *HostLateral) { h.Direction = "push" }},
		{"负深度", func(h *HostLateral) { h.Depth = -1 }},
	}
	for _, c := range cases {
		bad := *good
		c.mut(&bad)
		if err := bad.Validate(); err == nil {
			t.Fatalf("%s 应校验失败", c.name)
		}
	}
}
