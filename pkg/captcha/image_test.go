package captcha

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image/png"
	"strings"
	"testing"
)

// TestRenderPNGDecodable 断言渲染结果是固定尺寸、可解码的 PNG。
func TestRenderPNGDecodable(t *testing.T) {
	data, err := RenderPNG("A2B3C4", DefaultWidth, DefaultHeight)
	if err != nil {
		t.Fatalf("渲染验证码失败：%v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("渲染结果不是合法 PNG：%v", err)
	}
	bounds := img.Bounds()
	if bounds.Dx() != DefaultWidth || bounds.Dy() != DefaultHeight {
		t.Fatalf("图片尺寸 = %dx%d，期望 %dx%d", bounds.Dx(), bounds.Dy(), DefaultWidth, DefaultHeight)
	}
}

// TestRenderPNGNotEmpty 断言图片不是纯色/空白：颜色足够丰富，且有足够多的
// 亮像素（字形笔画）。
func TestRenderPNGNotEmpty(t *testing.T) {
	data, err := RenderPNG("K7M2Q9", DefaultWidth, DefaultHeight)
	if err != nil {
		t.Fatalf("渲染验证码失败：%v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("解析 PNG 失败：%v", err)
	}
	bounds := img.Bounds()
	colors := map[uint32]bool{}
	bright := 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			// 统一折到 8 位做统计。
			r8, g8, b8 := uint8(r>>8), uint8(g>>8), uint8(b>>8)
			colors[uint32(r8)<<16|uint32(g8)<<8|uint32(b8)] = true
			luma := 0.299*float64(r8) + 0.587*float64(g8) + 0.114*float64(b8)
			if luma > 90 {
				bright++
			}
		}
	}
	if len(colors) < 200 {
		t.Fatalf("颜色只有 %d 种，图片疑似被画成纯色/空白", len(colors))
	}
	minBright := (DefaultWidth * DefaultHeight) / 40
	if bright < minBright {
		t.Fatalf("亮像素只有 %d 个（期望至少 %d），字形可能缺失", bright, minBright)
	}
}

// TestRenderPNGVaries 断言同一答案两次渲染的图片不同（随机干扰生效）。
func TestRenderPNGVaries(t *testing.T) {
	first, err := RenderPNG("H4J8N2", DefaultWidth, DefaultHeight)
	if err != nil {
		t.Fatalf("第一次渲染失败：%v", err)
	}
	second, err := RenderPNG("H4J8N2", DefaultWidth, DefaultHeight)
	if err != nil {
		t.Fatalf("第二次渲染失败：%v", err)
	}
	if bytes.Equal(first, second) {
		t.Fatal("同一答案两次渲染得到了逐字节相同的图片，随机干扰未生效")
	}
}

// TestRenderPNGNoTextMetadata 断言图片里没有携带答案的文本块。
func TestRenderPNGNoTextMetadata(t *testing.T) {
	const code = "A2B3C4"
	data, err := RenderPNG(code, DefaultWidth, DefaultHeight)
	if err != nil {
		t.Fatalf("渲染验证码失败：%v", err)
	}
	for _, chunk := range pngChunkTypes(t, data) {
		switch chunk {
		case "tEXt", "zTXt", "iTXt":
			t.Fatalf("验证码 PNG 含文本块 %q，可能泄露答案", chunk)
		}
	}
	if bytes.Contains(data, []byte(code)) {
		t.Fatal("验证码 PNG 字节里出现了答案明文")
	}
	// base64 编码后的答案同样不应出现（image/png 不会写入，纯防御性断言）。
	if strings.Contains(base64.StdEncoding.EncodeToString(data), base64.StdEncoding.EncodeToString([]byte(code))) {
		t.Fatal("验证码 PNG 的 base64 形式里出现了答案的 base64 片段")
	}
}

// TestRenderPNGRejectsBadInput 断言非法输入被拒绝而不是画出破损图片。
func TestRenderPNGRejectsBadInput(t *testing.T) {
	if _, err := RenderPNG("", DefaultWidth, DefaultHeight); err == nil {
		t.Fatal("空答案应被拒绝")
	}
	if _, err := RenderPNG("AIB2C3", DefaultWidth, DefaultHeight); err == nil {
		t.Fatal("字形表之外的字符应被拒绝")
	}
	if _, err := RenderPNG("A2", 10, 10); err == nil {
		t.Fatal("过小的尺寸应被拒绝")
	}
}

// TestRenderPNGDefaultSize 断言零尺寸回落到固定默认尺寸。
func TestRenderPNGDefaultSize(t *testing.T) {
	data, err := RenderPNG("W5X7Y9", 0, 0)
	if err != nil {
		t.Fatalf("渲染验证码失败：%v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("解析 PNG 失败：%v", err)
	}
	if img.Bounds().Dx() != DefaultWidth || img.Bounds().Dy() != DefaultHeight {
		t.Fatalf("默认尺寸 = %dx%d，期望 %dx%d", img.Bounds().Dx(), img.Bounds().Dy(), DefaultWidth, DefaultHeight)
	}
}

// pngChunkTypes 逐个解析 PNG 数据块，返回块类型清单。
//
// 只用于测试断言「没有文本块」——正常渲染路径不会走这里。
func pngChunkTypes(t *testing.T, data []byte) []string {
	t.Helper()
	if len(data) < 8 || string(data[:8]) != "\x89PNG\r\n\x1a\n" {
		t.Fatal("不是合法 PNG 签名")
	}
	var types []string
	for i := 8; i+12 <= len(data); {
		length := int(binary.BigEndian.Uint32(data[i : i+4]))
		if length < 0 || i+12+length > len(data) {
			break
		}
		types = append(types, string(data[i+4:i+8]))
		i += 12 + length
	}
	return types
}
