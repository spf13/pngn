package pngn

import (
	"bytes"
	"encoding/binary"
	"io"
	"time"

	"github.com/gen2brain/pngn/flate"
)

// maxProfile bounds what a compressed chunk may expand to.
const maxProfile = 1 << 24

// Metadata holds the ancillary chunks of a PNG. A zero field is an absent chunk.
type Metadata struct {
	// Text is every tEXt, zTXt and iTXt chunk, in file order.
	Text []Text

	// Exif is the eXIf payload, a TIFF header and the IFDs after it.
	Exif []byte

	// ICCProfile is the iCCP chunk, decompressed.
	ICCProfile *ICCProfile

	// Gamma is the gAMA chunk, the image gamma times 100000.
	Gamma uint32

	// Chroma is the cHRM chunk.
	Chroma *Chroma

	// RenderingIntent is the sRGB chunk.
	RenderingIntent *RenderingIntent

	// CICP is the cICP chunk.
	CICP *CICP

	// MasteringDisplay is the mDCV chunk.
	MasteringDisplay *MasteringDisplay

	// ContentLight is the cLLI chunk.
	ContentLight *ContentLight

	// Physical is the pHYs chunk.
	Physical *Physical

	// Time is the tIME chunk, in UTC.
	Time *time.Time

	// SignificantBits is the sBIT chunk.
	SignificantBits *SignificantBits

	// Background is the bKGD chunk.
	Background *Background

	// Histogram is the hIST chunk, one frequency per palette entry.
	Histogram []uint16

	// SuggestedPalettes is every sPLT chunk.
	SuggestedPalettes []SuggestedPalette

	// Unknown is every ancillary chunk not interpreted here, in file order.
	Unknown []Chunk
}

// Text is a tEXt, zTXt or iTXt chunk.
type Text struct {
	// Keyword is 1 to 79 Latin-1 characters.
	Keyword string

	// Value is the text.
	Value string

	// Language is an iTXt language tag and Translated the keyword in it.
	Language   string
	Translated string

	// Compressed selects zTXt, or iTXt with its compression flag set.
	Compressed bool

	// International selects iTXt, as does a value Latin-1 cannot hold.
	International bool
}

// ICCProfile is the iCCP chunk.
type ICCProfile struct {
	// Name is 1 to 79 Latin-1 characters.
	Name string

	// Profile is the ICC profile itself, uncompressed.
	Profile []byte
}

// Chroma is the cHRM chunk, CIE 1931 chromaticities times 100000.
type Chroma struct {
	WhiteX, WhiteY uint32
	RedX, RedY     uint32
	GreenX, GreenY uint32
	BlueX, BlueY   uint32
}

// RenderingIntent is the sRGB chunk.
type RenderingIntent uint8

// The rendering intents the specification defines.
const (
	Perceptual RenderingIntent = iota
	RelativeColorimetric
	Saturation
	AbsoluteColorimetric
)

// CICP is the cICP chunk.
type CICP struct {
	ColorPrimaries          uint8
	TransferCharacteristics uint8
	MatrixCoefficients      uint8
	FullRange               bool
}

// MasteringDisplay is the mDCV chunk, chromaticities in units of 0.00002 and
// luminances in units of 0.0001 cd/m2.
type MasteringDisplay struct {
	RedX, RedY     uint16
	GreenX, GreenY uint16
	BlueX, BlueY   uint16
	WhiteX, WhiteY uint16

	MaxLuminance uint32
	MinLuminance uint32
}

// ContentLight is the cLLI chunk, in units of 0.0001 cd/m2.
type ContentLight struct {
	MaxCLL  uint32
	MaxFALL uint32
}

// PhysicalUnit is the unit a pHYs chunk counts in.
type PhysicalUnit uint8

// The units the specification defines.
const (
	UnitUnknown PhysicalUnit = iota
	UnitMetre
)

// Physical is the pHYs chunk.
type Physical struct {
	X, Y uint32
	Unit PhysicalUnit
}

// SignificantBits is the sBIT chunk; the color type selects the fields used.
type SignificantBits struct {
	Gray             uint8
	Red, Green, Blue uint8
	Alpha            uint8
}

// Background is the bKGD chunk; the color type selects the field used.
type Background struct {
	Index   uint8
	Gray    uint16
	R, G, B uint16
}

