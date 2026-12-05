package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"xuantong/internal/master/mcp"
	"xuantong/internal/master/registry"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// maxInlineFileBytes 是 Base64 内联上传的单文件上限。
//
// MCP 端点整体请求体限 4 MiB，Base64 膨胀约 4/3，这里留出余量。
const maxInlineFileBytes = 3 << 20

// fileMcpTools 返回文件节点对象类 MCP 工具。
//
// 文件读写一律复用既有的授权链：master 预过滤 + 文件节点 operatorPolicy 独立复核，
// 不新增 token 机制，也不改桶权限矩阵。字节流始终直连文件节点，不经 master。
func (h *Handler) fileMcpTools() []*mcp.Op {
	return []*mcp.Op{
		{
			ID: "file.store.list", Title: "列出文件存储区",
			Description: "列出 file 桶（操作员持久文件）的元数据。只读操作。",
			Category:    "文件管理", Risk: workersdk.RiskSafe, PermKey: PermFileView,
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node": {Type: "string", Description: "文件管理节点名（缺省取最早添加）"},
			}),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.FileStoreList, "/api/v1/c2/filelist", fileQueryOf(argString(args, "file_node")), nil)
			},
		},
		{
			ID: "file.sync.list", Title: "列出主机回传文件",
			Description: "列出 sync 桶（从主机回传的文件）的元数据。只读操作。",
			Category:    "文件管理", Risk: workersdk.RiskSafe, PermKey: PermFileView,
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node": {Type: "string", Description: "文件管理节点名（缺省取最早添加）"},
			}),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.SyncList, "/api/v1/c2/syncfilelist", fileQueryOf(argString(args, "file_node")), nil)
			},
		},
		{
			ID: "file.curlkey.create", Title: "申请临时上传凭证",
			Description: "给「只有 curl 的目标机」申请一把 16 位一次性上传凭证，返回可直接执行的 curl 命令；目标机用它把文件推到文件节点，文件落回传分区（与被控端回传的文件同构）。凭证受理一次即失效，凭证本体只在本次响应里出现，不入日志与审批记录。",
			Category:    "文件管理", Risk: workersdk.RiskNormal, PermKey: PermFileOp,
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node":   {Type: "string", Description: "文件管理节点名（缺省取最早添加）"},
				"ttl_seconds": {Type: "integer", Description: "凭证有效期秒数（0 取节点配置，范围 60-3600）"},
			}),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.CurlKeyCreate, "/api/v1/c2/curlkey/create",
					fileQueryOf(argString(args, "file_node")), map[string]interface{}{
						"fileworker":  argString(args, "file_node"),
						"ttl_seconds": argInt(args, "ttl_seconds"),
					})
			},
		},
		{
			ID: "file.curlkey.list", Title: "列出临时上传凭证",
			Description: "列出文件节点上存活的临时上传凭证（标识、申请人、创建时间、到期时间与状态）。只回元数据，永不回显凭证本体。只读操作。",
			Category:    "文件管理", Risk: workersdk.RiskSafe, PermKey: PermFileView,
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node": {Type: "string", Description: "文件管理节点名（缺省取最早添加）"},
			}),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.CurlKeyList, "/api/v1/c2/curlkey/list",
					fileQueryOf(argString(args, "file_node")), map[string]interface{}{
						"fileworker": argString(args, "file_node"),
					})
			},
		},
		{
			ID: "file.curlkey.revoke", Title: "撤销临时上传凭证",
			Description: "按凭证标识撤销一把尚未使用的临时上传凭证，撤销后立即不可用；已被用掉的凭证撤销失败。",
			Category:    "文件管理", Risk: workersdk.RiskNormal, PermKey: PermFileOp,
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node": {Type: "string", Description: "文件管理节点名（缺省取最早添加）"},
				"key_id":    {Type: "string", Description: "凭证标识（file.curlkey.list 返回的 key_id）"},
			}, "key_id"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.CurlKeyRevoke, "/api/v1/c2/curlkey/revoke",
					fileQueryOf(argString(args, "file_node")), map[string]interface{}{
						"fileworker": argString(args, "file_node"),
						"key_id":     argString(args, "key_id"),
					})
			},
		},
		{
			ID: "file.cred.list", Title: "列出凭据本",
			Description: "列出文件节点凭据本的元数据（用户名、类型、备注、创建人、使用次数与最近使用）；不含明文与密文。只读操作。",
			Category:    "文件管理", Risk: workersdk.RiskSafe, PermKey: PermHostView,
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node": {Type: "string", Description: "文件管理节点名"},
			}),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.CredList, "/api/v1/c2/cred/list", fileQueryOf(argString(args, "file_node")), map[string]interface{}{
					"fileworker": argString(args, "file_node"),
				})
			},
		},
		{
			ID: "file.cred.get", Title: "读取凭据明文",
			Description: "按凭据 id 取回文件节点凭据本里的一条凭据明文（口令/哈希/私钥），用于把凭据内容交给后续操作（如横向投递）。明文只在本次响应里出现，不入日志与审批记录。",
			Category:    "文件管理", Risk: workersdk.RiskNormal, PermKey: PermHostDanger,
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node": {Type: "string", Description: "文件管理节点名"},
				"id":        {Type: "string", Description: "凭据 id（file.cred.list 返回的 id）"},
			}, "id"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.CredGet, "/api/v1/c2/cred/get", fileQueryOf(argString(args, "file_node")), map[string]interface{}{
					"fileworker": argString(args, "file_node"),
					"id":         argString(args, "id"),
				})
			},
		},
		{
			ID: "file.cred.put", Title: "保存凭据",
			Description: "在文件节点凭据本新增或替换一条凭据（密文落节点本地 cred 分区）。响应只回 id，不回显明文（需要时用 file.cred.get 取回）。需要人工审批。",
			Category:    "文件管理", Risk: workersdk.RiskDangerous, PermKey: PermHostDanger,
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node": {Type: "string", Description: "文件管理节点名"},
				"id":        {Type: "string", Description: "凭据 id（可空=新建，非空=替换）"},
				"username":  {Type: "string", Description: "用户名（含域前缀）"},
				"kind":      {Type: "string", Description: "凭据类型", Enum: []string{"pw", "hash", "sshkey"}},
				"secret":    {Type: "string", Description: "明文凭据材料（提交后可用 file.cred.get 按需取回）"},
				"remark":    {Type: "string", Description: "备注（可空）"},
			}, "username", "secret"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.CredPut, "/api/v1/c2/cred/put", nil, map[string]interface{}{
					"fileworker": argString(args, "file_node"),
					"id":         argString(args, "id"),
					"username":   argString(args, "username"),
					"kind":       argString(args, "kind"),
					"secret":     argString(args, "secret"),
					"remark":     argString(args, "remark"),
				})
			},
		},
		{
			ID: "file.cred.del", Title: "删除凭据",
			Description: "删除文件节点凭据本里的一条凭据（幂等）。需要人工审批。",
			Category:    "文件管理", Risk: workersdk.RiskDangerous, PermKey: PermHostDanger,
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node": {Type: "string", Description: "文件管理节点名"},
				"id":        {Type: "string", Description: "凭据 id"},
			}, "id"),
			Executor: func(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
				return h.callInternal(caller, h.CredDel, "/api/v1/c2/cred/del", nil, map[string]interface{}{
					"fileworker": argString(args, "file_node"),
					"id":         argString(args, "id"),
				})
			},
		},
		{
			ID: "file.meta.delete", Title: "删除文件库对象元数据",
			Description: "删除指定分区的元数据与字节内容。不可恢复，MCP 调用需人工审批。",
			Category:    "文件管理", Risk: workersdk.RiskDangerous, PermKey: PermFileDanger,
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node": {Type: "string", Description: "文件管理节点名"},
				"bucket":    {Type: "string", Description: "分区", Enum: []string{"sync", "file", "plugin", "trojan"}},
				"id":        {Type: "string", Description: "元数据记录 id"},
			}, "file_node", "bucket", "id"),
			Executor: h.mcpDeleteFileMeta,
		},
		{
			ID: "file.store.upload", Title: "上传文件到文件存储区",
			Description: "把小文件（Base64，≤3 MiB）上传到文件节点的 file 分区并登记元数据，上传后可经 host.file.dispatch 重复投递到主机。",
			Category:    "文件管理", Risk: workersdk.RiskNormal, PermKey: PermFileOp,
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node":      {Type: "string", Description: "文件管理节点名（缺省取最早添加）"},
				"filename":       {Type: "string", Description: "文件名"},
				"content_base64": {Type: "string", Description: "文件内容的 Base64（≤3 MiB）"},
			}, "filename", "content_base64"),
			Executor: h.mcpStoreUpload,
		},
		{
			ID: "file.store.register", Title: "登记已直传的文件对象",
			Description: "把已直传到 file 分区的对象登记进元数据（对象 key 来自 file.object.grant 的 push 授权）。",
			Category:    "文件管理", Risk: workersdk.RiskNormal, PermKey: PermFileOp,
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node":  {Type: "string", Description: "文件管理节点名（缺省取最早添加）"},
				"object_key": {Type: "string", Description: "对象 key（push 授权返回）"},
				"filename":   {Type: "string", Description: "文件名"},
			}, "object_key", "filename"),
			Executor: h.mcpStoreRegister,
		},
		{
			ID: "file.object.grant", Title: "申请文件对象直传凭证",
			Description: "按分区与对象 key 申请短时直传凭证（下载或上传），凭凭证可直连文件节点收发字节流，字节流不经 master。凭证只在本次响应里出现，不入日志与审批记录。",
			Category:    "文件管理", Risk: workersdk.RiskNormal, PermKey: PermFileOp,
			// 产物与 shellcode 桶的下载另需后门生成器的危险权限；工具层要求
			// file:op 与 implant:danger 同时具备，实际矩阵仍由 master 预过滤
			// 与文件节点 operatorPolicy 按「桶 + 方向」逐次判定。
			ExtraPerms:    []string{PermImplantDanger},
			RequiredKinds: []string{registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node":  {Type: "string", Description: "文件管理节点名（缺省取最早添加）"},
				"bucket":     {Type: "string", Description: "分区", Enum: []string{"sync", "file", "temp", "plugin", "trojan", "shellcode"}},
				"object_key": {Type: "string", Description: "对象 key（下载时必填）"},
				"direction":  {Type: "string", Description: "方向", Enum: []string{"pull", "push"}},
				"filename":   {Type: "string", Description: "上传文件名（push 时必填）"},
			}, "bucket", "direction"),
			Executor: h.mcpFileGrant,
		},
		{
			ID: "host.file.dispatch", Title: "把文件库对象投递到主机",
			Description: "把文件存储区（file 分区）里已登记的对象投递到受控主机（0xA5）；文件字节流由后门直连文件节点取，不经 master。",
			Category:    "文件管理", Risk: workersdk.RiskNormal, PermKey: PermHostOp,
			// 投递取件走 file 桶的 PULL 凭证，文件节点按 capabilities 复核 file:op。
			ExtraPerms:    []string{PermFileOp},
			RequiredKinds: []string{registry.KindListener, registry.KindFile},
			Params: paramSchema(map[string]workersdk.CapabilityParamProperty{
				"file_node":  {Type: "string", Description: "文件管理节点名（缺省取最早添加）"},
				"object_key": {Type: "string", Description: "文件存储区对象 key（file.store.list 的 path/id）"},
				"host_id":    {Type: "string", Description: "主机标识"},
				"target_dir": {Type: "string", Description: "目标目录"},
				"filename":   {Type: "string", Description: "落地文件名（缺省取元数据里的文件名）"},
			}, "object_key", "host_id", "target_dir"),
			Executor: h.mcpDispatchFile,
		},
	}
}

