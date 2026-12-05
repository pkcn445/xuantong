package httpworker

import (
	"path/filepath"
	"testing"

	"xuantong/internal/testutil"
	"xuantong/pkg/model"
)

// TestEndpointMigrationAddsSessionColumns 验证旧 c2_hostinfo 表能自动补列。
// 旧行保留但保持离线：v2 不会把 host id 回填为 session_key。
func TestEndpointMigrationAddsSessionColumns(t *testing.T) {
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "old.db"))
	if err := model.DB.Exec(`CREATE TABLE c2_hostinfo (id text primary key, hostname text)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := model.DB.Exec(`INSERT INTO c2_hostinfo (id, hostname) VALUES ('old-host', 'legacy')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := model.AutoMigrate(model.DB, model.EndpointModels()...); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	cols := map[string]bool{}
	rows, err := model.DB.Raw(`PRAGMA table_info(c2_hostinfo)`).Rows()
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			t.Fatal(err)
		}
		cols[name] = true
	}
	rows.Close()
	for _, want := range []string{"session_key", "jitter_percent", "process_json", "process_at"} {
		if !cols[want] {
			t.Fatalf("迁移后缺少列 %s：%+v", want, cols)
		}
	}
	var got string
	if err := model.DB.Raw(`SELECT COALESCE(session_key, '') FROM c2_hostinfo WHERE id = 'old-host'`).Scan(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got != "" {
		t.Fatalf("旧行不应被自动回填 session_key，实际 %q", got)
	}
	var procAt int64
	if err := model.DB.Raw(`SELECT COALESCE(process_at, 0) FROM c2_hostinfo WHERE id = 'old-host'`).Scan(&procAt).Error; err != nil {
		t.Fatal(err)
	}
	if procAt != 0 {
		t.Fatalf("旧行 process_at 应为 0，实际 %d", procAt)
	}
}
