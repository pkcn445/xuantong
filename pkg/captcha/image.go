package captcha

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand/v2"
)

// 图片尺寸固定：前端按固定宽高比占位，服务端不做自适应。
const (
	DefaultWidth  = 240
	DefaultHeight = 80
)

// inkPalette 是字符与干扰线的取色池（深色背景上的高亮色，与深色控制台主题一致）。
var inkPalette = []color.NRGBA{
	{R: 18, G: 216, B: 154, A: 255},  // 主题绿
	{R: 56, G: 189, B: 248, A: 255},  // 天蓝
	{R: 226, G: 232, B: 240, A: 255}, // 近白
	{R: 250, G: 204, B: 21, A: 255},  // 琥珀
	{R: 244, G: 114, B: 182, A: 255}, // 粉
	{R: 147, G: 197, B: 253, A: 255}, // 浅蓝
	{R: 163, G: 230, B: 53, A: 255},  // 黄绿
}

// RenderPNG 把验证码答案渲染成一张带干扰的 PNG。
//
// 渲染不依赖随机种子参数：每次调用自取随机源；测试只断言结构性质（可解码、
// 尺寸、非纯色），不做逐字节快照——同一答案两次渲染本来就应不同。
func RenderPNG(code string, width, height int) ([]byte, error) {
	if code == "" {
		return nil, fmt.Errorf("验证码不能为空")
	}
	if width <= 0 {
		width = DefaultWidth
	}
	if height <= 0 {
		height = DefaultHeight
	}
	if width < 120 || height < 40 || width > 1024 || height > 512 {
		return nil, fmt.Errorf("验证码尺寸非法：%dx%d", width, height)
	}

	rows := make([][7]string, 0, len(code))
	for _, r := range code {
		rr := r
		if rr >= 'a' && rr <= 'z' {
			rr -= 'a' - 'A'
		}
		glyph, ok := glyphRows(rr)
		if !ok {
			return nil, fmt.Errorf("字形表缺少字符 %q", r)
		}
		rows = append(rows, glyph)
	}
	if len(rows) > 8 {
		return nil, fmt.Errorf("验证码字符过多：%d", len(rows))
	}

	rng := rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	img := renderCanvas(rows, width, height, rng)

	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.DefaultCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("编码验证码图片失败：%w", err)
	}
	return buf.Bytes(), nil
}

// renderCanvas 完成整张图的绘制：背景 -> 底层干扰 -> 逐字符 -> 顶层干扰 -> 边框。
//
// 干扰分两层：底层干扰在字符之下（只影响背景分割），顶层干扰在字符之上但透明度
// 更低、数量更少——既保留「笔画被横穿」的干扰效果，又不至于让人工辨认变成猜测。
func renderCanvas(rows [][7]string, width, height int, rng *rand.Rand) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	drawBackground(img, rng)
	drawBackInterference(img, rng)

	// 全图正弦位移扭曲：让字符笔画随坐标轻微波动，直线段因此变成微弯曲线，
	// 简单的水平/垂直投影切分（常见 OCR 预处理）会失效。幅度刻意压在 1~2 像素：
	// 干扰的目标是自动化识别，不是让操作员也看不懂。
	warpXAmplitude := 0.8 + rng.Float64()*0.8
	warpYAmplitude := 0.5 + rng.Float64()*0.5
	warpXPeriod := 22.0 + rng.Float64()*18
	warpYPeriod := 28.0 + rng.Float64()*18
	warpXPhase := rng.Float64() * 2 * math.Pi
	warpYPhase := rng.Float64() * 2 * math.Pi
	warp := func(x, y float64) (float64, float64) {
		return x + warpXAmplitude*math.Sin(y/warpXPeriod+warpXPhase),
			y + warpYAmplitude*math.Sin(x/warpYPeriod+warpYPhase)
	}

	n := len(rows)
	step := float64(width) / float64(n+1)
	for i, glyph := range rows {
		centerX := step*float64(i+1) + (rng.Float64()-0.5)*4
		centerY := float64(height)/2 + (rng.Float64()-0.5)*float64(height)*0.14
		charHeight := float64(height)*0.46 + rng.Float64()*float64(height)*0.10
		scale := charHeight / 7
		angle := (rng.Float64() - 0.5) * 0.24 // ±0.12 rad
		shear := (rng.Float64() - 0.5) * 0.24 // ±0.12 倍字高
		ink := jitterColor(rng, inkPalette[rng.IntN(len(inkPalette))], 22)
		alpha := 0.84 + rng.Float64()*0.14
		drawGlyph(img, glyph, centerX, centerY, scale, angle, shear, ink, alpha, warp)
	}

	drawFrontInterference(img, rng)
	drawBorder(img, rng)
	return img
}