// SuggestedPalette is an sPLT chunk.
type SuggestedPalette struct {
	// Name is 1 to 79 Latin-1 characters.
	Name string

	// Depth is 8 or 16; Entries hold 16 bit values either way.
	Depth uint8

	Entries []SuggestedPaletteEntry
}

// SuggestedPaletteEntry is one entry of an sPLT chunk.
type SuggestedPaletteEntry struct {
	R, G, B, A uint16
	Frequency  uint16
}

// Chunk is an ancillary chunk carried through unchanged.
type Chunk struct {
	// Type is the four character chunk type code.
	Type string

	// Data is the payload, without the length, type or CRC.
	Data []byte

	// After reports that the chunk followed IDAT.
	After bool
}

func (d *decoder) ancillary(typ uint32, p []byte) {
	m := d.meta

	switch typ {
	case chunkgAMA:
		if len(p) == 4 {
			m.Gamma = binary.BigEndian.Uint32(p)

			return
		}

	case chunkcHRM:
		if len(p) == 32 {
			c := new(Chroma)
			c.WhiteX, c.WhiteY = binary.BigEndian.Uint32(p[0:]), binary.BigEndian.Uint32(p[4:])
			c.RedX, c.RedY = binary.BigEndian.Uint32(p[8:]), binary.BigEndian.Uint32(p[12:])
			c.GreenX, c.GreenY = binary.BigEndian.Uint32(p[16:]), binary.BigEndian.Uint32(p[20:])
			c.BlueX, c.BlueY = binary.BigEndian.Uint32(p[24:]), binary.BigEndian.Uint32(p[28:])
			m.Chroma = c

			return
		}

	case chunksRGB:
		if len(p) == 1 && p[0] <= byte(AbsoluteColorimetric) {
			intent := RenderingIntent(p[0])
			m.RenderingIntent = &intent

			return
		}

	case chunkiCCP:
		if prof := parseICCP(p); prof != nil {
			m.ICCProfile = prof

			return
		}

	case chunkcICP:
		if len(p) == 4 {
			m.CICP = &CICP{
				ColorPrimaries:          p[0],
				TransferCharacteristics: p[1],
				MatrixCoefficients:      p[2],
				FullRange:               p[3] != 0,
			}

			return
		}

	case chunkmDCV:
		if len(p) == 24 {
			v := new(MasteringDisplay)
			v.RedX, v.RedY = binary.BigEndian.Uint16(p[0:]), binary.BigEndian.Uint16(p[2:])
			v.GreenX, v.GreenY = binary.BigEndian.Uint16(p[4:]), binary.BigEndian.Uint16(p[6:])
			v.BlueX, v.BlueY = binary.BigEndian.Uint16(p[8:]), binary.BigEndian.Uint16(p[10:])
			v.WhiteX, v.WhiteY = binary.BigEndian.Uint16(p[12:]), binary.BigEndian.Uint16(p[14:])
			v.MaxLuminance = binary.BigEndian.Uint32(p[16:])
			v.MinLuminance = binary.BigEndian.Uint32(p[20:])
			m.MasteringDisplay = v

			return
		}

	case chunkcLLI:
		if len(p) == 8 {
			m.ContentLight = &ContentLight{
				MaxCLL:  binary.BigEndian.Uint32(p[0:]),
				MaxFALL: binary.BigEndian.Uint32(p[4:]),
			}

			return
		}

	case chunksBIT:
		if v := parseSBIT(p, d.colorType); v != nil {
			m.SignificantBits = v

			return
		}

	case chunkbKGD:
		if v := parseBKGD(p, d.colorType); v != nil {
			m.Background = v

			return
		}

	case chunkhIST:
		if len(p)%2 == 0 && len(p) > 0 {
			h := make([]uint16, len(p)/2)
			for i := range h {
				h[i] = binary.BigEndian.Uint16(p[2*i:])
			}

			m.Histogram = h

			return
		}

	case chunksPLT:
		if v := parseSPLT(p); v != nil {
			m.SuggestedPalettes = append(m.SuggestedPalettes, *v)

			return
		}

	case chunkpHYs:
		if len(p) == 9 && p[8] <= byte(UnitMetre) {
			m.Physical = &Physical{
				X:    binary.BigEndian.Uint32(p[0:]),
				Y:    binary.BigEndian.Uint32(p[4:]),
				Unit: PhysicalUnit(p[8]),
			}

			return
		}

	case chunktIME:
		if v := parseTIME(p); v != nil {
			m.Time = v

			return
		}

	case chunkeXIf:
		if len(p) > 0 {
			m.Exif = bytes.Clone(p)

			return
		}

	case chunktEXt, chunkzTXt, chunkiTXt:
		if v := parseText(typ, p); v != nil {
			m.Text = append(m.Text, *v)

			return
		}
	}

	m.Unknown = append(m.Unknown, Chunk{Type: name(typ), Data: bytes.Clone(p), After: d.stage >= dsIDAT})
}

