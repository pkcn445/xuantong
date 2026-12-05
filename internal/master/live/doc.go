// Package live 承载本机六节点联调（真实 master + 五类 worker）的端到端验证。
//
// 用例全部带 integration 构建标签：常规 go build ./... 与 go test ./... 不编译它们。
// 需要本机 /tmp/xt-run 下的联调环境（master + 五类 worker 已在跑）时执行：
//
//	go test -tags integration ./internal/master/live/ -run TestLiveMcpCoreWorkflows -v -timeout 25m
//
// 运行时会编译并启动一个一次性 master：独立配置、独立 SQLite 库、独立端口
// （127.0.0.1:18081 / :17901），通过它的控制台 API 添加正在运行的节点，
// 再用测试专用的 MCP key 走真实 POST /mcp。操作员控制台正在使用的
// master.db、MCP key 与服务开关都不参与，也不会被读取或改动。
package live