// ---------- 文件对象闭环的执行器 ----------

// mcpStoreUpload 把 Base64 内容上传到 file 分区并登记元数据，返回对象 key。
func (h *Handler) mcpStoreUpload(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
	filename, err := hostFileName(argString(args, "filename"))
	if err != nil {
		return nil, fmt.Errorf("filename 无效：%w", err)
	}
	content := argString(args, "content_base64")
	if content == "" {
		return nil, fmt.Errorf("content_base64 为必填")
	}
	data, err := base64.StdEncoding.DecodeString(content)
	if err != nil {
		return nil, fmt.Errorf("content_base64 不是合法的 Base64")
	}
	if len(data) > maxInlineFileBytes {
		return nil, fmt.Errorf("文件内容超过 3 MiB（受 MCP 4 MiB 请求体限制）")
	}
	fileNode := argString(args, "file_node")
	key, err := h.storeFileObject(ctx, caller, fileNode, filename, data)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"bucket":     bucketFile,
		"object_key": key,
		"filename":   filename,
		"size":       len(data),
		"message":    "上传并登记成功",
	}, nil
}

// mcpStoreRegister 登记一个已直传到 file 分区的对象。
//
// 对象 key 由文件节点在 push 授权时生成，调用方不能自行指定。
func (h *Handler) mcpStoreRegister(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
	objectKey := argString(args, "object_key")
	filename, err := hostFileName(argString(args, "filename"))
	if err != nil {
		return nil, fmt.Errorf("filename 无效：%w", err)
	}
	if objectKey == "" {
		return nil, fmt.Errorf("object_key 为必填")
	}
	fileNode := argString(args, "file_node")
	if _, err := h.callInternal(caller, h.FileRegister, "/api/v1/c2/fileinfo", fileQueryOf(fileNode), map[string]interface{}{
		"filetime": objectKey, "filename": filename,
	}); err != nil {
		return nil, fmt.Errorf("登记文件元数据失败：%w", err)
	}
	return map[string]interface{}{
		"bucket":     bucketFile,
		"object_key": objectKey,
		"filename":   filename,
		"message":    "登记成功",
	}, nil
}