func parseICCP(p []byte) *ICCProfile {
	name, rest, ok := splitKeyword(p)
	if !ok || len(rest) < 2 || rest[0] != 0 {
		return nil
	}

	profile, err := flate.DecompressZlib(nil, rest[1:], maxProfile)
	if err != nil {
		return nil
	}

	return &ICCProfile{Name: name, Profile: profile}
}

func sbitCount(colorType int) int {
	switch colorType {
	case ctGray:
		return 1
	case ctTrueColor, ctPaletted:
		return 3
	case ctGrayAlpha:
		return 2
	case ctTrueAlpha:
		return 4
	}

	return 0
}

func parseSBIT(p []byte, colorType int) *SignificantBits {
	if len(p) != sbitCount(colorType) {
		return nil
	}

	v := new(SignificantBits)

	switch colorType {
	case ctGray:
		v.Gray = p[0]
	case ctGrayAlpha:
		v.Gray, v.Alpha = p[0], p[1]
	case ctTrueColor, ctPaletted:
		v.Red, v.Green, v.Blue = p[0], p[1], p[2]
	case ctTrueAlpha:
		v.Red, v.Green, v.Blue, v.Alpha = p[0], p[1], p[2], p[3]
	}

	return v
}

func parseBKGD(p []byte, colorType int) *Background {
	v := new(Background)

	switch colorType {
	case ctPaletted:
		if len(p) != 1 {
			return nil
		}

		v.Index = p[0]

	case ctGray, ctGrayAlpha:
		if len(p) != 2 {
			return nil
		}

		v.Gray = binary.BigEndian.Uint16(p)

	case ctTrueColor, ctTrueAlpha:
		if len(p) != 6 {
			return nil
		}

		v.R = binary.BigEndian.Uint16(p[0:])
		v.G = binary.BigEndian.Uint16(p[2:])
		v.B = binary.BigEndian.Uint16(p[4:])

	default:
		return nil
	}

	return v
}

func parseSPLT(p []byte) *SuggestedPalette {
	name, rest, ok := splitKeyword(p)
	if !ok || len(rest) < 1 {
		return nil
	}

	depth := rest[0]
	rest = rest[1:]

	stride := 6
	if depth == 16 {
		stride = 10
	} else if depth != 8 {
		return nil
	}

	if len(rest)%stride != 0 {
		return nil
	}

	entries := make([]SuggestedPaletteEntry, len(rest)/stride)

	for i := range entries {
		q := rest[i*stride:]

		if depth == 8 {
			entries[i] = SuggestedPaletteEntry{
				R: uint16(q[0]), G: uint16(q[1]), B: uint16(q[2]), A: uint16(q[3]),
				Frequency: binary.BigEndian.Uint16(q[4:]),
			}

			continue
		}

		entries[i] = SuggestedPaletteEntry{
			R: binary.BigEndian.Uint16(q[0:]), G: binary.BigEndian.Uint16(q[2:]),
			B: binary.BigEndian.Uint16(q[4:]), A: binary.BigEndian.Uint16(q[6:]),
			Frequency: binary.BigEndian.Uint16(q[8:]),
		}
	}

	return &SuggestedPalette{Name: name, Depth: depth, Entries: entries}
}

func parseTIME(p []byte) *time.Time {
	if len(p) != 7 {
		return nil
	}

	year := int(binary.BigEndian.Uint16(p))
	month, day := int(p[2]), int(p[3])
	hour, minute, second := int(p[4]), int(p[5]), int(p[6])

	if month < 1 || month > 12 || day < 1 || day > 31 || hour > 23 || minute > 59 || second > 60 {
		return nil
	}

	t := time.Date(year, time.Month(month), day, hour, minute, second, 0, time.UTC)

	return &t
}

