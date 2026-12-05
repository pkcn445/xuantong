package httplisten

import (
	"testing"

	"xuantong/pkg/model"
)

func reportProcess(t *testing.T, env *testEnv, b *testBeacon, payload string) int {
	t.Helper()
	resp := b.postRaw("process", testAPI[3], env.envelope(b.seal("process", payload)), map[string]string{
		env.profile.Crypto.IDHeader: b.id,
	})
	_, status := env.responseData(resp)
	return status
}

func TestProcessReportV2StoresSnapshot(t *testing.T) {
	env := newTestEnv(t, nil)
	b := env.newBeacon()
	b.handshake()

	snap := `{"version":2,"generated_at":1760000000,"total":2,"entries":[` +
		`{"pid":4,"ppid":0,"name":"System","user":"SYSTEM","arch":"x64","session":0,"path":"C:\\Windows\\System32\\ntoskrnl.exe"},` +
		`{"pid":100,"ppid":4,"name":"svchost.exe","user":"","arch":"x86","session":1,"path":""}]}`
	if status := reportProcess(t, env, b, snap); status != env.profile.Response.StatusOK {
		t.Fatalf("进程回报状态 = %d", status)
	}

	var proc model.HostInfoProc
	if err := model.DB.Where("id=?", b.id).First(&proc).Error; err != nil {
		t.Fatal(err)
	}
	if proc.ProcessJSON != snap {
		t.Fatalf("process_json 未保存原文: %q", proc.ProcessJSON)
	}
	if proc.Process != "4,System 100,svchost.exe " {
		t.Fatalf("process 旧格式派生错误: %q", proc.Process)
	}
	if proc.ProcessAt <= 0 {
		t.Fatalf("process_at 未打戳: %d", proc.ProcessAt)
	}
}

func TestProcessReportLegacyClearsJSON(t *testing.T) {
	env := newTestEnv(t, nil)
	b := env.newBeacon()
	b.handshake()

	v2 := `{"version":2,"entries":[{"pid":7,"name":"seven"}]}`
	if status := reportProcess(t, env, b, v2); status != env.profile.Response.StatusOK {
		t.Fatalf("v2 回报状态 = %d", status)
	}
	if status := reportProcess(t, env, b, "9,legacy.exe "); status != env.profile.Response.StatusOK {
		t.Fatalf("旧格式回报状态 = %d", status)
	}

	var proc model.HostInfoProc
	if err := model.DB.Where("id=?", b.id).First(&proc).Error; err != nil {
		t.Fatal(err)
	}
	if proc.Process != "9,legacy.exe " {
		t.Fatalf("process = %q", proc.Process)
	}
	if proc.ProcessJSON != "" {
		t.Fatalf("旧格式回报后 process_json 应清空，实际 %q", proc.ProcessJSON)
	}
	if proc.ProcessAt <= 0 {
		t.Fatalf("process_at 未更新: %d", proc.ProcessAt)
	}
}

func TestProcessReportRejectsInvalidV2AndKeepsCache(t *testing.T) {
	env := newTestEnv(t, nil)
	b := env.newBeacon()
	b.handshake()

	if status := reportProcess(t, env, b, "9,legacy.exe "); status != env.profile.Response.StatusOK {
		t.Fatalf("旧格式回报状态 = %d", status)
	}
	invalid := []string{
		`{not-json`,
		`{"version":3,"entries":[]}`,
	}
	for _, payload := range invalid {
		if status := reportProcess(t, env, b, payload); status == env.profile.Response.StatusOK {
			t.Fatalf("非法快照不应成功: %s", payload)
		}
	}

	var proc model.HostInfoProc
	if err := model.DB.Where("id=?", b.id).First(&proc).Error; err != nil {
		t.Fatal(err)
	}
	if proc.Process != "9,legacy.exe " || proc.ProcessJSON != "" {
		t.Fatalf("非法回报破坏了旧缓存: %+v", proc)
	}
}