// drawBackground 画深色渐变底并叠少量低透明度刷痕，避免纯色背景易被阈值分割。
func drawBackground(img *image.NRGBA, rng *rand.Rand) {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	top := [3]float64{10 + rng.Float64()*8, 18 + rng.Float64()*8, 26 + rng.Float64()*10}
	bottom := [3]float64{18 + rng.Float64()*10, 30 + rng.Float64()*10, 42 + rng.Float64()*12}
	denom := float64(max(h-1, 1))
	for y := 0; y < h; y++ {
		t := float64(y) / denom
		for x := 0; x < w; x++ {
			noise := float64(rng.IntN(7)) - 3
			i := img.PixOffset(x, y)
			img.Pix[i+0] = clamp8(top[0] + (bottom[0]-top[0])*t + noise)
			img.Pix[i+1] = clamp8(top[1] + (bottom[1]-top[1])*t + noise)
			img.Pix[i+2] = clamp8(top[2] + (bottom[2]-top[2])*t + noise)
			img.Pix[i+3] = 255
		}
	}

	// 背景刷痕：几条低透明度长斜线，打乱背景的连续渐变。
	for i := 0; i < 3+rng.IntN(3); i++ {
		col := jitterColor(rng, inkPalette[rng.IntN(len(inkPalette))], 30)
		alpha := 0.05 + rng.Float64()*0.06
		x0 := rng.Float64() * float64(w)
		y0 := rng.Float64() * float64(h)
		x1 := rng.Float64() * float64(w)
		y1 := rng.Float64() * float64(h)
		drawLine(img, x0, y0, x1, y1, col, alpha, 1.2+rng.Float64()*1.4)
	}
}

// drawGlyph 把单个字形按随机变换画到画布上。
//
// 每个目标像素做 samples×samples 超采样：采样点先经全图扭曲、再反向变换回
// 字形坐标，用命中比例作为覆盖率与字符颜色混合，从而在不引字体的情况下得到
// 平滑边缘。
func drawGlyph(img *image.NRGBA, glyph [7]string, centerX, centerY, scale, angle, shear float64,
	ink color.NRGBA, alpha float64, warp func(float64, float64) (float64, float64)) {
	const samples = 4

	cosA, sinA := math.Cos(angle), math.Sin(angle)
	extent := 4.8*scale + 8 // 旋转、错切与扭曲后的保守外接半径
	x0 := max(int(math.Floor(centerX-extent)), img.Rect.Min.X)
	x1 := min(int(math.Ceil(centerX+extent)), img.Rect.Max.X-1)
	y0 := max(int(math.Floor(centerY-extent)), img.Rect.Min.Y)
	y1 := min(int(math.Ceil(centerY+extent)), img.Rect.Max.Y-1)
	if x0 > x1 || y0 > y1 {
		return
	}

	sub := float64(samples)
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			hit := 0
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					px := float64(x) + (float64(sx)+0.5)/sub
					py := float64(y) + (float64(sy)+0.5)/sub
					wx, wy := warp(px, py)
					vx, vy := wx-centerX, wy-centerY
					// 反向旋转、反缩放、反错切，回到字形坐标（0..5, 0..7）。
					rx := vx*cosA + vy*sinA
					ry := -vx*sinA + vy*cosA
					ux := rx / scale
					uy := ry / scale
					gx := ux - shear*uy + 2.5
					gy := uy + 3.5
					if gx < 0 || gx >= 5 || gy < 0 || gy >= 7 {
						continue
					}
					if glyphLit(glyph, int(gx), int(gy)) {
						hit++
					}
				}
			}
			if hit == 0 {
				continue
			}
			blend(img, x, y, ink, alpha*float64(hit)/float64(samples*samples))
		}
	}
}

