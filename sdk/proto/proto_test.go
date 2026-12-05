package pb_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	_ "xuantong/sdk/proto"
)

// 本包自有 proto 文件的个数（common / listenerworker / ptyworker /
// ncworker / proxyworker / fileworker）。
const wantFileCount = 6

// TestGoPackageMatchesModulePath 守住 proto 的 go_package 与所属模块一致。
//
// 底座包从平台主仓迁入 SDK 模块时，生成代码里的 rawDesc 字面量是手工
// 替换的（构建机不装 protoc）。go_package 的长度前缀是二进制长度，改字面量而
// 长度对不上时，描述符解析会直接失败——本测试同时兜住「长度前缀失配」与
// 「字面量漏改」两种回归。
//
// 只校验本包的 proto 文件：全局注册表里还有 grpc 与 protobuf 自带的
// descriptor.proto、status.proto 等，它们的 go_package 属于各自的模块。
func TestGoPackageMatchesModulePath(t *testing.T) {
	const want = "xuantong/sdk/proto;pb"

	var checked int
	protoregistry.GlobalFiles.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		path := fd.Path()
		if strings.Contains(path, "/") {
			return true // 第三方 proto 文件（google/protobuf/...、grpc/binlog/...）
		}
		checked++
		got := protodesc.ToFileDescriptorProto(fd).GetOptions().GetGoPackage()
		if got != want {
			t.Errorf("proto 文件 %s 的 go_package = %q，期望 %q", path, got, want)
		}
		return true
	})
	if checked != wantFileCount {
		t.Fatalf("校验到的本包 proto 文件数 = %d，期望 %d", checked, wantFileCount)
	}
}