// mcpFileGrant 申请文件对象的直传凭证。
//
// 桶与方向的权限矩阵在此预过滤一次，文件节点收到授权请求时再独立复核一次；
// 凭证只在本次响应里回带，不写日志、不进审批记录。
func (h *Handler) mcpFileGrant(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
	bucket := argString(args, "bucket")
	direction := argString(args, "direction")
	objectKey := argString(args, "object_key")
	filename := ""
	if raw := argString(args, "filename"); raw != "" {
		name, err := hostFileName(raw)
		if err != nil {
			return nil, fmt.Errorf("filename 无效：%w", err)
		}
		filename = name
	}
	if bucket == "" || direction == "" {
		return nil, fmt.Errorf("bucket 与 direction 均为必填")
	}
	if direction != "pull" && direction != "push" {
		return nil, fmt.Errorf("direction 只能是 pull 或 push")
	}
	if !operatorGrantAllowed(bucket, direction, caller.Perms) {
		return nil, fmt.Errorf("无权访问该分区或方向（%s/%s）", bucket, direction)
	}
	if direction == "pull" && objectKey == "" {
		return nil, fmt.Errorf("下载方向必须给出 object_key")
	}
	if direction == "push" && filename == "" {
		return nil, fmt.Errorf("上传方向必须给出 filename")
	}
	fileNode := argString(args, "file_node")
	res, err := h.callInternal(caller, h.FileGrant, "/api/v1/c2/filegrant", fileQueryOf(fileNode), map[string]interface{}{
		"kind": bucket, "direction": direction, "id": objectKey, "filename": filename,
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// mcpDispatchFile 把文件存储区里已登记的对象投递到主机。
//
// 任务下发失败时文件记录保留，对象 key 随失败原因一起回带，便于重新投递。
func (h *Handler) mcpDispatchFile(ctx context.Context, caller mcp.Caller, args mcp.Args) (map[string]interface{}, error) {
	hostID := argString(args, "host_id")
	objectKey := argString(args, "object_key")
	targetDir := argString(args, "target_dir")
	if hostID == "" || objectKey == "" || targetDir == "" {
		return nil, fmt.Errorf("object_key、host_id 与 target_dir 均为必填")
	}
	fileNode := argString(args, "file_node")
	filename := ""
	if raw := argString(args, "filename"); raw != "" {
		name, err := hostFileName(raw)
		if err != nil {
			return nil, fmt.Errorf("filename 无效：%w", err)
		}
		filename = name
	}
	if filename == "" {
		name, err := h.lookupStoreFilename(caller, fileNode, objectKey)
		if err != nil {
			return nil, err
		}
		filename, err = hostFileName(name)
		if err != nil {
			return nil, fmt.Errorf("文件存储区里的文件名无效：%w", err)
		}
	}
	return h.dispatchFileToHost(caller, fileNode, objectKey, hostID, targetDir, filename)
}

// storeFileObject 把字节流写入文件节点的 file 分区并登记元数据，返回对象 key。
//
// 登记失败时删除已传对象做补偿，不在存储里留孤儿对象。
func (h *Handler) storeFileObject(ctx context.Context, caller mcp.Caller, fileNode, filename string, data []byte) (string, error) {
	// ① 铸发 file 分区的 PUSH 凭证（worker 侧按 capabilities 独立复核）。
	fakeCtx := h.internalContext(caller, fileQueryOf(fileNode))
	gr, err := h.grantOperator(fakeCtx, &pb.GrantOperatorAccessReq{
		Username: caller.Username, Bucket: bucketFile,
		Direction: pb.TransferDirection_TRANSFER_PUSH, Filename: filename,
		// 与控制台申请同口径的有效期：操作员面支持断点续传，凭证要活得
		// 比一次完整的大文件收发长。
		TtlSeconds:   operatorCredentialTTL,
		Capabilities: sortedPerms(caller.Perms), UseCapabilities: true,
	})
	if err != nil {
		return "", fmt.Errorf("文件节点授权失败：%w", err)
	}
	// ② 直传字节流到文件节点（1 MiB 分片）。
	if err := uploadObject(ctx, gr.ApiAddr, gr.Credential, data); err != nil {
		return "", err
	}
	// ③ 登记元数据：登记失败则删除已传对象做补偿。
	if _, err := h.callInternal(caller, h.FileRegister, "/api/v1/c2/fileinfo", fileQueryOf(fileNode), map[string]interface{}{
		"filetime": gr.ObjectKey, "filename": filename,
	}); err != nil {
		h.deleteFileObject(caller, fileNode, bucketFile, gr.ObjectKey)
		return "", fmt.Errorf("登记文件元数据失败（已回滚已传对象）：%w", err)
	}
	return gr.ObjectKey, nil
}

// dispatchFileToHost 复用投递编排（0xA5）：文件节点铸发 PULL 凭证，后门直连取件。
//
// 任务下发失败时文件记录保留，对象 key 随失败原因一起回带，便于重新投递。
func (h *Handler) dispatchFileToHost(caller mcp.Caller, fileNode, objectKey, hostID, targetDir, filename string) (map[string]interface{}, error) {
	res, err := h.callInternalFields(caller, h.UpFileToHost, "/api/v1/c2/uploadtohost", fileQueryOf(fileNode), map[string]interface{}{
		"id": hostID, "target_path": targetDir, "filename": filename, "filetime": objectKey,
	}, "task_id")
	if err != nil {
		return nil, fmt.Errorf("投递失败（对象 %s 已保留在文件存储区，可用 host.file.dispatch 重新投递）：%w", objectKey, err)
	}
	out := taskResult(res)
	out["object_key"] = objectKey
	out["filename"] = filename
	return out, nil
}

// lookupStoreFilename 按对象 key 查文件存储区里的文件名。
func (h *Handler) lookupStoreFilename(caller mcp.Caller, fileNode, objectKey string) (string, error) {
	res, err := h.callInternal(caller, h.FileStoreList, "/api/v1/c2/filelist", fileQueryOf(fileNode), nil)
	if err != nil {
		return "", err
	}
	list, ok := dataListOf(res)
	if !ok {
		return "", fmt.Errorf("未找到对象 %s", objectKey)
	}
	for _, item := range list {
		var rec struct {
			Id       string `json:"id"`
			Filename string `json:"filename"`
			Path     string `json:"path"`
		}
		if err := json.Unmarshal(item, &rec); err != nil {
			continue
		}
		if rec.Id == objectKey || rec.Path == objectKey {
			return rec.Filename, nil
		}
	}
	return "", fmt.Errorf("未找到对象 %s", objectKey)
}

// deleteFileObject 删除文件节点上的一个对象（登记失败时的补偿路径）。
func (h *Handler) deleteFileObject(caller mcp.Caller, fileNode, bucket, key string) {
	if key == "" {
		return
	}
	fakeCtx := h.internalContext(caller, fileQueryOf(fileNode))
	_ = h.callFile(fakeCtx, func(client pb.FileWorkerServiceClient) error {
		_, err := client.DeleteObject(fakeCtx.Request.Context(), &pb.DeleteObjectReq{Bucket: bucket, Key: key})
		return err
	})
}