// drawBackInterference 画字符底层的干扰：贯穿画面的曲线、少量直线与噪点。
//
// 底层干扰只破坏背景与字符之间的干净边界，不影响笔画本身的辨识。
func drawBackInterference(img *image.NRGBA, rng *rand.Rand) {
	bounds := img.Bounds()
	w, h := float64(bounds.Dx()), float64(bounds.Dy())

	for i := 0; i < 1+rng.IntN(2); i++ {
		ink := jitterColor(rng, inkPalette[rng.IntN(len(inkPalette))], 30)
		drawRandomCurve(img, rng, ink, 0.10+rng.Float64()*0.08, 1.2+rng.Float64()*1.2)
	}

	// 少量背景噪点，打破整片渐变。
	for i := 0; i < 25+rng.IntN(25); i++ {
		ink := jitterColor(rng, inkPalette[rng.IntN(len(inkPalette))], 40)
		plot(img, rng.Float64()*w, rng.Float64()*h, 0.4+rng.Float64()*0.8, ink, 0.08+rng.Float64()*0.12)
	}

	// 一条穿过整幅图的细直线（底层）。
	ink := jitterColor(rng, inkPalette[rng.IntN(len(inkPalette))], 28)
	if rng.IntN(2) == 0 {
		y := rng.Float64() * h
		drawLine(img, -4, y, w+4, y+(rng.Float64()-0.5)*h*0.3, ink, 0.10+rng.Float64()*0.1, 1+rng.Float64()*0.8)
	} else {
		x := rng.Float64() * w
		drawLine(img, x, -4, x+(rng.Float64()-0.5)*w*0.3, h+4, ink, 0.10+rng.Float64()*0.1, 1+rng.Float64()*0.8)
	}
}

// drawFrontInterference 画压在字符之上的干扰：低透明度曲线、细直线、散点与划痕。
//
// 顶部干扰刻意压低透明度：验证码的目标是干扰自动识别，而不是让操作员也看不清。
func drawFrontInterference(img *image.NRGBA, rng *rand.Rand) {
	bounds := img.Bounds()
	w, h := float64(bounds.Dx()), float64(bounds.Dy())

	for i := 0; i < 1+rng.IntN(2); i++ {
		ink := jitterColor(rng, inkPalette[rng.IntN(len(inkPalette))], 26)
		drawRandomCurve(img, rng, ink, 0.12+rng.Float64()*0.10, 0.9+rng.Float64()*0.9)
	}

	// 一条细直线横穿字符。
	ink := jitterColor(rng, inkPalette[rng.IntN(len(inkPalette))], 26)
	if rng.IntN(2) == 0 {
		y := rng.Float64() * h
		drawLine(img, -4, y, w+4, y+(rng.Float64()-0.5)*h*0.4, ink, 0.12+rng.Float64()*0.1, 0.9+rng.Float64()*0.8)
	} else {
		x := rng.Float64() * w
		drawLine(img, x, -4, x+(rng.Float64()-0.5)*w*0.4, h+4, ink, 0.12+rng.Float64()*0.1, 0.9+rng.Float64()*0.8)
	}

	// 散点噪点：亮暗交替，破坏字符周围的干净背景。
	dots := 50 + rng.IntN(40)
	for i := 0; i < dots; i++ {
		x := rng.Float64() * w
		y := rng.Float64() * h
		if rng.IntN(3) == 0 {
			// 少量背景色噪点（加深）。
			blend(img, int(x), int(y), color.NRGBA{R: 0, G: 0, B: 0, A: 255}, 0.10+rng.Float64()*0.15)
			continue
		}
		ink := jitterColor(rng, inkPalette[rng.IntN(len(inkPalette))], 40)
		plot(img, x, y, 0.4+rng.Float64()*0.8, ink, 0.1+rng.Float64()*0.16)
	}

	// 少量短划痕，模拟噪点笔触。
	for i := 0; i < 2+rng.IntN(3); i++ {
		ink := jitterColor(rng, inkPalette[rng.IntN(len(inkPalette))], 34)
		x := rng.Float64() * w
		y := rng.Float64() * h
		length := 4 + rng.Float64()*12
		angle := rng.Float64() * math.Pi
		drawLine(img, x, y, x+math.Cos(angle)*length, y+math.Sin(angle)*length,
			ink, 0.12+rng.Float64()*0.12, 0.8+rng.Float64()*0.6)
	}
}

// drawRandomCurve 在整幅画面上画一条随机三次贝塞尔曲线。
func drawRandomCurve(img *image.NRGBA, rng *rand.Rand, ink color.NRGBA, alpha, thickness float64) {
	bounds := img.Bounds()
	w, h := float64(bounds.Dx()), float64(bounds.Dy())
	x0 := -8 + rng.Float64()*w*0.2
	y0 := rng.Float64() * h
	x3 := w*0.75 + rng.Float64()*w*0.3
	y3 := rng.Float64() * h
	c1x := w*0.2 + rng.Float64()*w*0.3
	c1y := rng.Float64() * h
	c2x := w*0.45 + rng.Float64()*w*0.3
	c2y := rng.Float64() * h
	steps := 420
	for s := 0; s <= steps; s++ {
		t := float64(s) / float64(steps)
		x, y := bezierPoint(x0, y0, c1x, c1y, c2x, c2y, x3, y3, t)
		plot(img, x, y, thickness/2, ink, alpha)
	}
}

