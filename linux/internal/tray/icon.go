package tray

import (
	"bytes"
	"embed"
	"image"
	"image/color"
	_ "image/png"
)

// Icons are generated once and embedded so the binary has no runtime assets.
//
//go:embed assets/*.png
var assets embed.FS

// Pixmap is an ARGB32 image, as required by the StatusNotifierItem spec.
type Pixmap struct {
	Width  int32
	Height int32
	Data   []byte
}

// pixmaps returns the available sizes for a state (gray, green, blue, error).
func pixmaps(state string) []Pixmap {
	var out []Pixmap
	for _, size := range []string{"64", "32"} {
		data, err := assets.ReadFile("assets/icon-" + state + "-" + size + ".png")
		if err != nil {
			continue
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			continue
		}
		b := img.Bounds()
		out = append(out, Pixmap{
			Width:  int32(b.Dx()),
			Height: int32(b.Dy()),
			Data:   argb32(img),
		})
	}
	return out
}

// argb32 converts an image to the network byte order ARGB32 layout.
func argb32(img image.Image) []byte {
	b := img.Bounds()
	out := make([]byte, 0, b.Dx()*b.Dy()*4)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			out = append(out, c.A, c.R, c.G, c.B)
		}
	}
	return out
}
