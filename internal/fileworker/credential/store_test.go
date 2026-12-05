package credential

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"xuantong/internal/fileworker/storage"
	"xuantong/internal/fileworker/storage/local"
	"xuantong/pkg/model"
)

// testEnv 是一个凭据本的测试装配：内存库 + 本地驱动根目录。
type testEnv struct {
	store *Store
	root  string
}

// newTestEnv 装配一个凭据本。
func newTestEnv(t *testing.T, secret []byte, root string) *testEnv {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开内存库失败：%v", err)
	}
	model.DB = db
	if err := model.AutoMigrate(db, &model.FileCredential{}); err != nil {
		t.Fatalf("迁移失败：%v", err)
	}
	drv, err := local.NewLocal(root)
	if err != nil {
		t.Fatalf("创建本地驱动失败：%v", err)
	}
	store, err := New(db, drv, secret, nil)
	if err != nil {
		t.Fatalf("创建凭据本失败：%v", err)
	}
	return &testEnv{store: store, root: root}
}

// readObject 直接读 cred 桶里的对象内容（验证落盘的是密文）。
func (e *testEnv) readObject(t *testing.T, id string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(e.root, storage.BucketCred, id))
	if err != nil {
		t.Fatalf("读取对象失败：%v", err)
	}
	return data
}

// TestStorePutGetRoundTrip 断言密文落桶、明文可还原、列表无秘密。
func TestStorePutGetRoundTrip(t *testing.T) {
	env := newTestEnv(t, bytes.Repeat([]byte{7}, 32), filepath.Join(t.TempDir(), "data"))

	id, err := env.store.Put(PutIn{Username: "dom\\ops", Kind: "pw", Secret: "s3cret", Operator: "admin"})
	if err != nil {
		t.Fatalf("录入失败：%v", err)
	}
	if id == "" {
		t.Fatal("未返回凭据 id")
	}

	// 元数据表不得含任何明文或密文。
	var rows []model.FileCredential
	if err := model.DB.Find(&rows).Error; err != nil {
		t.Fatalf("查询元数据失败：%v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("元数据行数不对：%d", len(rows))
	}
	if rows[0].Username != "dom\\ops" || rows[0].Kind != "pw" {
		t.Fatalf("元数据不对：%+v", rows[0])
	}

	// 桶内对象是密文：不含明文口令。
	raw := env.readObject(t, id)
	if strings.Contains(string(raw), "s3cret") {
		t.Fatal("桶内对象含明文口令")
	}
	if len(raw) < 32 {
		t.Fatalf("桶内对象不像密文：%q", string(raw))
	}

	// 明文可还原，且读取计数递增。
	row, plain, err := env.store.Get(id, "admin")
	if err != nil {
		t.Fatalf("读取失败：%v", err)
	}
	if string(plain) != "s3cret" || row.Username != "dom\\ops" {
		t.Fatalf("读取内容不对：%q / %q", string(plain), row.Username)
	}
	if row.UseCount != 1 || row.LastUsedAt == 0 {
		t.Fatalf("读取计数不对：%+v", row)
	}
	_, _, _ = env.store.Get(id, "admin")
	rows = nil
	_ = model.DB.Find(&rows).Error
	if rows[0].UseCount != 2 {
		t.Fatalf("累计次数不对：%d", rows[0].UseCount)
	}

	// 列表只有元数据。
	list, err := env.store.List()
	if err != nil || len(list) != 1 {
		t.Fatalf("列举失败：%v %d", err, len(list))
	}
	if list[0].Id != id || list[0].UseCount != 2 {
		t.Fatalf("列表内容不对：%+v", list[0])
	}
}

// TestStoreKindGate 断言类型校验与必填项限制。
func TestStoreKindGate(t *testing.T) {
	env := newTestEnv(t, bytes.Repeat([]byte{8}, 32), filepath.Join(t.TempDir(), "data"))
	if _, err := env.store.Put(PutIn{Username: "u", Kind: "unknown", Secret: "x"}); err == nil {
		t.Fatal("未知凭据类型应被拒绝")
	}
	if _, err := env.store.Put(PutIn{Username: "", Secret: "x"}); err == nil {
		t.Fatal("空用户名应被拒绝")
	}
	if _, err := env.store.Put(PutIn{Username: "u", Secret: ""}); err == nil {
		t.Fatal("空凭据材料应被拒绝")
	}
	// 三类合法类型都受理（消费侧的限制不在存储层）。
	for _, kind := range []string{"pw", "hash", "sshkey"} {
		if _, err := env.store.Put(PutIn{Username: "u", Kind: kind, Secret: "x"}); err != nil {
			t.Fatalf("类型 %s 应被受理：%v", kind, err)
		}
	}
}

// TestStoreDelIdempotent 断言删除幂等。
func TestStoreDelIdempotent(t *testing.T) {
	env := newTestEnv(t, bytes.Repeat([]byte{9}, 32), filepath.Join(t.TempDir(), "data"))
	id, err := env.store.Put(PutIn{Username: "u", Secret: "x"})
	if err != nil {
		t.Fatalf("录入失败：%v", err)
	}
	if err := env.store.Del(id, "admin"); err != nil {
		t.Fatalf("删除失败：%v", err)
	}
	if err := env.store.Del(id, "admin"); err != nil {
		t.Fatalf("重复删除应视为成功：%v", err)
	}
	list, _ := env.store.List()
	if len(list) != 0 {
		t.Fatalf("删除后仍有 %d 条", len(list))
	}
}

// TestStoreWrongSecretFails 断言换密钥后不可解密（节点秘密轮换的后果）。
func TestStoreWrongSecretFails(t *testing.T) {
	root := filepath.Join(t.TempDir(), "data")
	env := newTestEnv(t, bytes.Repeat([]byte{1}, 32), root)
	id, err := env.store.Put(PutIn{Username: "u", Secret: "x"})
	if err != nil {
		t.Fatalf("录入失败：%v", err)
	}
	// 同一份存储换一把密钥：应当解不开（密钥材料是唯一的解密来源）。
	other := newTestEnv(t, bytes.Repeat([]byte{2}, 32), root)
	if _, _, err := other.store.Get(id, "admin"); err == nil {
		t.Fatal("换密钥后不应能解密")
	}
}

// TestStorePutReplace 断言替换复用同一 id 且重置创建信息。
func TestStorePutReplace(t *testing.T) {
	env := newTestEnv(t, bytes.Repeat([]byte{3}, 32), filepath.Join(t.TempDir(), "data"))
	id, err := env.store.Put(PutIn{Username: "u1", Secret: "x", Operator: "admin"})
	if err != nil {
		t.Fatalf("录入失败：%v", err)
	}
	again, err := env.store.Put(PutIn{ID: id, Username: "u2", Secret: "y", Operator: "bob"})
	if err != nil {
		t.Fatalf("替换失败：%v", err)
	}
	if again != id {
		t.Fatalf("替换应复用同一 id：%s != %s", again, id)
	}
	list, _ := env.store.List()
	if len(list) != 1 {
		t.Fatalf("替换后应仍只有一条：%d", len(list))
	}
	if list[0].Username != "u2" || list[0].CreatedBy != "bob" {
		t.Fatalf("替换未生效：%+v", list[0])
	}
	_, plain, err := env.store.Get(id, "admin")
	if err != nil || string(plain) != "y" {
		t.Fatalf("替换后明文不对：%q %v", string(plain), err)
	}
}
