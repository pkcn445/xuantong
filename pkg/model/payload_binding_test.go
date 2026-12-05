package model

import (
	"testing"
)

// TestBindPayloadSaltFirstBinding 断言首次绑定写入成功且不报冲突。
func TestBindPayloadSaltFirstBinding(t *testing.T) {
	setupHostDB(t)

	conflict, err := BindPayloadSalt(DB, "aabb", "host-1", 100)
	if err != nil {
		t.Fatalf("首次绑定失败：%v", err)
	}
	if conflict {
		t.Fatal("首次绑定不应报冲突")
	}

	row, err := LookupPayloadBinding(DB, "aabb")
	if err != nil {
		t.Fatalf("查询绑定失败：%v", err)
	}
	if row == nil {
		t.Fatal("绑定记录未落库")
	}
	if row.BeaconID != "host-1" || row.FirstBoundAt != 100 {
		t.Fatalf("绑定记录字段不正确：%+v", row)
	}
}

// TestBindPayloadSaltSameHostIdempotent 断言同一载荷标识反复连接同一主机标识
// 是幂等的：不报冲突，只刷新最近握手时间。
func TestBindPayloadSaltSameHostIdempotent(t *testing.T) {
	setupHostDB(t)

	if _, err := BindPayloadSalt(DB, "aabb", "host-1", 100); err != nil {
		t.Fatalf("首次绑定失败：%v", err)
	}
	conflict, err := BindPayloadSalt(DB, "aabb", "host-1", 200)
	if err != nil {
		t.Fatalf("重复绑定失败：%v", err)
	}
	if conflict {
		t.Fatal("同一主机标识重复绑定不应报冲突")
	}

	row, err := LookupPayloadBinding(DB, "aabb")
	if err != nil {
		t.Fatalf("查询绑定失败：%v", err)
	}
	if row.FirstBoundAt != 100 {
		t.Fatalf("首次绑定时间被改写：%+v", row)
	}
	if row.LastHandshakeAt != 200 {
		t.Fatalf("最近握手时间 = %d，期望 200", row.LastHandshakeAt)
	}
}

// TestBindPayloadSaltConflict 断言同一载荷标识换主机标识时报冲突，
// 且**既有绑定不被改写**——后来的主机不能把先来者的绑定抢走。
func TestBindPayloadSaltConflict(t *testing.T) {
	setupHostDB(t)

	if _, err := BindPayloadSalt(DB, "aabb", "host-1", 100); err != nil {
		t.Fatalf("首次绑定失败：%v", err)
	}
	conflict, err := BindPayloadSalt(DB, "aabb", "host-2", 200)
	if err != nil {
		t.Fatalf("冲突绑定失败：%v", err)
	}
	if !conflict {
		t.Fatal("换主机标识的绑定应报冲突")
	}

	row, err := LookupPayloadBinding(DB, "aabb")
	if err != nil {
		t.Fatalf("查询绑定失败：%v", err)
	}
	if row.BeaconID != "host-1" {
		t.Fatalf("既有绑定被改写：%+v", row)
	}
	if row.FirstBoundAt != 100 {
		t.Fatalf("首次绑定时间被改写：%+v", row)
	}
}

// TestLookupPayloadBindingMissing 断言不存在的载荷标识查不到记录且不报错。
func TestLookupPayloadBindingMissing(t *testing.T) {
	setupHostDB(t)

	row, err := LookupPayloadBinding(DB, "ffff")
	if err != nil {
		t.Fatalf("查询不存在的绑定不应报错：%v", err)
	}
	if row != nil {
		t.Fatalf("不存在的载荷标识不应有记录：%+v", row)
	}
}

// TestBindPayloadSaltEmptyArgs 断言空参数不写库也不报错。
func TestBindPayloadSaltEmptyArgs(t *testing.T) {
	setupHostDB(t)

	if conflict, err := BindPayloadSalt(DB, "", "host-1", 100); err != nil || conflict {
		t.Fatalf("空载荷标识应被忽略：conflict=%v err=%v", conflict, err)
	}
	if conflict, err := BindPayloadSalt(DB, "aabb", "", 100); err != nil || conflict {
		t.Fatalf("空主机标识应被忽略：conflict=%v err=%v", conflict, err)
	}
}
