package listenerworker

import (
	"strings"
	"testing"
)

const testCredential = "0123456789abcdef0123456789abcdef"

func TestParsePluginLoadTask(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    PluginLoadTask
	}{
		{
			name:    "BOF",
			content: "10.0.0.5:27003|" + testCredential + "|bof|go|AAECAwQ=",
			want: PluginLoadTask{
				FileWorkerAddr: "10.0.0.5:27003",
				Credential:     testCredential,
				FileType:       "bof",
				Executor:       "go",
				Param:          "AAECAwQ=",
			},
		},
		{
			name:    "参数包含分隔符",
			content: "10.0.0.5:27003|" + testCredential + "|elf|sh|a | b | c",
			want: PluginLoadTask{
				FileWorkerAddr: "10.0.0.5:27003",
				Credential:     testCredential,
				FileType:       "elf",
				Executor:       "sh",
				Param:          "a | b | c",
			},
		},
		{
			name:    "空参数",
			content: "10.0.0.5:27003|" + testCredential + "|exe||",
			want: PluginLoadTask{
				FileWorkerAddr: "10.0.0.5:27003",
				Credential:     testCredential,
				FileType:       "exe",
				Executor:       "",
				Param:          "",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParsePluginLoadTask(tc.content)
			if err != nil {
				t.Fatalf("解析失败：%v", err)
			}
			if got != tc.want {
				t.Fatalf("解析结果不对：%+v，期望 %+v", got, tc.want)
			}
			if got.Content() != tc.content {
				t.Fatalf("Content() 往返不一致：%q → %q", tc.content, got.Content())
			}
			if err := ValidatePluginLoadTask(got); err != nil {
				t.Fatalf("合法任务被拒：%v", err)
			}
		})
	}
}

func TestParsePluginLoadTaskRejectsMissingSegments(t *testing.T) {
	for _, content := range []string{
		"",
		"addr|cred|bof|go",
		"addr|cred|bof",
		"addr|cred",
	} {
		if _, err := ParsePluginLoadTask(content); err == nil {
			t.Errorf("段数不足应报错：%q", content)
		}
	}
}

func TestValidatePluginLoadTask(t *testing.T) {
	cases := []struct {
		name string
		task PluginLoadTask
		ok   bool
	}{
		{
			name: "合法 BOF",
			task: PluginLoadTask{FileWorkerAddr: "1.2.3.4:27003", Credential: testCredential, FileType: "bof", Executor: "go", Param: "AA=="},
			ok:   true,
		},
		{
			name: "BOF 缺入口符号",
			task: PluginLoadTask{FileWorkerAddr: "1.2.3.4:27003", Credential: testCredential, FileType: "bof", Executor: ""},
			ok:   false,
		},
		{
			name: "凭据非 32 位十六进制",
			task: PluginLoadTask{FileWorkerAddr: "1.2.3.4:27003", Credential: "short", FileType: "elf"},
			ok:   false,
		},
		{
			name: "凭据含非十六进制字符",
			task: PluginLoadTask{FileWorkerAddr: "1.2.3.4:27003", Credential: strings.Repeat("z", 32), FileType: "elf"},
			ok:   false,
		},
		{
			name: "地址为空",
			task: PluginLoadTask{FileWorkerAddr: " ", Credential: testCredential, FileType: "elf"},
			ok:   false,
		},
		{
			name: "文件类型为空",
			task: PluginLoadTask{FileWorkerAddr: "1.2.3.4:27003", Credential: testCredential, FileType: " "},
			ok:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidatePluginLoadTask(tc.task)
			if tc.ok && err != nil {
				t.Fatalf("合法任务被拒：%v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("非法任务应被拒")
			}
		})
	}
}

func TestIsPluginLoadTask(t *testing.T) {
	for _, typ := range []string{"0xA8", "0xa8", " 0xA8 "} {
		if !IsPluginLoadTask(typ) {
			t.Errorf("%q 应识别为插件加载任务", typ)
		}
	}
	if IsPluginLoadTask(TaskCommand) {
		t.Error("命令任务不应识别为插件加载")
	}
}

// TestPluginCredentialNotEchoedInError 断言校验错误里不回显凭据本体。
func TestPluginCredentialNotEchoedInError(t *testing.T) {
	task := PluginLoadTask{
		FileWorkerAddr: "1.2.3.4:27003",
		Credential:     "not-a-credential-but-secret",
		FileType:       "elf",
	}
	err := ValidatePluginLoadTask(task)
	if err == nil {
		t.Fatal("非法凭据应报错")
	}
	if strings.Contains(err.Error(), task.Credential) {
		t.Fatalf("错误信息不应回显凭据：%v", err)
	}
}
