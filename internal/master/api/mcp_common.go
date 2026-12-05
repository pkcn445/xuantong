package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/mcp"
	"xuantong/sdk/workersdk"
)

// ---------- 控制台 handler 复用 ----------

// callInternal 构造内嵌 gin 上下文调用既有 handler，并把响应转成工具结果。
//
// 默认只保留 message + data 两个顶层字段：控制台响应里还可能有 token、WS 地址
// 等敏感字段，整包透传会把它们带进 MCP 响应。需要额外顶层字段的工具必须用
// callInternalFields 显式声明白名单。
func (h *Handler) callInternal(caller mcp.Caller, handler gin.HandlerFunc, path string, query url.Values, body interface{}) (map[string]interface{}, error) {
	return h.callInternalFields(caller, handler, path, query, body)
}

// callInternalFields 在 callInternal 基础上按白名单保留额外的顶层字段。
//
// 白名单是「控制台响应的顶层字段名」，例如任务标识 task_id、进程 v2 的
// format/process_json/process_at。响应里没有的字段直接跳过。
func (h *Handler) callInternalFields(caller mcp.Caller, handler gin.HandlerFunc, path string, query url.Values, body interface{}, extra ...string) (map[string]interface{}, error) {
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("参数编码失败：%w", err)
		}
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	target := path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	c.Request = httptest.NewRequest(http.MethodPost, target, bytes.NewReader(raw))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", caller.Username)
	c.Set("role", "")
	c.Set(permContextKey, caller.Perms)
	handler(c)
	return parseInternalResponse(w.Body.Bytes(), extra...)
}

// parseInternalResponse 解析控制台响应：保留 message + data，并按白名单保留额外字段。
func parseInternalResponse(raw []byte, extra ...string) (map[string]interface{}, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("内部响应解析失败")
	}
	code := 0
	if v, ok := fields["code"]; ok {
		_ = json.Unmarshal(v, &code)
	}
	if code != 200 {
		msg := ""
		if v, ok := fields["message"]; ok {
			_ = json.Unmarshal(v, &msg)
		}
		msg = strings.TrimSpace(msg)
		if msg == "" {
			msg = "操作失败"
		}
		return nil, fmt.Errorf("%s", msg)
	}
	out := map[string]interface{}{}
	if v, ok := fields["message"]; ok {
		var msg string
		if err := json.Unmarshal(v, &msg); err == nil {
			out["message"] = msg
		}
	}
	if v, ok := fields["data"]; ok && string(v) != "null" && string(v) != `""` {
		out["data"] = v
	}
	for _, name := range extra {
		name = strings.TrimSpace(name)
		if name == "" || name == "message" || name == "data" {
			continue
		}
		v, ok := fields[name]
		if !ok {
			continue
		}
		out[name] = decodeJSONValue(v)
	}
	return out, nil
}

// decodeJSONValue 把一段 JSON 文本解成 Go 值（数字用 json.Number 保持精度）。
func decodeJSONValue(raw json.RawMessage) interface{} {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v interface{}
	if err := dec.Decode(&v); err != nil {
		return string(raw)
	}
	return v
}

// ---------- 分页助手 ----------

// limitDataList 对 handler 返回的 data 数组做条数裁剪（任务日志等长列表）。
//
// 既有行为：超出上限时截断并回带 total 与 truncated。
func limitDataList(res map[string]interface{}, limit int) map[string]interface{} {
	if limit <= 0 {
		limit = 50
	}
	list, ok := dataListOf(res)
	if !ok {
		return res
	}
	if len(list) > limit {
		res["total"] = len(list)
		res["data"] = list[:limit]
		res["truncated"] = true
	}
	return res
}

// paginateDataList 对 data 数组分页：offset/limit 以条目为单位。
//
// paged 为真时额外回带 next_offset 与 truncated（未传分页参数时保持既有响应形状）。
func paginateDataList(res map[string]interface{}, offset, limit int, paged bool) map[string]interface{} {
	list, ok := dataListOf(res)
	if !ok {
		return res
	}
	total := len(list)
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	page := list[offset:]
	if limit > 0 && len(page) > limit {
		page = page[:limit]
		res["total"] = total
		res["truncated"] = true
	} else if paged {
		res["truncated"] = false
	}
	res["data"] = page
	if paged {
		res["next_offset"] = offset + len(page)
	}
	return res
}

// dataListOf 取出响应里的 data 数组。
func dataListOf(res map[string]interface{}) ([]json.RawMessage, bool) {
	raw, ok := res["data"].(json.RawMessage)
	if !ok {
		return nil, false
	}
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, false
	}
	return list, true
}

// paginateText 对文本分片：offset/limit 以字符（rune）计数为单位，
// 保证多字节字符不会被截半。
func paginateText(s string, offset, limit int) (string, int, bool) {
	runes := []rune(s)
	if offset < 0 {
		offset = 0
	}
	if offset > len(runes) {
		offset = len(runes)
	}
	rest := runes[offset:]
	if limit > 0 && len(rest) > limit {
		return string(rest[:limit]), offset + limit, true
	}
	return string(rest), offset + len(rest), false
}

// ---------- 参数助手 ----------

func paramSchema(props map[string]workersdk.CapabilityParamProperty, required ...string) workersdk.CapabilityParamSchema {
	return workersdk.CapabilityParamSchema{Type: "object", Properties: props, Required: required}
}