func (e *encoder) writeBeforePLTE(w io.Writer) error {
	m := e.meta
	if m == nil {
		return nil
	}

	if m.Chroma != nil {
		var p [32]byte

		c := m.Chroma
		binary.BigEndian.PutUint32(p[0:], c.WhiteX)
		binary.BigEndian.PutUint32(p[4:], c.WhiteY)
		binary.BigEndian.PutUint32(p[8:], c.RedX)
		binary.BigEndian.PutUint32(p[12:], c.RedY)
		binary.BigEndian.PutUint32(p[16:], c.GreenX)
		binary.BigEndian.PutUint32(p[20:], c.GreenY)
		binary.BigEndian.PutUint32(p[24:], c.BlueX)
		binary.BigEndian.PutUint32(p[28:], c.BlueY)

		if err := writeChunk(w, chunkcHRM, p[:]); err != nil {
			return err
		}
	}

	if m.Gamma != 0 {
		var p [4]byte

		binary.BigEndian.PutUint32(p[:], m.Gamma)

		if err := writeChunk(w, chunkgAMA, p[:]); err != nil {
			return err
		}
	}

	if m.ICCProfile != nil {
		p, err := encodeICCP(m.ICCProfile, e.zlibLevel())
		if err != nil {
			return err
		}

		if err := writeChunk(w, chunkiCCP, p); err != nil {
			return err
		}
	}

	if m.CICP != nil {
		c := m.CICP
		p := [4]byte{c.ColorPrimaries, c.TransferCharacteristics, c.MatrixCoefficients, 0}

		if c.FullRange {
			p[3] = 1
		}

		if err := writeChunk(w, chunkcICP, p[:]); err != nil {
			return err
		}
	}

	if m.MasteringDisplay != nil {
		var p [24]byte

		v := m.MasteringDisplay
		binary.BigEndian.PutUint16(p[0:], v.RedX)
		binary.BigEndian.PutUint16(p[2:], v.RedY)
		binary.BigEndian.PutUint16(p[4:], v.GreenX)
		binary.BigEndian.PutUint16(p[6:], v.GreenY)
		binary.BigEndian.PutUint16(p[8:], v.BlueX)
		binary.BigEndian.PutUint16(p[10:], v.BlueY)
		binary.BigEndian.PutUint16(p[12:], v.WhiteX)
		binary.BigEndian.PutUint16(p[14:], v.WhiteY)
		binary.BigEndian.PutUint32(p[16:], v.MaxLuminance)
		binary.BigEndian.PutUint32(p[20:], v.MinLuminance)

		if err := writeChunk(w, chunkmDCV, p[:]); err != nil {
			return err
		}
	}

	if m.ContentLight != nil {
		var p [8]byte

		binary.BigEndian.PutUint32(p[0:], m.ContentLight.MaxCLL)
		binary.BigEndian.PutUint32(p[4:], m.ContentLight.MaxFALL)

		if err := writeChunk(w, chunkcLLI, p[:]); err != nil {
			return err
		}
	}

	if m.SignificantBits != nil {
		if p := encodeSBIT(m.SignificantBits, e.colorType); p != nil {
			if err := writeChunk(w, chunksBIT, p); err != nil {
				return err
			}
		}
	}

	if m.RenderingIntent != nil {
		p := [1]byte{byte(*m.RenderingIntent)}

		if err := writeChunk(w, chunksRGB, p[:]); err != nil {
			return err
		}
	}

	return nil
}

