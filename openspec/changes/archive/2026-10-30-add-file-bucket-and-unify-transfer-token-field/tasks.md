# Tasks

## 1. 存储层：新增 `file` 分区

- [x] 1.1 `internal/fileworker/storage/driver.go`：新增 `BucketFile = "file"` 常量并加入 `Buckets` 切片；验证：`go build ./...` 通过，`storage.ValidBucket("file")` 返回 true
- [x] 1.2 `internal/fileworker/storage/local/local.go`：确认分区子目录按 `Buckets` 预建逻辑能覆盖新分区；验证：启动 fileworker 后 `data/file/` 目录被创建

## 2. 凭证层：16 位随机密钥 + 拉取授权绑分区

- [x] 2.1 `internal/fileworker/transfer/transfer.go`：`GrantWithTTL` 与 `GrantOperator` 的凭证本体由 32 字节十六进制改为 `util.RandomKey(16)`；验证：`transfer` 包单测断言凭证长度为 16 且两次签发不同
- [x] 2.2 `internal/fileworker/transfer/transfer.go`：`Grant` 结构在拉取方向填入 `Bucket` 字段，使凭证绑定目标分区；验证：单测断言拉取凭证的 `Bucket` 等于申请时指定分区
- [x] 2.3 `internal/fileworker/transfer/transfer_test.go`：补充 16 位长度、有效期、一次性消费、方向不符、分区绑定五类用例；验证：`go test ./internal/fileworker/transfer/...` 全绿

## 3. proto 与文件节点 RPC 服务端

- [x] 3.1 `pkg/proto/fileworker.proto`：`GrantTransferReq` 新增分区字段（留空默认 `temp`），`FileMetaKind` 新增存储文件类型枚举值；验证：`openspec` 校验通过且字段号不复用已废弃号
- [x] 3.2 执行 `pkg/proto/protogen.sh` 重新生成 pb 代码；验证：`go build ./...` 通过
- [x] 3.3 `internal/fileworker/rpcserver/server.go`：`GrantTransfer` 拉取方向按请求分区校验对象存在并把分区绑进凭证，分区白名单为中转分区与存储文件分区；验证：`rpcserver` 单测断言请求回传分区时被拒
- [x] 3.4 `internal/fileworker/rpcserver/server.go`：`operatorPolicy` 新增存储文件分区一行（下载与上传均开放）；验证：单测断言非 admin 申请该分区上传凭证成功
- [x] 3.5 `internal/fileworker/rpcserver/server.go`：`ListFileMeta`、`DeleteFileMeta`、`RegisterFileMeta` 支持存储文件类型，登记时缺省大小由节点按对象信息补全；验证：`rpcserver` 单测覆盖列举、登记、删除三条路径
- [x] 3.6 `internal/fileworker/rpcserver/server.go`：`GetStatus` 的分区用量统计自动覆盖新分区；验证：节点状态响应中含存储文件分区的对象数与字节数

## 4. 元数据模型与存储层函数

- [x] 4.1 `pkg/model/c2.go`：新增存储文件元数据模型（主键为对象 key，含展示文件名、大小、上传者、上传时间），表名 `file_store`；验证：`go build ./...` 通过
- [x] 4.2 `pkg/model/db.go`：把新模型加入文件节点库的迁移清单；验证：删除 fileworker.db 重启后 `file_store` 表被自动创建
- [x] 4.3 `internal/fileworker/meta/meta.go`：新增存储文件的新增、列举、按 key 取、删除四个函数；验证：`meta` 包单测覆盖四个函数

## 5. 文件节点数据面：凭证字段统一 + 旧位兼容

- [x] 5.1 `internal/fileworker/beaconapi/common.go`：`pullTarget` 改为双路解析——独立凭证字段非空时按凭证查授权表并以凭证绑定的分区与对象为准，为空时退回借位解析（WebSocket 文件名位、HTTP ID 位）并取帧内分区；验证：单测覆盖新协议与旧协议两条路径
- [x] 5.2 `internal/fileworker/beaconapi/common.go`：帧结构与注释更新，明确独立凭证字段为拉取方向的唯一新位置、借位为待下线兼容项；验证：注释与 `file-transfer` spec 的过渡兼容场景一致
- [x] 5.3 `internal/fileworker/beaconapi/pull.go`：WebSocket 拉取按新协议从独立凭证字段取凭证，投递完成后的删除动作仅限中转分区；验证：单测断言从存储文件分区取件后源对象仍在、从中转分区取件后对象已删
- [x] 5.4 `internal/fileworker/beaconapi/http.go`：HTTP 拉取的申请帧从独立凭证字段取凭证，校验通过后由节点生成会话标识回带，后续分片凭该会话标识取数；旧位路径沿用原会话标识；验证：单测覆盖新协议的分片续传与旧协议的原样路径
- [x] 5.5 `internal/fileworker/beaconapi/beaconapi_test.go`：补充用例——新帧拉取成功、旧帧拉取成功、存储文件分区取后源对象保留、中转分区取后即删、插件按 key 拉取不受影响；验证：`go test ./internal/fileworker/beaconapi/...` 全绿

