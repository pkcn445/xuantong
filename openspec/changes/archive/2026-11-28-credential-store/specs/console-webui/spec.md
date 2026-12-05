# console-webui Specification（Delta）

## MODIFIED Requirements

### Requirement: 文件管理按文件节点的桶组织

文件管理 MUST 先选择文件节点，再按回传、文件存储、插件、后门产物与凭据本五个逻辑分区展示列表；下载 MUST 先申请对应分区的操作员下载凭据，再由浏览器直连文件节点取回，回传文件 MUST 以对象 key（列表 path）而非元数据记录主键申请凭据；删除 MUST 只对管理员开放并在确认后调用元数据删除接口；上传 MUST 仅支持管理员上传插件包到 temp 分区并触发插件加工，以及具备权限的操作员上传文件到 file 分区；页面 MUST 展示文件节点的分区用量与节点信息；页面 MUST NOT 提供目录树、新建文件夹、重命名或任意对象上传。浏览器 MUST 以凭据请求头携带操作员凭据，MUST NOT 把它放进请求 URL 的查询串。

凭据本分区 MUST 展示元数据列表（用户名、类型、备注、使用次数、最近使用、创建人），MUST 提供新增/替换与删除入口（按 `host:danger` 档位控制可用性）：新增表单 MUST 按 kind（pw/hash/sshkey）切换输入形态（口令输入框 / 哈希输入框 / 私钥多行文本域），提交后 MUST 只提示成功与条目元数据；分区 MUST NOT 提供下载、上传文件、批量下载等任何对象级操作，MUST NOT 回显明文。

#### Scenario: 浏览回传文件

- **WHEN** 操作员选择文件节点并切换到回传分区
- **THEN** 页面列出后门回传文件的元数据，展示文件名、大小与回传时间

#### Scenario: 下载文件

- **WHEN** 操作员对某条元数据点击下载
- **THEN** 页面申请对应分区的下载凭据并从文件节点直连下载，字节流不经过 master
- **AND** 凭据以请求头承载，不出现在请求 URL 中

#### Scenario: 回传文件下载使用对象 key

- **WHEN** 操作员在回传分区点击下载
- **THEN** 页面以该记录的对象 key（列表 path）申请凭据，不以元数据记录主键代替
- **AND** 文件节点按对象 key 找到对象并返回内容

#### Scenario: 上传插件包

- **WHEN** 管理员在插件分区上传一个插件包
- **THEN** 浏览器先把插件包直传到 temp 分区，再由页面调用插件加工接口登记插件

#### Scenario: 非管理员删除

- **WHEN** 普通操作员尝试删除任一元数据
- **THEN** 页面不提供删除入口，或展示权限不足的失败提示

#### Scenario: 浏览凭据本分区

- **WHEN** 操作员选择已声明 `cred_store_v1` 的文件节点并切换到凭据本分区
- **THEN** 页面列出凭据元数据（用户名、类型、备注、使用次数、最近使用）
- **AND** 列表与详情 MUST NOT 出现任何明文秘密

#### Scenario: 新增凭据按类型切换输入

- **WHEN** 操作员在凭据本分区选择类型 sshkey
- **THEN** 表单 MUST 切换为多行私钥文本域
- **AND** 提交成功后只展示条目元数据，输入框内容即被清空

#### Scenario: 凭据本分区无对象级操作

- **WHEN** 操作员浏览凭据本分区
- **THEN** 页面 MUST NOT 提供下载、上传、批量下载入口
- **AND** 未声明 `cred_store_v1` 的节点上该分区提示「文件节点未升级（探活后生效）」

### Requirement: 横向面板的投递方式与凭据本

主机详情「横向链路」面板 MUST 提供「投递方式」选择：`manual`（现状不变）/ `psexec` / `ssh`，选项按父级平台与 caps 过滤（Windows 父级且含 `lateral_exec_psexec_v1` 才出现 psexec；Linux 父级且含 `lateral_exec_ssh_v1` 才出现 ssh）。自动投递时 MUST 提供凭据输入（即用即弃，提示「不保存在任何位置」）或从**所选文件节点**的凭据本选取（未选文件节点或节点未声明 `cred_store_v1` 时该入口降级为不可用并提示）；MUST 提供 cleanup 与 auto_start 选项。面板 MUST 内嵌「凭据本」管理子面板：按所选文件节点列出凭据元数据（id、用户名、类型、备注、创建人、最近使用），支持新增（提交后不回显明文）与删除；kind 非 `pw` 的条目 MUST 在选取时标注「暂不支持投递消费」。

#### Scenario: 投递方式按能力过滤

- **WHEN** 父级为 Windows 且 caps 含 `lateral_exec_psexec_v1`
- **THEN** 投递方式下拉 MUST 出现 psexec 选项
- **AND** ssh 选项 MUST NOT 出现

#### Scenario: 凭据本降级提示

- **WHEN** 所选文件节点未声明 `cred_store_v1` 或未选择文件节点
- **THEN** 凭据本入口 MUST 显示不可用与「文件节点未升级（探活后生效）」提示
- **AND** 即用即弃的内联凭据输入 MUST 仍可用
