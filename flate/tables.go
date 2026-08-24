package flate

// Length codes 257 to 285, RFC 1951 section 3.2.5.
var (
	lengthBase = [29]uint16{
		3, 4, 5, 6, 7, 8, 9, 10, 11, 13, 15, 17, 19, 23, 27, 31,
		35, 43, 51, 59, 67, 83, 99, 115, 131, 163, 195, 227, 258,
	}

	lengthExtra = [29]uint8{
		0, 0, 0, 0, 0, 0, 0, 0,
		1, 1, 1, 1, 2, 2, 2, 2,
		3, 3, 3, 3, 4, 4, 4, 4,
		5, 5, 5, 5, 0,
	}
)

// Distance codes 0 to 29.
var (
	distBase = [30]uint16{
		1, 2, 3, 4, 5, 7, 9, 13, 17, 25, 33, 49, 65, 97, 129, 193,
		257, 385, 513, 769, 1025, 1537, 2049, 3073, 4097, 6145, 8193, 12289, 16385, 24577,
	}

	distExtra = [30]uint8{
		0, 0, 0, 0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6,
		7, 7, 8, 8, 9, 9, 10, 10, 11, 11, 12, 12, 13, 13,
	}
)

var precodeOrder = [numPrecodeSyms]uint8{
	16, 17, 18, 0, 8, 7, 9, 6, 10, 5, 11, 4, 12, 3, 13, 2, 14, 1, 15,
}

// The fixed Huffman codes of RFC 1951 section 3.2.6.
var (
	fixedLitlen [litlenEnough]uint32
	fixedOffset [offsetEnough]uint32
)

func init() {
	var lens [numLitlenSyms]uint8

	for i := range lens {
		switch {
		case i < 144:
			lens[i] = 8
		case i < 256:
			lens[i] = 9
		case i < 280:
			lens[i] = 7
		default:
			lens[i] = 8
		}
	}

	var d Decompressor

	if err := d.buildTable(fixedLitlen[:], lens[:], litlenBits, kindLitlen); err != nil {
		panic("flate: bad fixed literal/length code: " + err.Error())
	}

	var offs [numOffsetSyms]uint8
	for i := range offs {
		offs[i] = 5
	}

	if err := d.buildTable(fixedOffset[:], offs[:], offsetBits, kindOffset); err != nil {
		panic("flate: bad fixed distance code: " + err.Error())
	}

	initWriteTables()
}

// lengthSym maps a match length to its length code, and distSymTab a distance
// to its distance code. distSymTab is indexed directly below 257 and by the
// high bits above it, which is the layout zlib uses.
var (
	lengthSym  [maxMatch + 1]uint8
	distSymTab [512]uint8

	fixedLitLens   [numLitlenSyms]uint8
	fixedLitCodes  [numLitlenSyms]uint16
	fixedDistLens  [numOffsetSyms]uint8
	fixedDistCodes [numOffsetSyms]uint16
)

func distSym(d int) int {
	if d <= 256 {
		return int(distSymTab[d-1])
	}

	return int(distSymTab[256+(d-1)>>7])
}

func initWriteTables() {
	for i, base := range lengthBase {
		for j := range 1 << lengthExtra[i] {
			if d := int(base) + j; d <= maxMatch {
				lengthSym[d] = uint8(i)
			}
		}
	}

	lengthSym[maxMatch] = uint8(len(lengthBase) - 1)

	for i, base := range distBase {
		for j := range 1 << distExtra[i] {
			d := int(base) + j
			if d > windowSize {
				break
			}

			if d <= 256 {
				distSymTab[d-1] = uint8(i)
			} else {
				distSymTab[256+(d-1)>>7] = uint8(i)
			}
		}
	}

	scratch := newHuffScratch()

	lit := huffCode{lens: fixedLitLens[:], codes: fixedLitCodes[:]}
	for i := range fixedLitLens {
		switch {
		case i < 144:
			fixedLitLens[i] = 8
		case i < 256:
			fixedLitLens[i] = 9
		case i < 280:
			fixedLitLens[i] = 7
		default:
			fixedLitLens[i] = 8
		}
	}

	lit.assign(numLitlenSyms, maxCodeLen, scratch)

	dist := huffCode{lens: fixedDistLens[:], codes: fixedDistCodes[:]}
	for i := range fixedDistLens {
		fixedDistLens[i] = 5
	}

	dist.assign(numOffsetSyms, maxCodeLen, scratch)
}