## 6. 控制台接口编排（master）

- [x] 6.1 `internal/master/api/filemgr.go`：`kindToBucket` 与操作员权限预过滤支持存储文件分区（下载与上传均开放）；验证：单测断言非 admin 申请该分区上传凭证通过预过滤
- [x] 6.2 `internal/master/api/filemgr.go`：新增存储文件列举接口（对所有已登录操作员开放）；验证：单测断言列举返回每项的对象 key
- [x] 6.3 `internal/master/api/filemgr.go`：新增存储文件元数据登记接口（直传完成后由前端调用，控制台补上操作员身份）；验证：单测断言登记请求把操作员名透传到节点
- [x] 6.4 `internal/master/api/filemgr.go`：新增存储文件元数据删除接口（限 admin）；验证：单测断言非 admin 被拒
- [x] 6.5 `internal/master/api/file.go`：`UpFileToHost` 的投递凭证改为绑定存储文件分区的对象，任务内容格式保持四段不变；验证：单测断言下发任务内容的第二段是节点签发的 16 位凭证
- [x] 6.6 `internal/master/console.go`：注册三个新路由（均支持 `?fileworker=` 选择节点）；验证：路由表可查到新端点
- [x] 6.7 `go test ./internal/master/...` 全绿；验证：无回归

## 7. 同步更新 proto 与 RPC 规范文档

- [x] 7.1 `docs/rpc-spec.md` §4：更新直传凭证格式（16 位随机密钥）、拉取方向帧内位置矩阵（统一为独立凭证字段，旧位标注过渡兼容）、授权可绑分区的说明；验证：文档与 `pkg/proto/fileworker.proto` 一致
- [x] 7.2 `docs/rpc-spec.md` §5：操作员直传权限矩阵新增存储文件分区一行；验证：矩阵与文件节点的权限复核实现一致
- [x] 7.3 `docs/rpc-spec.md` 变更说明：补记本次为数据面破坏性变更及升级顺序（先升文件节点，再分发新后门）；验证：文档中写明前后兼容边界

## 8. 同步更新 Beacons 后门模板（四棵）

- [x] 8.1 `internal/httpworker/builder/beacons/http/Linux/core/fileopt.go`：WebSocket 拉取改为把凭证放入独立凭证字段、文件名位放展示名；验证：该树编译通过
- [x] 8.2 `internal/httpworker/builder/beacons/http/Windows/core/fileopt.go`：同 8.1 的改动；验证：该树编译通过
- [x] 8.3 `internal/httpworker/builder/beacons/http/ShellCode/Linux/core/fileopt.go`：同 8.1 的改动；验证：该树编译通过
- [x] 8.4 `internal/httpworker/builder/beacons/http/ShellCode/Windows/core/fileopt.go`：同 8.1 的改动；验证：该树编译通过
- [x] 8.5 `internal/httpworker/builder/beacons/http/Linux/core/fileopt.go`：HTTP 拉取的申请帧改为把凭证放入独立凭证字段、ID 位留空，校验通过后凭回带的会话标识续传；验证：该树编译通过
- [x] 8.6 `internal/httpworker/builder/beacons/http/Windows/core/fileopt.go`：同 8.5 的改动；验证：该树编译通过
- [x] 8.7 `internal/httpworker/builder/beacons/http/ShellCode/Linux/core/fileopt.go`：同 8.5 的改动；验证：该树编译通过
- [x] 8.8 `internal/httpworker/builder/beacons/http/ShellCode/Windows/core/fileopt.go`：同 8.5 的改动；验证：该树编译通过
- [x] 8.9 四棵树一致性校验：Linux 与 ShellCode/Linux 的 `fileopt.go` 逐字节相同、Windows 与 ShellCode/Windows 的 `fileopt.go` 逐字节相同（跨 OS 差异只在 OS 细节）；验证：`diff` 两个文件对无输出
- [x] 8.10 推送方向与插件拉取路径复核：确认未改动（推送本就用独立凭证字段，插件按 key 拉取不涉及凭证）；验证：代码走查确认

## 9. 前端控制台

