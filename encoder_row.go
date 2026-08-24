package pngn

import (
	"image"
	"image/color"
)

// row writes count samples of image row y into dst, packed as the color type
// and bit depth ask for. The samples are taken at xOffset, xOffset+xStep and so
// on, which is what an Adam7 pass needs.
func (e *encoder) row(dst []byte, y, xOffset, xStep, count int) {
	sy := e.bounds.Min.Y + y
	sx := e.bounds.Min.X + xOffset

	switch e.cb {
	case cbG8:
		if e.gray != nil && xStep == 1 {
			i := e.gray.PixOffset(sx, sy)
			copy(dst, e.gray.Pix[i:i+count])

			return
		}

		for x := range count {
			dst[x] = color.GrayModel.Convert(e.m.At(sx+x*xStep, sy)).(color.Gray).Y
		}

	case cbG16:
		if e.gray16 != nil && xStep == 1 {
			i := e.gray16.PixOffset(sx, sy)
			copy(dst, e.gray16.Pix[i:i+2*count])

			return
		}

		for x := range count {
			v := color.Gray16Model.Convert(e.m.At(sx+x*xStep, sy)).(color.Gray16).Y
			dst[2*x], dst[2*x+1] = byte(v>>8), byte(v)
		}

	case cbTC8:
		if xStep == 1 {
			var src []byte

			switch {
			case e.nrgba != nil:
				src = e.nrgba.Pix[e.nrgba.PixOffset(sx, sy):]
			case e.rgba != nil:
				// Every alpha is 0xff here, so the premultiplied samples are
				// already the ones PNG stores.
				src = e.rgba.Pix[e.rgba.PixOffset(sx, sy):]
			}

			if src != nil {
				src = src[:4*count]

				for len(src) >= 4 && len(dst) >= 3 {
					dst[0], dst[1], dst[2] = src[0], src[1], src[2]
					src = src[4:]
					dst = dst[3:]
				}

				return
			}
		}

		for x := range count {
			c := color.NRGBAModel.Convert(e.m.At(sx+x*xStep, sy)).(color.NRGBA)
			dst[3*x], dst[3*x+1], dst[3*x+2] = c.R, c.G, c.B
		}

	case cbTCA8:
		if e.nrgba != nil && xStep == 1 {
			i := e.nrgba.PixOffset(sx, sy)
			copy(dst, e.nrgba.Pix[i:i+4*count])

			return
		}

		if e.rgba != nil && xStep == 1 {
			src := e.rgba.Pix[e.rgba.PixOffset(sx, sy):][:4*count]

			for len(src) >= 4 && len(dst) >= 4 {
				unpremultiply(dst[:4], src[:4])
				src = src[4:]
				dst = dst[4:]
			}

			return
		}

		for x := range count {
			c := color.NRGBAModel.Convert(e.m.At(sx+x*xStep, sy)).(color.NRGBA)
			dst[4*x], dst[4*x+1], dst[4*x+2], dst[4*x+3] = c.R, c.G, c.B, c.A
		}

	case cbTC16:
		if e.nrgba64 != nil && xStep == 1 {
			src := e.nrgba64.Pix[e.nrgba64.PixOffset(sx, sy):][:8*count]

			for len(src) >= 8 && len(dst) >= 6 {
				copy(dst[:6], src[:6])
				src = src[8:]
				dst = dst[6:]
			}

			return
		}

		for x := range count {
			c := color.NRGBA64Model.Convert(e.m.At(sx+x*xStep, sy)).(color.NRGBA64)
			d := dst[6*x : 6*x+6 : 6*x+6]
			d[0], d[1] = byte(c.R>>8), byte(c.R)
			d[2], d[3] = byte(c.G>>8), byte(c.G)
			d[4], d[5] = byte(c.B>>8), byte(c.B)
		}

	case cbTCA16:
		if e.nrgba64 != nil && xStep == 1 {
			i := e.nrgba64.PixOffset(sx, sy)
			copy(dst, e.nrgba64.Pix[i:i+8*count])

			return
		}

		for x := range count {
			c := color.NRGBA64Model.Convert(e.m.At(sx+x*xStep, sy)).(color.NRGBA64)
			d := dst[8*x : 8*x+8 : 8*x+8]
			d[0], d[1] = byte(c.R>>8), byte(c.R)
			d[2], d[3] = byte(c.G>>8), byte(c.G)
			d[4], d[5] = byte(c.B>>8), byte(c.B)
			d[6], d[7] = byte(c.A>>8), byte(c.A)
		}

	case cbP8:
		if p, ok := e.paletted.(*image.Paletted); ok && xStep == 1 {
			i := p.PixOffset(sx, sy)
			copy(dst, p.Pix[i:i+count])

			return
		}

		for x := range count {
			dst[x] = e.paletted.ColorIndexAt(sx+x*xStep, sy)
		}

	case cbP1, cbP2, cbP4:
		spb := 8 / e.depth
		mask := byte(1<<uint(e.depth) - 1)

		for x := 0; x < count; x += spb {
			var b byte

			for k := range spb {
				var idx byte
				if x+k < count {
					idx = e.paletted.ColorIndexAt(sx+(x+k)*xStep, sy) & mask
				}

				b = b<<uint(e.depth) | idx
			}

			dst[x/spb] = b
		}
	}
}

// unpremultiply turns one premultiplied RGBA pixel into the non-premultiplied
// form PNG stores, exactly as color.NRGBAModel does.
func unpremultiply(dst, src []byte) {
	a := src[3]

	switch a {
	case 0xff:
		dst[0], dst[1], dst[2], dst[3] = src[0], src[1], src[2], 0xff
	case 0:
		dst[0], dst[1], dst[2], dst[3] = 0, 0, 0, 0
	default:
		n := uint32(a)
		dst[0] = byte(uint32(src[0]) * 0xffff / n >> 8)
		dst[1] = byte(uint32(src[1]) * 0xffff / n >> 8)
		dst[2] = byte(uint32(src[2]) * 0xffff / n >> 8)
		dst[3] = a
	}
}
