package api

import "testing"

// TestJoinRemotePath 验证按目标系统拼接远端路径：Linux 目标固定用 "/"，
// 不随 master 所在平台变化；Windows 目标用反斜杠。
func TestJoinRemotePath(t *testing.T) {
	cases := []struct {
		name               string
		osType, target, in string
		want               string
	}{
		{"linux 同目录重命名", "linux", "/tmp/a", "b", "/tmp/b"},
		{"linux 根目录", "linux", "/a", "b", "/b"},
		{"windows 同目录重命名", "windows", `C:\tmp\a`, "b", `C:\tmp\b`},
	}
	for _, c := range cases {
		if got := joinRemotePath(c.osType, c.target, c.in); got != c.want {
			t.Fatalf("%s：joinRemotePath = %q，期望 %q", c.name, got, c.want)
		}
	}
}

// TestJoinRemoteDir 验证建目录把新名字拼到父目录下（而不是父目录的上一级）。
func TestJoinRemoteDir(t *testing.T) {
	cases := []struct {
		name               string
		osType, parent, in string
		want               string
	}{
		{"linux 普通目录", "linux", "/tmp", "d", "/tmp/d"},
		{"linux 尾随斜杠", "linux", "/tmp/", "d", "/tmp/d"},
		{"linux 根目录", "linux", "/", "d", "/d"},
		{"windows 普通目录", "windows", `C:\tmp`, "d", `C:\tmp\d`},
		{"windows 驱动器根", "windows", `C:\`, "d", `C:\d`},
	}
	for _, c := range cases {
		if got := joinRemoteDir(c.osType, c.parent, c.in); got != c.want {
			t.Fatalf("%s：joinRemoteDir = %q，期望 %q", c.name, got, c.want)
		}
	}
}