// strProp / intProp / boolProp / enumProp 是参数声明的简写，减少长工具表里的噪声。
func strProp(desc string) workersdk.CapabilityParamProperty {
	return workersdk.CapabilityParamProperty{Type: "string", Description: desc}
}

func intProp(desc string) workersdk.CapabilityParamProperty {
	return workersdk.CapabilityParamProperty{Type: "integer", Description: desc}
}

func boolProp(desc string) workersdk.CapabilityParamProperty {
	return workersdk.CapabilityParamProperty{Type: "boolean", Description: desc}
}

func enumProp(desc string, enum ...string) workersdk.CapabilityParamProperty {
	return workersdk.CapabilityParamProperty{Type: "string", Description: desc, Enum: enum}
}

// withPaging 给列表类工具补上统一的分页参数。
func withPaging(props map[string]workersdk.CapabilityParamProperty) map[string]workersdk.CapabilityParamProperty {
	props["offset"] = intProp("分页偏移（按条计，缺省 0）")
	props["limit"] = intProp("每页条数（缺省 100）")
	return props
}

// paginateWithDefault 按 offset/limit 对 data 数组分页，缺省每页 defaultLimit 条。
//
// 新工具没有历史响应形状包袱，统一回带 next_offset/truncated，便于调用方翻页。
func paginateWithDefault(res map[string]interface{}, args mcp.Args, defaultLimit int64) map[string]interface{} {
	return paginateDataList(res, int(argInt(args, "offset")),
		int(argIntDefault(args, "limit", defaultLimit)), true)
}

// stripDataFields 从 data 数组的每个对象里删除指定字段。
//
// 控制台响应里可能带浏览器用不到、但不应扩散给 AI 的敏感字段（例如用户列表的
// 口令密文），工具层按需剔除，不改变控制台行为。
func stripDataFields(res map[string]interface{}, fields ...string) map[string]interface{} {
	raw, ok := res["data"].(json.RawMessage)
	if !ok {
		return res
	}
	var list []map[string]interface{}
	if err := json.Unmarshal(raw, &list); err != nil {
		return res
	}
	for _, item := range list {
		for _, field := range fields {
			delete(item, field)
		}
	}
	if encoded, err := json.Marshal(list); err == nil {
		res["data"] = json.RawMessage(encoded)
	}
	return res
}

// argStringSlice 读取字符串数组参数（元素非字符串时忽略）。
func argStringSlice(args mcp.Args, key string) []string {
	raw, ok := args[key].([]interface{})
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

func argString(args mcp.Args, key string) string {
	v, _ := args[key].(string)
	return strings.TrimSpace(v)
}

// stringSliceArg 把 JSON 数组参数转成字符串切片：元素必须是字符串，空白项
// 保留（由校验层决定是否忽略）。返回的切片非 nil，空数组序列化为 [] 而非 null。
func stringSliceArg(raw interface{}) ([]string, error) {
	items, ok := raw.([]interface{})
	if !ok {
		return nil, fmt.Errorf("参数必须是字符串数组")
	}
	out := make([]string, 0, len(items))
	for i, item := range items {
		s, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("数组第 %d 项必须是字符串", i+1)
		}
		out = append(out, strings.TrimSpace(s))
	}
	return out, nil
}

func argInt(args mcp.Args, key string) int64 {
	switch v := args[key].(type) {
	case float64:
		return int64(v)
	case int:
		return int64(v)
	case int32:
		return int64(v)
	case int64:
		return v
	case json.Number:
		i, _ := v.Int64()
		return i
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return n
	}
	return 0
}

func argIntDefault(args mcp.Args, key string, def int64) int64 {
	if _, ok := args[key]; !ok {
		return def
	}
	return argInt(args, key)
}

// argBool 读取布尔参数。
func argBool(args mcp.Args, key string) bool {
	switch v := args[key].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(strings.TrimSpace(v), "true")
	}
	return false
}

// sortedPerms 把权限点集合按字典序排成清单（铸发直传凭证时随请求下发）。
func sortedPerms(perms map[string]bool) []string {
	keys := make([]string, 0, len(perms))
	for k, ok := range perms {
		if ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// fileQueryOf 构造文件节点选择参数。
func fileQueryOf(name string) url.Values {
	q := url.Values{}
	if name != "" {
		q.Set("fileworker", name)
	}
	return q
}

// uploadObject 把字节流分片直传到文件节点数据面。
//
// 凭据只经 X-VB-Cred 请求头传递，不出现在 URL 里（查询串会被日志与历史留存）。
func uploadObject(ctx context.Context, apiAddr, credential string, data []byte) error {
	if apiAddr == "" || credential == "" {
		return fmt.Errorf("文件节点授权信息不完整")
	}
	endpoint := strings.TrimRight(apiAddr, "/") + "/api/v1/object"
	const chunkSize = 1 << 20
	for index := 0; index*chunkSize < len(data) || index == 0; index++ {
		start := index * chunkSize
		end := start + chunkSize
		if end > len(data) {
			end = len(data)
		}
		if err := uploadChunk(ctx, endpoint, credential, data[start:end], index); err != nil {
			return err
		}
		if end == len(data) && len(data) > 0 {
			break
		}
	}
	return nil
}

func uploadChunk(ctx context.Context, endpoint, credential string, chunk []byte, index int) error {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", "chunk")
	if err != nil {
		return err
	}
	if _, err := part.Write(chunk); err != nil {
		return err
	}
	if err := mw.WriteField("index", strconv.Itoa(index)); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set(credHeader, credential)
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("上传文件失败：%w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("上传文件失败（HTTP %d）：%s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}
