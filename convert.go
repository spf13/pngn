package pngn

import (
	"image"
)

type target struct {
	img      image.Image
	pix      []byte
	stride   int
	psize    int
	paletted *image.Paletted

	// scratch holds one converted row of an interlaced pass before it is
	// scattered. Nil for a non-interlaced image.
	scratch []byte
}

func (d *decoder) newTarget() *target {
	r := image.Rect(0, 0, d.width, d.height)

	var t *target

	switch d.cb {
	case cbG1, cbG2, cbG4, cbG8:
		if d.useTransparent {
			m := image.NewNRGBA(r)
			t = &target{img: m, pix: m.Pix, stride: m.Stride, psize: 4}

			break
		}

		m := image.NewGray(r)
		t = &target{img: m, pix: m.Pix, stride: m.Stride, psize: 1}

	case cbGA8, cbTCA8:
		m := image.NewNRGBA(r)
		t = &target{img: m, pix: m.Pix, stride: m.Stride, psize: 4}

	case cbTC8:
		if d.useTransparent {
			m := image.NewNRGBA(r)
			t = &target{img: m, pix: m.Pix, stride: m.Stride, psize: 4}

			break
		}

		m := image.NewRGBA(r)
		t = &target{img: m, pix: m.Pix, stride: m.Stride, psize: 4}

	case cbP1, cbP2, cbP4, cbP8:
		m := image.NewPaletted(r, d.palette)
		t = &target{img: m, pix: m.Pix, stride: m.Stride, psize: 1, paletted: m}

	case cbG16:
		if d.useTransparent {
			m := image.NewNRGBA64(r)
			t = &target{img: m, pix: m.Pix, stride: m.Stride, psize: 8}

			break
		}

		m := image.NewGray16(r)
		t = &target{img: m, pix: m.Pix, stride: m.Stride, psize: 2}

	case cbGA16, cbTCA16:
		m := image.NewNRGBA64(r)
		t = &target{img: m, pix: m.Pix, stride: m.Stride, psize: 8}

	case cbTC16:
		if d.useTransparent {
			m := image.NewNRGBA64(r)
			t = &target{img: m, pix: m.Pix, stride: m.Stride, psize: 8}

			break
		}

		m := image.NewRGBA64(r)
		t = &target{img: m, pix: m.Pix, stride: m.Stride, psize: 8}
	}

	if d.interlace == itAdam7 {
		t.scratch = make([]byte, d.width*t.psize)
	}

	return t
}

// convertRow writes one reconstructed row into the image at dstY, with the
// count samples landing at xOffset, xOffset+xStep and so on.
func (d *decoder) convertRow(t *target, cdat []byte, dstY, xOffset, xStep, count int) {
	i := dstY*t.stride + xOffset*t.psize

	if xStep == 1 {
		d.convert(t.pix[i:i+count*t.psize], cdat, count)

		return
	}

	row := t.scratch[:count*t.psize]
	d.convert(row, cdat, count)

	step := xStep * t.psize

	switch t.psize {
	case 1:
		for x := range count {
			t.pix[i] = row[x]
			i += step
		}
	case 2:
		for x := range count {
			t.pix[i], t.pix[i+1] = row[2*x], row[2*x+1]
			i += step
		}
	case 4:
		for x := range count {
			copy(t.pix[i:i+4], row[4*x:4*x+4])
			i += step
		}
	default:
		for x := range count {
			copy(t.pix[i:i+8], row[8*x:8*x+8])
			i += step
		}
	}
}

