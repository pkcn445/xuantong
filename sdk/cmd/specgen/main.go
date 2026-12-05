// Command specgen 从 proto 服务描述符生成 sdk/spec/rpc-manifest.json。
//
// 方法表不手工维护：它直接来自 protobuf 描述符（pb.File_*_proto），
// 因此 proto 一改、重新生成即可，conformance 的漂移测试会守住一致性。
//
// 用法（在 sdk/ 目录）：
//
//	go run ./cmd/specgen
//	go run ./cmd/specgen -out spec/rpc-manifest.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"xuantong/sdk/conformance"
)

func main() {
	out := flag.String("out", filepath.Join("spec", "rpc-manifest.json"), "输出文件路径")
	flag.Parse()

	data, err := json.MarshalIndent(conformance.BuildManifest(), "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "生成契约清单失败：", err)
		os.Exit(1)
	}
	data = append(data, '\n')

	if dir := filepath.Dir(*out); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintln(os.Stderr, "创建输出目录失败：", err)
			os.Exit(1)
		}
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "写入契约清单失败：", err)
		os.Exit(1)
	}
	fmt.Printf("已生成 %s（%s）\n", *out, conformance.ContractVersion)
}
