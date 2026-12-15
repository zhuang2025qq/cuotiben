package imgproc

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	// MaxSide 归档图片最大边长（超出则等比缩小，兼顾识别精度与 token 成本）。
	MaxSide = 2048
	// MaxSideAI 发给多模态 AI 的图片最大边长。OpenAI/智谱等按 512px tile 计
	// vision token，1536 相比 2048 可省约 40% token，且短边通常仍高于其内部
	// 768 压缩阈值，配合锐化不损失文字清晰度。
	MaxSideAI = 1536
	// JPEGQuality 重编码质量。
	JPEGQuality = 85
	// MaxUploadBytes 上传大小上限（10MB）。
	MaxUploadBytes = 10 << 20
	// unsharpAmount 反锐化掩模强度（补偿缩小带来的字迹/线条模糊，0.8 为适中值）。
	unsharpAmount = 0.8
	// unsharpThreshold 反锐化掩模最小差异阈值（抑制平坦区噪点放大）。
	unsharpThreshold = 2.0
)

var ErrUnsupportedFormat = errors.New("不支持的图片格式（支持 jpg/png/webp/gif；HEIC 请先转换为 jpg）")

// Process 解码 → 等比缩放 → 转 JPEG。
// 返回处理后的 JPEG 字节（用于错题归档与展示，保留彩色）。
func Process(raw []byte) ([]byte, error) {
	if len(raw) > MaxUploadBytes {
		return nil, fmt.Errorf("图片超过 10MB 上限")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrUnsupportedFormat
	}

	img = scaleDown(img, MaxSide)

	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: JPEGQuality}); err != nil {
		return nil, fmt.Errorf("JPEG 编码失败: %w", err)
	}
	return out.Bytes(), nil
}

// ProcessForAI 发给多模态 AI 前的预处理：解码 → 灰度化 → 等比缩小 → 锐化 → 转 JPEG。
// 灰度化约减半 base64 传输体积并消除偏色干扰；缩小显著降低 vision token 成本；
// 锐化补偿缩小带来的字迹与几何线条模糊。错题图片基本为白纸黑字，灰度不影响识别。
func ProcessForAI(raw []byte) ([]byte, error) {
	if len(raw) > MaxUploadBytes {
		return nil, fmt.Errorf("图片超过 10MB 上限")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrUnsupportedFormat
	}

	gray := toGray(img)
	gray = scaleDown(gray, MaxSideAI).(*image.Gray)
	gray = unsharp(gray)

	var out bytes.Buffer
	if err := jpeg.Encode(&out, gray, &jpeg.Options{Quality: JPEGQuality}); err != nil {
		return nil, fmt.Errorf("JPEG 编码失败: %w", err)
	}
	return out.Bytes(), nil
}