// convert turns one reconstructed row into count pixels. dst is exactly the
// bytes those pixels occupy.
func (d *decoder) convert(dst, cdat []byte, count int) {
	switch d.cb {
	case cbG1, cbG2, cbG4:
		d.convertSubByte(dst, cdat, count, true)

	case cbG8:
		if !d.useTransparent {
			copy(dst, cdat[:count])

			return
		}

		ty := d.transparent[1]
		src := cdat[:count]

		for x, v := range src {
			a := byte(0xff)
			if v == ty {
				a = 0
			}

			d := dst[4*x : 4*x+4 : 4*x+4]
			d[0], d[1], d[2], d[3] = v, v, v, a
		}

	case cbGA8:
		src := cdat[:2*count]
		n := expandKernel(dst, src, &expandGA8, 8) / 4
		src, dst = src[2*n:], dst[4*n:]

		for len(src) >= 2 && len(dst) >= 4 {
			v := src[0]
			dst[0], dst[1], dst[2], dst[3] = v, v, v, src[1]
			src = src[2:]
			dst = dst[4:]
		}

	case cbTC8:
		if !d.useTransparent {
			src := cdat[:3*count]
			n := expandKernel(dst, src, &expandRGB8, 12) / 4
			src, dst = src[3*n:], dst[4*n:]

			for len(src) >= 3 && len(dst) >= 4 {
				dst[0], dst[1], dst[2], dst[3] = src[0], src[1], src[2], 0xff
				src = src[3:]
				dst = dst[4:]
			}

			return
		}

		tr, tg, tb := d.transparent[1], d.transparent[3], d.transparent[5]
		src := cdat[:3*count]

		for len(src) >= 3 && len(dst) >= 4 {
			r, g, b := src[0], src[1], src[2]

			a := byte(0xff)
			if r == tr && g == tg && b == tb {
				a = 0
			}

			dst[0], dst[1], dst[2], dst[3] = r, g, b, a
			src = src[3:]
			dst = dst[4:]
		}

	case cbP1, cbP2, cbP4:
		d.convertSubByte(dst, cdat, count, false)

	case cbP8:
		src := cdat[:count]

		if len(d.palette) < 256 {
			for _, idx := range src {
				if int(idx) > d.maxIndex {
					d.maxIndex = int(idx)
				}
			}
		}

		copy(dst, src)

	case cbTCA8:
		copy(dst, cdat[:4*count])

	case cbG16:
		if !d.useTransparent {
			copy(dst, cdat[:2*count])

			return
		}

		th, tl := d.transparent[0], d.transparent[1]
		src := cdat[:2*count]

		for len(src) >= 2 && len(dst) >= 8 {
			h, l := src[0], src[1]

			a := byte(0xff)
			if h == th && l == tl {
				a = 0
			}

			dst[0], dst[1] = h, l
			dst[2], dst[3] = h, l
			dst[4], dst[5] = h, l
			dst[6], dst[7] = a, a
			src = src[2:]
			dst = dst[8:]
		}

	case cbGA16:
		src := cdat[:4*count]
		n := expandKernel(dst, src, &expandGA16, 8) / 8
		src, dst = src[4*n:], dst[8*n:]

		for len(src) >= 4 && len(dst) >= 8 {
			h, l := src[0], src[1]
			dst[0], dst[1] = h, l
			dst[2], dst[3] = h, l
			dst[4], dst[5] = h, l
			dst[6], dst[7] = src[2], src[3]
			src = src[4:]
			dst = dst[8:]
		}

	case cbTC16:
		src := cdat[:6*count]

		if !d.useTransparent {
			n := expandKernel(dst, src, &expandRGB16, 12) / 8
			src, dst = src[6*n:], dst[8*n:]

			for len(src) >= 6 && len(dst) >= 8 {
				copy(dst[:6], src[:6])
				dst[6], dst[7] = 0xff, 0xff
				src = src[6:]
				dst = dst[8:]
			}

			return
		}

		t := d.transparent

		for len(src) >= 6 && len(dst) >= 8 {
			a := byte(0xff)
			if src[0] == t[0] && src[1] == t[1] && src[2] == t[2] &&
				src[3] == t[3] && src[4] == t[4] && src[5] == t[5] {
				a = 0
			}

			copy(dst[:6], src[:6])
			dst[6], dst[7] = a, a
			src = src[6:]
			dst = dst[8:]
		}

	case cbTCA16:
		copy(dst, cdat[:8*count])
	}
}

// convertSubByte expands the 1, 2 and 4 bit depths. gray scales the sample to
// eight bits and applies tRNS; an index is written through as it is.
func (d *decoder) convertSubByte(dst, cdat []byte, count int, gray bool) {
	spb := 8 / d.depth
	sh := 8 - d.depth
	scale := byte(0xff / (1<<uint(d.depth) - 1))
	ty := d.transparent[1]
	track := !gray && len(d.palette) < 256

	i := 0

	for x := 0; x < count; x += spb {
		b := cdat[x/spb]

		for k := 0; k < spb && x+k < count; k++ {
			v := b >> sh
			b <<= uint(d.depth)

			switch {
			case !gray:
				if track && int(v) > d.maxIndex {
					d.maxIndex = int(v)
				}

				dst[i] = v
				i++

			case !d.useTransparent:
				dst[i] = v * scale
				i++

			default:
				v *= scale

				a := byte(0xff)
				if v == ty {
					a = 0
				}

				dst[i], dst[i+1], dst[i+2], dst[i+3] = v, v, v, a
				i += 4
			}
		}
	}
}

// Shuffle and fill masks for expandKernel: sixteen PSHUFB indexes, where 0x80
// writes a zero, then sixteen bytes or-ed in.
var (
	expandRGB8 = [32]byte{
		0, 1, 2, 0x80, 3, 4, 5, 0x80, 6, 7, 8, 0x80, 9, 10, 11, 0x80,
		0, 0, 0, 0xff, 0, 0, 0, 0xff, 0, 0, 0, 0xff, 0, 0, 0, 0xff,
	}
	expandGA8 = [32]byte{
		0, 0, 0, 1, 2, 2, 2, 3, 4, 4, 4, 5, 6, 6, 6, 7,
	}
	expandRGB16 = [32]byte{
		0, 1, 2, 3, 4, 5, 0x80, 0x80, 6, 7, 8, 9, 10, 11, 0x80, 0x80,
		0, 0, 0, 0, 0, 0, 0xff, 0xff, 0, 0, 0, 0, 0, 0, 0xff, 0xff,
	}
	expandGA16 = [32]byte{
		0, 1, 0, 1, 0, 1, 2, 3, 4, 5, 4, 5, 4, 5, 6, 7,
	}
)