func (e *encoder) writeBeforeIDAT(w io.Writer) error {
	m := e.meta
	if m == nil {
		return nil
	}

	if m.Background != nil {
		if p := encodeBKGD(m.Background, e.colorType); p != nil {
			if err := writeChunk(w, chunkbKGD, p); err != nil {
				return err
			}
		}
	}

	if len(m.Histogram) > 0 && e.colorType == ctPaletted {
		p := make([]byte, 2*len(m.Histogram))
		for i, v := range m.Histogram {
			binary.BigEndian.PutUint16(p[2*i:], v)
		}

		if err := writeChunk(w, chunkhIST, p); err != nil {
			return err
		}
	}

	for i := range m.SuggestedPalettes {
		p, err := encodeSPLT(&m.SuggestedPalettes[i])
		if err != nil {
			return err
		}

		if err := writeChunk(w, chunksPLT, p); err != nil {
			return err
		}
	}

	if m.Physical != nil {
		var p [9]byte

		binary.BigEndian.PutUint32(p[0:], m.Physical.X)
		binary.BigEndian.PutUint32(p[4:], m.Physical.Y)
		p[8] = byte(m.Physical.Unit)

		if err := writeChunk(w, chunkpHYs, p[:]); err != nil {
			return err
		}
	}

	if len(m.Exif) > 0 {
		if err := writeChunk(w, chunkeXIf, m.Exif); err != nil {
			return err
		}
	}

	if m.Time != nil {
		var p [7]byte

		t := m.Time.UTC()
		binary.BigEndian.PutUint16(p[0:], uint16(t.Year()))
		p[2], p[3] = byte(t.Month()), byte(t.Day())
		p[4], p[5], p[6] = byte(t.Hour()), byte(t.Minute()), byte(t.Second())

		if err := writeChunk(w, chunktIME, p[:]); err != nil {
			return err
		}
	}

	for i := range m.Text {
		typ, p, err := m.Text[i].encode(e.zlibLevel())
		if err != nil {
			return err
		}

		if err := writeChunk(w, typ, p); err != nil {
			return err
		}
	}

	return e.writeUnknown(w, false)
}

func (e *encoder) writeUnknown(w io.Writer, after bool) error {
	if e.meta == nil {
		return nil
	}

	for _, c := range e.meta.Unknown {
		if c.After != after || len(c.Type) != 4 {
			continue
		}

		typ := binary.BigEndian.Uint32([]byte(c.Type))
		if critical(typ) {
			continue
		}

		if err := writeChunk(w, typ, c.Data); err != nil {
			return err
		}
	}

	return nil
}

func encodeICCP(p *ICCProfile, level int) ([]byte, error) {
	name, ok := toLatin1(p.Name)
	if !ok || !validKeyword(name) {
		return nil, invalid("ICC profile name %q", p.Name)
	}

	out := make([]byte, 0, len(name)+2+len(p.Profile)/2)
	out = append(out, name...)
	out = append(out, 0, 0)

	return flate.CompressZlib(out, p.Profile, level)
}

func encodeSBIT(v *SignificantBits, colorType int) []byte {
	switch colorType {
	case ctGray:
		return []byte{v.Gray}
	case ctGrayAlpha:
		return []byte{v.Gray, v.Alpha}
	case ctTrueColor, ctPaletted:
		return []byte{v.Red, v.Green, v.Blue}
	case ctTrueAlpha:
		return []byte{v.Red, v.Green, v.Blue, v.Alpha}
	}

	return nil
}

func encodeBKGD(v *Background, colorType int) []byte {
	switch colorType {
	case ctPaletted:
		return []byte{v.Index}

	case ctGray, ctGrayAlpha:
		return binary.BigEndian.AppendUint16(nil, v.Gray)

	case ctTrueColor, ctTrueAlpha:
		p := binary.BigEndian.AppendUint16(nil, v.R)
		p = binary.BigEndian.AppendUint16(p, v.G)

		return binary.BigEndian.AppendUint16(p, v.B)
	}

	return nil
}

func encodeSPLT(s *SuggestedPalette) ([]byte, error) {
	name, ok := toLatin1(s.Name)
	if !ok || !validKeyword(name) {
		return nil, invalid("suggested palette name %q", s.Name)
	}

	if s.Depth != 8 && s.Depth != 16 {
		return nil, invalid("suggested palette depth %d", s.Depth)
	}

	stride := 6
	if s.Depth == 16 {
		stride = 10
	}

	p := make([]byte, 0, len(name)+2+stride*len(s.Entries))
	p = append(p, name...)
	p = append(p, 0, s.Depth)

	for _, v := range s.Entries {
		if s.Depth == 8 {
			p = append(p, byte(v.R), byte(v.G), byte(v.B), byte(v.A))
			p = binary.BigEndian.AppendUint16(p, v.Frequency)

			continue
		}

		p = binary.BigEndian.AppendUint16(p, v.R)
		p = binary.BigEndian.AppendUint16(p, v.G)
		p = binary.BigEndian.AppendUint16(p, v.B)
		p = binary.BigEndian.AppendUint16(p, v.A)
		p = binary.BigEndian.AppendUint16(p, v.Frequency)
	}

	return p, nil
}
