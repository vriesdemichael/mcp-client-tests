package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"math"
)

// The showcase's picture: a small landscape, the same from each of the four
// sources the showcase draws it from, so a picture that is missing is the
// source's doing. It is 240 by 160 pixels, and the showcase shows it at half
// that, so it is sharp at two device pixels to a CSS pixel.
const (
	pictureWidth  = 240
	pictureHeight = 160
)

// landscape is the picture as a PNG: sky, sun and two hills, made the same
// way each time, so its bytes never change.
func landscape() []byte {
	img := image.NewNRGBA(image.Rect(0, 0, pictureWidth, pictureHeight))
	mix := func(a, b color.NRGBA, t float64) color.NRGBA {
		at := func(x, y uint8) uint8 { return uint8(math.Round(float64(x) + (float64(y)-float64(x))*t)) }
		return color.NRGBA{R: at(a.R, b.R), G: at(a.G, b.G), B: at(a.B, b.B), A: 255}
	}
	skyTop, skyLow := color.NRGBA{R: 74, G: 144, B: 226, A: 255}, color.NRGBA{R: 196, G: 228, B: 250, A: 255}
	sun := color.NRGBA{R: 255, G: 196, B: 61, A: 255}
	far, near := color.NRGBA{R: 124, G: 192, B: 112, A: 255}, color.NRGBA{R: 58, G: 148, B: 82, A: 255}
	for y := range pictureHeight {
		for x := range pictureWidth {
			fx, fy := float64(x), float64(y)
			c := mix(skyTop, skyLow, fy/pictureHeight)
			if math.Hypot(fx-178, fy-46) <= 20 {
				c = sun
			}
			if fy > 104+16*math.Sin(fx/38) {
				c = far
			}
			if fy > 126-20*math.Sin((fx+60)/52) {
				c = near
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, img); err != nil {
		panic(err) // an image in memory always encodes
	}
	return out.Bytes()
}

// picture is the landscape, and pictureData the same as a data: address,
// the showcase's first source.
var (
	picture     = landscape()
	pictureData = "data:image/png;base64," + base64.StdEncoding.EncodeToString(picture)
)
