package providers

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
)

// A new, benign fixture pair lets local users exercise the real classifier
// without changing historical tags on the original color swatches.
func landscape(animated bool) []byte {
	palette := color.Palette{
		color.RGBA{118, 196, 230, 255}, color.RGBA{255, 235, 173, 255},
		color.RGBA{70, 102, 132, 255}, color.RGBA{37, 93, 87, 255},
		color.RGBA{25, 68, 65, 255}, color.RGBA{240, 248, 246, 255},
	}
	frame := func(sun int) *image.Paletted {
		im := image.NewPaletted(image.Rect(0, 0, 224, 168), palette)
		for y := 0; y < 168; y++ {
			for x := 0; x < 224; x++ {
				c := uint8(0)
				if (x-sun)*(x-sun)+(y-41)*(y-41) < 18*18 {
					c = 1
				}
				for _, peak := range []image.Point{{X: 20, Y: 82}, {X: 97, Y: 42}, {X: 178, Y: 85}} {
					dx := x - peak.X
					if dx < 0 {
						dx = -dx
					}
					if y >= peak.Y+dx {
						c = 2
						if y < peak.Y+17+(x%7) {
							c = 5
						}
					}
				}
				if y > 132-(x-120)*(x-120)/480 {
					c = 3
				}
				if y > 150-(x-55)*(x-55)/800 {
					c = 4
				}
				im.SetColorIndex(x, y, c)
			}
		}
		return im
	}
	var data bytes.Buffer
	if animated {
		gif.EncodeAll(&data, &gif.GIF{Image: []*image.Paletted{frame(155), frame(160), frame(165)}, Delay: []int{30, 30, 30}})
	} else {
		png.Encode(&data, frame(155))
	}
	return data.Bytes()
}