// drawBorder 画一圈细边框，给图片一个稳定的视觉边界。
func drawBorder(img *image.NRGBA, rng *rand.Rand) {
	ink := jitterColor(rng, inkPalette[rng.IntN(len(inkPalette))], 40)
	alpha := 0.35 + rng.Float64()*0.25
	bounds := img.Bounds()
	for x := bounds.Min.X; x < bounds.Max.X; x++ {
		blend(img, x, bounds.Min.Y, ink, alpha)
		blend(img, x, bounds.Max.Y-1, ink, alpha*0.8)
	}
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		blend(img, bounds.Min.X, y, ink, alpha)
		blend(img, bounds.Max.X-1, y, ink, alpha*0.8)
	}
}

// bezierPoint 计算三次贝塞尔曲线在 t 处的点。
func bezierPoint(x0, y0, x1, y1, x2, y2, x3, y3, t float64) (float64, float64) {
	mt := 1 - t
	a := mt * mt * mt
	b := 3 * mt * mt * t
	c := 3 * mt * t * t
	d := t * t * t
	return a*x0 + b*x1 + c*x2 + d*x3, a*y0 + b*y1 + c*y2 + d*y3
}

// drawLine 以给定粗细与透明度画一条线段。
func drawLine(img *image.NRGBA, x0, y0, x1, y1 float64, ink color.NRGBA, alpha, thickness float64) {
	length := math.Hypot(x1-x0, y1-y0)
	steps := int(length*2) + 1
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		plot(img, x0+(x1-x0)*t, y0+(y1-y0)*t, thickness/2, ink, alpha)
	}
}

// plot 以 (x, y) 为中心画一个带抗锯齿边缘的圆点。
func plot(img *image.NRGBA, x, y, radius float64, ink color.NRGBA, alpha float64) {
	if radius < 0.35 {
		radius = 0.35
	}
	x0 := max(int(math.Floor(x-radius-0.5)), img.Rect.Min.X)
	x1 := min(int(math.Ceil(x+radius+0.5)), img.Rect.Max.X-1)
	y0 := max(int(math.Floor(y-radius-0.5)), img.Rect.Min.Y)
	y1 := min(int(math.Ceil(y+radius+0.5)), img.Rect.Max.Y-1)
	for py := y0; py <= y1; py++ {
		for px := x0; px <= x1; px++ {
			d := math.Hypot(float64(px)+0.5-x, float64(py)+0.5-y)
			if d > radius+0.5 {
				continue
			}
			cover := 1.0
			if d > radius-0.5 {
				cover = radius + 0.5 - d
				if cover < 0 {
					continue
				}
			}
			blend(img, px, py, ink, alpha*cover)
		}
	}
}

// blend 以覆盖率 a（0..1）把 ink 混到目标像素上。
func blend(img *image.NRGBA, x, y int, ink color.NRGBA, a float64) {
	if a <= 0 {
		return
	}
	if a > 1 {
		a = 1
	}
	if x < img.Rect.Min.X || x >= img.Rect.Max.X || y < img.Rect.Min.Y || y >= img.Rect.Max.Y {
		return
	}
	i := img.PixOffset(x, y)
	p := img.Pix[i : i+4 : i+4]
	na := 1 - a
	p[0] = clamp8(float64(p[0])*na + float64(ink.R)*a + 0.5)
	p[1] = clamp8(float64(p[1])*na + float64(ink.G)*a + 0.5)
	p[2] = clamp8(float64(p[2])*na + float64(ink.B)*a + 0.5)
	p[3] = 255
}

// jitterColor 给颜色加一点随机抖动，避免同色字符之间过于一致。
func jitterColor(rng *rand.Rand, base color.NRGBA, span int) color.NRGBA {
	jitter := func(v uint8) uint8 {
		return clamp8(float64(v) + (rng.Float64()-0.5)*2*float64(span))
	}
	return color.NRGBA{R: jitter(base.R), G: jitter(base.G), B: jitter(base.B), A: 255}
}

// clamp8 把浮点颜色分量截到 0..255。
func clamp8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v)
}
