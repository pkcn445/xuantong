package pluginsdk

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Pack encodes values according to the manifest in CS bof_pack order:
// i=int32 LE, s=int16 LE, z=NUL-terminated string, Z=uint32 length + string,
// b=uint32 length + raw bytes decoded from hex.
func Pack(m *Manifest, values map[string]any) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("BOF manifest 为空")
	}
	if err := m.Normalize(); err != nil {
		return nil, err
	}
	known := make(map[string]bool, len(m.Args))
	for _, a := range m.Args {
		known[a.Name] = true
	}
	for k := range values {
		if !known[k] {
			return nil, fmt.Errorf("未知 BOF 参数 %q", k)
		}
	}
	var buf bytes.Buffer
	for _, a := range m.Args {
		v, ok := values[a.Name]
		if !ok || v == nil {
			if a.Required {
				return nil, fmt.Errorf("缺少必填 BOF 参数 %q", a.Name)
			}
			if a.Default != nil {
				v = a.Default
			}
		}
		enc, err := encodeArg(a, v)
		if err != nil {
			return nil, fmt.Errorf("参数 %q: %w", a.Name, err)
		}
		if buf.Len()+len(enc) > MaxPackedSize {
			return nil, fmt.Errorf("BOF 参数总长超过 1 MiB")
		}
		buf.Write(enc)
	}
	return buf.Bytes(), nil
}

func encodeArg(a Arg, v any) ([]byte, error) {
	switch a.Type {
	case "i":
		n, err := toInt64(v)
		if err != nil {
			return nil, err
		}
		if n < math.MinInt32 || n > math.MaxInt32 {
			return nil, fmt.Errorf("整数超出 int32 范围")
		}
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(int32(n)))
		return b[:], nil
	case "s":
		n, err := toInt64(v)
		if err != nil {
			return nil, err
		}
		if n < math.MinInt16 || n > math.MaxInt16 {
			return nil, fmt.Errorf("整数超出 int16 范围")
		}
		var b [2]byte
		binary.LittleEndian.PutUint16(b[:], uint16(int16(n)))
		return b[:], nil
	case "z":
		s, err := toString(v)
		if err != nil {
			return nil, err
		}
		if strings.IndexByte(s, 0) >= 0 {
			return nil, fmt.Errorf("字符串不能包含 NUL")
		}
		if len(s) > a.MaxLen {
			return nil, fmt.Errorf("字符串超过 max_len=%d", a.MaxLen)
		}
		out := make([]byte, 0, len(s)+1)
		out = append(out, s...)
		out = append(out, 0)
		return out, nil
	case "Z":
		s, err := toString(v)
		if err != nil {
			return nil, err
		}
		if len(s) > a.MaxLen {
			return nil, fmt.Errorf("字符串超过 max_len=%d", a.MaxLen)
		}
		out := make([]byte, 4+len(s))
		binary.LittleEndian.PutUint32(out[:4], uint32(len(s)))
		copy(out[4:], s)
		return out, nil
	case "b":
		raw, err := toBytes(v)
		if err != nil {
			return nil, err
		}
		if len(raw) > a.MaxLen {
			return nil, fmt.Errorf("二进制超过 max_len=%d", a.MaxLen)
		}
		out := make([]byte, 4+len(raw))
		binary.LittleEndian.PutUint32(out[:4], uint32(len(raw)))
		copy(out[4:], raw)
		return out, nil
	default:
		return nil, fmt.Errorf("未知参数类型 %q", a.Type)
	}
}

func toInt64(v any) (int64, error) {
	switch x := v.(type) {
	case nil:
		return 0, nil
	case int:
		return int64(x), nil
	case int8:
		return int64(x), nil
	case int16:
		return int64(x), nil
	case int32:
		return int64(x), nil
	case int64:
		return x, nil
	case uint:
		return int64(x), nil
	case uint8:
		return int64(x), nil
	case uint16:
		return int64(x), nil
	case uint32:
		return int64(x), nil
	case uint64:
		if x > math.MaxInt64 {
			return 0, fmt.Errorf("整数超出范围")
		}
		return int64(x), nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || math.Trunc(x) != x {
			return 0, fmt.Errorf("不是整数")
		}
		if x < math.MinInt64 || x > math.MaxInt64 {
			return 0, fmt.Errorf("整数超出范围")
		}
		return int64(x), nil
	case float32:
		return toInt64(float64(x))
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n, nil
		}
		f, err := x.Float64()
		if err != nil {
			return 0, fmt.Errorf("不是整数")
		}
		return toInt64(f)
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(x), 0, 64)
		if err != nil {
			return 0, fmt.Errorf("不是整数")
		}
		return n, nil
	default:
		return 0, fmt.Errorf("不支持的值类型 %T", v)
	}
}

func toString(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "", nil
	case string:
		return x, nil
	case []byte:
		return string(x), nil
	default:
		return "", fmt.Errorf("需要字符串，实际为 %T", v)
	}
}

func toBytes(v any) ([]byte, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case []byte:
		return x, nil
	case string:
		return decodeHex(x)
	default:
		return nil, fmt.Errorf("需要十六进制字符串，实际为 %T", v)
	}
}

func decodeHex(s string) ([]byte, error) {
	var b strings.Builder
	for i := 0; i < len(s); {
		if i+1 < len(s) && s[i] == '0' && (s[i+1] == 'x' || s[i+1] == 'X') {
			i += 2
			continue
		}
		c := s[i]
		switch c {
		case ' ', '\t', '\r', '\n', ',', ':', '_':
			i++
			continue
		}
		b.WriteByte(c)
		i++
	}
	clean := b.String()
	if len(clean)%2 != 0 {
		return nil, fmt.Errorf("十六进制长度必须为偶数")
	}
	out, err := hex.DecodeString(clean)
	if err != nil {
		return nil, fmt.Errorf("非法十六进制字符串")
	}
	return out, nil
}