// toGray 转灰度图。JPEG 解码得到的 YCbCr 直接取 Y 通道（即 BT.601 亮度，
// 零成本且无重算误差）；其余格式先合成到白底（纸张语义，消除透明区域发黑），
// 再按 BT.601 加权计算。
func toGray(img image.Image) *image.Gray {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewGray(image.Rect(0, 0, w, h))

	if ycbcr, ok := img.(*image.YCbCr); ok {
		base := ycbcr.YOffset(b.Min.X, b.Min.Y)
		for row := 0; row < h; row++ {
			src := ycbcr.Y[base+row*ycbcr.YStride:]
			copy(out.Pix[row*w:row*w+w], src[:w])
		}
		return out
	}

	// 通用路径：先合成到白底，统一按不透明像素计算
	base := image.NewRGBA(b)
	draw.Draw(base, b, image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(base, b, img, b.Min, draw.Over)
	for row := 0; row < h; row++ {
		pix := base.Pix[row*base.Stride:]
		dst := out.Pix[row*w:]
		for col := 0; col < w; col++ {
			r := uint32(pix[col*4])
			g := uint32(pix[col*4+1])
			bl := uint32(pix[col*4+2])
			// BT.601：0.299R + 0.587G + 0.114B（定点系数 ≈ 1/65536，含四舍五入）
			dst[col] = uint8((19595*r + 38470*g + 7471*bl + 0x8000) >> 16)
		}
	}
	return out
}

// unsharp 反锐化掩模：out = clamp(orig + amount*(orig - blur))。
// 使用可分离 3x3 高斯近似核 [1 2 1]/4（等价二维 [1 2 1; 2 4 2; 1 2 1]/16），
// 边界像素向外延伸；差异低于阈值时保留原值，抑制噪点放大。
func unsharp(g *image.Gray) *image.Gray {
	w, h := g.Rect.Dx(), g.Rect.Dy()
	if w < 3 || h < 3 {
		return g
	}
	blur := blur3(g)
	out := image.NewGray(g.Rect)
	for row := 0; row < h; row++ {
		src := g.Pix[row*w : row*w+w]
		bl := blur.Pix[row*w : row*w+w]
		dst := out.Pix[row*w : row*w+w]
		for col := 0; col < w; col++ {
			d := float64(src[col]) - float64(bl[col])
			if d > -unsharpThreshold && d < unsharpThreshold {
				dst[col] = src[col]
				continue
			}
			v := float64(src[col]) + unsharpAmount*d
			switch {
			case v < 0:
				dst[col] = 0
			case v > 255:
				dst[col] = 255
			default:
				dst[col] = uint8(v)
			}
		}
	}
	return out
}

// blur3 对灰度图做 [1 2 1]/4 可分离模糊（水平 + 垂直各一趟），越界取边界值（clamp）。
func blur3(g *image.Gray) *image.Gray {
	w, h := g.Rect.Dx(), g.Rect.Dy()
	tmp := image.NewGray(g.Rect)

	// 水平 pass：越界列取边界像素（x=-1 → src[0]）
	for row := 0; row < h; row++ {
		src := g.Pix[row*w : row*w+w]
		dst := tmp.Pix[row*w : row*w+w]
		dst[0] = uint8((3*uint32(src[0]) + uint32(src[1]) + 2) / 4)
		for col := 1; col < w-1; col++ {
			dst[col] = uint8((uint32(src[col-1]) + 2*uint32(src[col]) + uint32(src[col+1]) + 2) / 4)
		}
		dst[w-1] = uint8((3*uint32(src[w-1]) + uint32(src[w-2]) + 2) / 4)
	}

	out := image.NewGray(g.Rect)
	// 垂直 pass：越界行取边界像素
	for col := 0; col < w; col++ {
		out.Pix[col] = uint8((3*uint32(tmp.Pix[col]) + uint32(tmp.Pix[col+w]) + 2) / 4)
	}
	for row := 1; row < h-1; row++ {
		up := tmp.Pix[(row-1)*w : (row-1)*w+w]
		mid := tmp.Pix[row*w : row*w+w]
		down := tmp.Pix[(row+1)*w : (row+1)*w+w]
		dst := out.Pix[row*w : row*w+w]
		for col := 0; col < w; col++ {
			dst[col] = uint8((uint32(up[col]) + 2*uint32(mid[col]) + uint32(down[col]) + 2) / 4)
		}
	}
	if h > 1 {
		for col := 0; col < w; col++ {
			out.Pix[(h-1)*w+col] = uint8((3*uint32(tmp.Pix[(h-1)*w+col]) + uint32(tmp.Pix[(h-2)*w+col]) + 2) / 4)
		}
	}
	return out
}

// scaleDown 最大边超过 maxSide 时用 CatmullRom 等比缩小（灰度入灰度出，彩色入彩色出）。
func scaleDown(img image.Image, maxSide int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxSide && h <= maxSide {
		return img
	}
	scale := float64(maxSide) / float64(max(w, h))
	nw, nh := int(float64(w)*scale), int(float64(h)*scale)
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	var dst draw.Image
	if _, ok := img.(*image.Gray); ok {
		dst = image.NewGray(image.Rect(0, 0, nw, nh))
	} else {
		dst = image.NewRGBA(image.Rect(0, 0, nw, nh))
	}
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Over, nil)
	return dst
}