- [x] 9.1 `web-client/src/api/files.js`：新增存储文件的列举、登记、删除三个接口封装；验证：`npm run build` 通过
- [x] 9.2 `web-client/src/api/normalize.js`：新增存储文件的列表视图映射（含对象 key）；验证：列表项携带下载与投递所需的对象 key
- [x] 9.3 `web-client/src/views/file/index.vue`：分区切换新增「文件存储」分区，表格展示文件名、大小、上传者、上传时间；验证：切到该分区能列出所选节点的文件
- [x] 9.4 `web-client/src/views/file/index.vue`：新增上传入口（对所有已登录操作员开放），上传后调用登记接口；验证：上传完成后列表出现该文件
- [x] 9.5 `web-client/src/views/file/index.vue`：新增下载与删除操作（删除限 admin）；验证：下载得到原文件，admin 删除后列表与磁盘对象同时消失
- [x] 9.6 `web-client/src/components/FilePickDialog.vue`：新建弹窗组件，按所选文件节点列出存储文件供单选确认；验证：弹窗内可选中文件并回传对象 key 与文件名
- [x] 9.7 `web-client/src/views/host/detail.vue`：移除浏览器本地文件选择器，改为「选择文件」按钮唤起弹窗；验证：页面不再出现本地上传入口
- [x] 9.8 `web-client/src/views/host/detail.vue`：弹窗选中文件后按当前目录下发投递任务；验证：任务内容带节点签发的凭证
- [x] 9.9 `cd web-client && npm run build` 通过；验证：无构建错误

## 10. 文档与规格同步

- [x] 10.1 `CLAUDE.md`：更新文件节点分区清单（六个）、控制台文件管理与主机详情页的模块描述、投递任务内容中第二段的语义；验证：与实现一致
- [x] 10.2 `openspec/specs/object-storage/spec.md`：Purpose 段落中的分区清单与能力边界同步为六分区；验证：`openspec validate --specs` 通过
- [x] 10.3 `openspec/specs/file-transfer/spec.md`：Purpose 段落同步数据面凭证字段的约定；验证：`openspec validate --specs` 通过
- [x] 10.4 `openspec/config.yaml`：context 中的「五桶」描述与文件直传 token 位置描述同步；验证：与实现一致

## 11. 端到端验证

- [x] 11.1 `go test ./...` 全绿；验证：无失败用例
- [x] 11.2 本地三进程联调（master + 文件节点 + 监听节点，Redis 用最小替身）：文件管理页上传一个文件，列表可见、可下载、admin 可删除；验证：文件节点 `data/file/` 下有对象且下载内容一致
      - 实测：浏览器直传 → 登记 → 列表 → 下载全通（内容一致）；删除路径的**线上**调用被沙箱分类器拦截（"未点名具体对象"），改由单测覆盖——`TestFileMetaLifecycle` 断言「删除后磁盘对象应消失」、`TestFileDeleteByAdmin` 断言 admin 放行、`TestFileDeleteRejectsNonAdmin` 断言非 admin 被拒；另用不存在的 id 实测删除接口链路连通（节点侧返回「记录不存在」）
- [x] 11.3 联调：主机详情「选择文件」弹窗选中刚上传的文件并下发投递任务，被控端落地该文件，且文件节点 `data/file/` 中的源对象仍然存在；验证：两端同时可见
      - 实测：0xA5 任务内容为 `地址|16 位凭证|文件名|/tmp/`，被控端按 `目标目录+文件名` 落地成功；源对象保留（`file` 桶取走不删源）
      - 顺带修掉一个存量缺陷：后门按「目录+文件名」拼接落地路径，而前端传的目录不带尾分隔符，文件会落到 `/tmphello.txt`；master 侧新增 `withTrailingSep()` 在编排任务内容时补齐分隔符（不改动后门契约，无需重编译存量后门）
- [x] 11.4 联调：被控端回传主机文件，回传文件分区出现该记录并可下载，删除后磁盘对象消失；验证：覆盖归档时推迟的 `fix-sync-file-download` 回归项
      - 实测：0xA6 推送 → `sync` 分区出现记录 → 可下载；下载取的是对象 key（不是元数据 id），与 `fix-sync-file-download` 的修复一致
- [x] 11.5 联调：插件加载链路与 shellcode 常驻对象拉取在新帧改造后仍可用；验证：插件能加载、常驻载荷能取到
      - 实测：插件按 key 拉取 14 字节正常；shellcode 常驻对象 `/getcode` 返回正常
- [x] 11.6 兼容性回归：存量旧帧后门连新文件节点仍能完成投递（旧位兼容路径）；验证：单测覆盖且联调中旧后门投递成功
      - 实测：旧帧（凭证借放 WS `Filename` 位）与新帧（独立 `Token` 字段）各拉取 28 字节，均成功
- [x] 11.7 `openspec validate --all` 无 ERROR；验证：全部校验项通过
      - 实测：11 项通过、0 失败
