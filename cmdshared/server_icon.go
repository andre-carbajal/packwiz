package cmdshared

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"

	"github.com/andre-carbajal/packwiz/core"
)

const serverIconSize = 64

type axisWeight struct {
	index  int
	weight float64
}

// GenerateServerIcon converts a pack icon image (PNG, JPEG, or GIF) into a
// 64x64 PNG suitable for Minecraft dedicated servers (server-icon.png).
// If src is already a valid 64x64 PNG, its bytes are returned unchanged.
func GenerateServerIcon(src []byte) ([]byte, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	if format == "png" && cfg.Width == serverIconSize && cfg.Height == serverIconSize {
		if _, err := png.Decode(bytes.NewReader(src)); err != nil {
			return nil, err
		}
		return src, nil
	}

	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	bounds := img.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return nil, fmt.Errorf("invalid image dimensions %dx%d", bounds.Dx(), bounds.Dy())
	}

	resized := resizeImage(img, serverIconSize, serverIconSize)
	var buf bytes.Buffer
	if err := png.Encode(&buf, resized); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func resizeImage(src image.Image, dstW, dstH int) *image.NRGBA {
	bounds := src.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	xWeights := computeAxisWeights(srcW, dstW)
	yWeights := computeAxisWeights(srcH, dstH)

	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	for dy := range dstH {
		yw := yWeights[dy]
		for dx := range dstW {
			xw := xWeights[dx]
			var rSum, gSum, bSum, aSum, wSum float64
			for _, wy := range yw {
				sy := bounds.Min.Y + wy.index
				for _, wx := range xw {
					w := wx.weight * wy.weight
					r, g, b, a := src.At(bounds.Min.X+wx.index, sy).RGBA()
					rSum += float64(r) * w
					gSum += float64(g) * w
					bSum += float64(b) * w
					aSum += float64(a) * w
					wSum += w
				}
			}
			dst.SetNRGBA(dx, dy, unpremultiply(rSum, gSum, bSum, aSum, wSum))
		}
	}
	return dst
}

// computeAxisWeights builds per-destination-pixel sampling weights for a single axis.
// Downscaling uses area averaging (box filter); upscaling uses bilinear interpolation.
func computeAxisWeights(srcLen, dstLen int) [][]axisWeight {
	table := make([][]axisWeight, dstLen)
	if srcLen >= dstLen {
		scale := float64(srcLen) / float64(dstLen)
		for d := range dstLen {
			start := float64(d) * scale
			end := float64(d+1) * scale
			first := int(math.Floor(start))
			last := int(math.Ceil(end)) - 1
			if last >= srcLen {
				last = srcLen - 1
			}
			weights := make([]axisWeight, 0, last-first+1)
			for s := first; s <= last; s++ {
				lo := math.Max(float64(s), start)
				hi := math.Min(float64(s+1), end)
				if hi > lo {
					weights = append(weights, axisWeight{index: s, weight: hi - lo})
				}
			}
			table[d] = weights
		}
		return table
	}

	for d := range dstLen {
		pos := (float64(d)+0.5)*float64(srcLen)/float64(dstLen) - 0.5
		if pos <= 0 {
			table[d] = []axisWeight{{index: 0, weight: 1}}
			continue
		}
		if pos >= float64(srcLen-1) {
			table[d] = []axisWeight{{index: srcLen - 1, weight: 1}}
			continue
		}
		i0 := int(math.Floor(pos))
		i1 := i0 + 1
		frac := pos - float64(i0)
		table[d] = []axisWeight{
			{index: i0, weight: 1 - frac},
			{index: i1, weight: frac},
		}
	}
	return table
}

func unpremultiply(rSum, gSum, bSum, aSum, wSum float64) color.NRGBA {
	if wSum <= 0 {
		return color.NRGBA{}
	}
	a := aSum / wSum
	if a <= 0 {
		return color.NRGBA{}
	}
	r := rSum / wSum
	g := gSum / wSum
	b := bSum / wSum
	return color.NRGBA{
		R: clampUint8(math.Round((r / a) * 255.0)),
		G: clampUint8(math.Round((g / a) * 255.0)),
		B: clampUint8(math.Round((b / a) * 255.0)),
		A: clampUint8(math.Round(a / 257.0)),
	}
}

func clampUint8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v)
}

func addServerIcon(index *core.Index, exp *zip.Writer, archivePath string, written map[string]struct{}) error {
	if _, exists := written["overrides/server-icon.png"]; exists {
		return nil
	}
	if _, exists := written["server-overrides/server-icon.png"]; exists {
		return nil
	}

	iconPath := index.ResolveIndexPath("icon.png")
	info, err := os.Stat(iconPath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("error checking icon.png: %w", err)
	}
	if info.IsDir() {
		return nil
	}

	raw, err := os.ReadFile(iconPath)
	if err != nil {
		return fmt.Errorf("error reading icon.png: %w", err)
	}

	iconData, err := GenerateServerIcon(raw)
	if err != nil {
		fmt.Printf("Warning: could not generate server-icon.png from icon.png: %v\n", err)
		return nil
	}

	file, err := exp.Create(archivePath)
	if err != nil {
		return fmt.Errorf("error creating %s: %w", archivePath, err)
	}
	if _, err := file.Write(iconData); err != nil {
		return fmt.Errorf("error writing %s: %w", archivePath, err)
	}
	written[archivePath] = struct{}{}
	return nil
}
