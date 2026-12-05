package mcp

import (
	"context"
	"testing"

	"xuantong/sdk/workersdk"
)

// TestRequiredPerms 验证组合权限点的收集与去重。
func TestRequiredPerms(t *testing.T) {
	cases := []struct {
		name string
		op   *Op
		want []string
	}{
		{
			name: "只有主权限点",
			op:   &Op{PermKey: "host:op"},
			want: []string{"host:op"},
		},
		{
			name: "附加权限点追加在后",
			op:   &Op{PermKey: "host:op", ExtraPerms: []string{"file:op"}},
			want: []string{"host:op", "file:op"},
		},
		{
			name: "重复权限点去重",
			op:   &Op{PermKey: "host:op", ExtraPerms: []string{"host:op", "file:op", "file:op"}},
			want: []string{"host:op", "file:op"},
		},
		{
			name: "空白权限点被忽略",
			op:   &Op{PermKey: "  ", ExtraPerms: []string{"", " file:op "}},
			want: []string{"file:op"},
		},
		{
			name: "无权限要求",
			op:   &Op{},
			want: []string{},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := c.op.RequiredPerms()
			if len(got) != len(c.want) {
				t.Fatalf("权限点集合为 %v，期望 %v", got, c.want)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Fatalf("权限点集合为 %v，期望 %v", got, c.want)
				}
			}
		})
	}
	if (*Op)(nil).RequiredPerms() != nil {
		t.Fatal("nil 操作应返回空权限集合")
	}
}

// TestCallerCanAll 验证组合权限判定返回缺失的权限点。
func TestCallerCanAll(t *testing.T) {
	caller := Caller{Username: "alice", Perms: map[string]bool{"host:op": true, "file:op": true}}

	if missing := caller.CanAll(nil); len(missing) != 0 {
		t.Fatalf("空集合不应有缺失项：%v", missing)
	}
	if missing := caller.CanAll([]string{"host:op", "file:op"}); len(missing) != 0 {
		t.Fatalf("全部具备时不应有缺失项：%v", missing)
	}
	missing := caller.CanAll([]string{"host:op", "file:danger", "implant:op"})
	if len(missing) != 2 || missing[0] != "file:danger" || missing[1] != "implant:op" {
		t.Fatalf("缺失项为 %v，期望 file:danger、implant:op", missing)
	}
	// 无权限集合（未解析到权限）按缺权限处理。
	empty := Caller{Username: "bob"}
	if missing := empty.CanAll([]string{"host:op"}); len(missing) != 1 {
		t.Fatalf("空权限集合应判为缺权限：%v", missing)
	}
}

// TestOpRiskRegistration 验证注册表对风险档与执行器的校验。
func TestOpRiskRegistration(t *testing.T) {
	c := NewCatalog()
	if err := c.Register(&Op{ID: "a", Risk: "weird"}); err == nil {
		t.Fatal("非法风险档应注册失败")
	}
	if err := c.Register(&Op{ID: "b", Risk: workersdk.RiskSafe}); err == nil {
		t.Fatal("缺少执行器应注册失败")
	}
	if err := c.Register(&Op{ID: "c", Risk: workersdk.RiskNormal, Executor: func(ctx context.Context, caller Caller, args Args) (map[string]interface{}, error) {
		return nil, nil
	}}); err != nil {
		t.Fatalf("合法注册失败：%v", err)
	}
	if err := c.Register(&Op{ID: "c", Risk: workersdk.RiskNormal, Executor: func(ctx context.Context, caller Caller, args Args) (map[string]interface{}, error) {
		return nil, nil
	}}); err == nil {
		t.Fatal("重复 id 应注册失败")
	}
}
