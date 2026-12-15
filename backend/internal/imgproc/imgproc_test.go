package imgproc

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// newGradientImage 生成彩色渐变测试图（用于编码后送入处理函数）。
func newGradientImage(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{
				R: uint8(x * 255 / max(w-1, 1)),
				G: uint8(y * 255 / max(h-1, 1)),
				B: uint8((x + y) % 256),
				A: 255,
			})
		}
	}
	return img
}

// encodeJPEG 将图编码为 JPEG 字节（测试输入）。
func encodeJPEG(t *testing.T, img image.Image, quality int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatalf("构造测试 JPEG 失败: %v", err)
	}
	return buf.Bytes()
}

// encodePNG 将图编码为 PNG 字节（测试输入，无损）。
func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("构造测试 PNG 失败: %v", err)
	}
	return buf.Bytes()
}

func TestProcessForAIScalesAndGrayscales(t *testing.T) {
	// 2000x1000 彩色图：应等比缩到 1536x768 且灰度化
	raw := encodeJPEG(t, newGradientImage(2000, 1000), 90)

	out, err := ProcessForAI(raw)
	if err != nil {
		t.Fatalf("ProcessForAI 失败: %v", err)
	}
	img, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("输出不是合法图片: %v", err)
	}
	if w, h := img.Bounds().Dx(), img.Bounds().Dy(); w != MaxSideAI || h != 768 {
		t.Errorf("尺寸错误: got %dx%d, want %dx768", w, h, MaxSideAI)
	}
	// 采样检查灰度：R == G == B
	for _, p := range [][2]int{{10, 10}, {700, 300}, {1500, 700}} {
		r, g, b, _ := img.At(p[0], p[1]).RGBA()
		r, g, b = r>>8, g>>8, b>>8
		if !(abs(int(r)-int(g)) <= 2 && abs(int(g)-int(b)) <= 2 && abs(int(r)-int(b)) <= 2) {
			t.Errorf("像素 %v 不是灰度: R=%d G=%d B=%d", p, r, g, b)
		}
	}
}

func TestProcessForAINoUpscale(t *testing.T) {
	// 小于上限的图不应被放大
	raw := encodeJPEG(t, newGradientImage(800, 600), 90)
	out, err := ProcessForAI(raw)
	if err != nil {
		t.Fatalf("ProcessForAI 失败: %v", err)
	}
	img, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("输出不是合法图片: %v", err)
	}
	if w, h := img.Bounds().Dx(), img.Bounds().Dy(); w != 800 || h != 600 {
		t.Errorf("小图被缩放: got %dx%d, want 800x600", w, h)
	}
}

func TestProcessForAITooLarge(t *testing.T) {
	raw := make([]byte, MaxUploadBytes+1)
	_, err := ProcessForAI(raw)
	if err == nil || !bytes.Contains([]byte(err.Error()), []byte("10MB")) {
		t.Errorf("超限图片应报 10MB 错误, got: %v", err)
	}
}

func TestProcessForAIBadFormat(t *testing.T) {
	_, err := ProcessForAI([]byte("这不是一张图片"))
	if !errors.Is(err, ErrUnsupportedFormat) {
		t.Errorf("坏格式应报 ErrUnsupportedFormat, got: %v", err)
	}
}

func TestProcessForAISharpensEdge(t *testing.T) {
	// 中间灰度硬边缘（100 | 156）：锐化后边缘对比度应增强
	const w, h = 64, 64
	src := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x < w/2 {
				src.SetGray(x, y, color.Gray{Y: 100})
			} else {
				src.SetGray(x, y, color.Gray{Y: 156})
			}
		}
	}
	out, err := ProcessForAI(encodePNG(t, src))
	if err != nil {
		t.Fatalf("ProcessForAI 失败: %v", err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("输出不是合法 JPEG: %v", err)
	}
	// 取中部行，比较边缘两侧差值（JPEG 压缩有余量，锐化前差 56）
	dark, _, _, _ := img.At(w/2-1, h/2).RGBA()
	light, _, _, _ := img.At(w/2, h/2).RGBA()
	diff := int(light>>8) - int(dark>>8)
	if diff <= 65 {
		t.Errorf("锐化后边缘对比度未增强: diff=%d (处理前 56)", diff)
	}
}

func TestToGrayYCbCrAndGenericPathsAgree(t *testing.T) {
	// 同一彩色图：JPEG（YCbCr 快速路径）与 PNG（通用 BT.601 路径）结果应一致
	src := newGradientImage(64, 64)
	jpg, err := ProcessForAI(encodeJPEG(t, src, 100))
	if err != nil {
		t.Fatalf("JPEG 路径失败: %v", err)
	}
	pngIn, err := ProcessForAI(encodePNG(t, src))
	if err != nil {
		t.Fatalf("PNG 路径失败: %v", err)
	}
	imgJ, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		t.Fatalf("JPEG 输出解码失败: %v", err)
	}
	imgP, err := jpeg.Decode(bytes.NewReader(pngIn))
	if err != nil {
		t.Fatalf("PNG 输出解码失败: %v", err)
	}
	// JPEG 有损压缩 + 两条路径舍入差异，逐像素差应很小
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			vj, _, _, _ := imgJ.At(x, y).RGBA()
			vp, _, _, _ := imgP.At(x, y).RGBA()
			if abs(int(vj>>8)-int(vp>>8)) > 3 {
				t.Fatalf("两路径灰度差异过大 @(%d,%d): jpeg=%d png=%d", x, y, vj>>8, vp>>8)
			}
		}
	}
}

func TestProcessKeepsColor(t *testing.T) {
	// 回归：归档链路 Process 应保留彩色（不灰度化）
	src := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			src.Set(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}
	out, err := Process(encodeJPEG(t, src, 95))
	if err != nil {
		t.Fatalf("Process 失败: %v", err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("输出解码失败: %v", err)
	}
	r, g, b, _ := img.At(32, 32).RGBA()
	if r>>8 < 200 || g>>8 > 60 || b>>8 > 60 {
		t.Errorf("归档链路应保留红色: R=%d G=%d B=%d", r>>8, g>>8, b>>8)
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
