## pngn
[![Status](https://github.com/spf13/pngn/actions/workflows/test.yml/badge.svg)](https://github.com/spf13/pngn/actions)
[![Go Reference](https://pkg.go.dev/badge/github.com/spf13/pngn.svg)](https://pkg.go.dev/github.com/spf13/pngn)

[PNG](https://en.wikipedia.org/wiki/PNG) and [APNG](https://en.wikipedia.org/wiki/APNG) image decoder and encoder in pure Go, a drop-in replacement for `image/png`.

SIMD support for amd64 (SSE4.1, AVX2), arm64 (NEON) and riscv64 (RVV, with `GORISCV64=rva23u64`). Build with `-tags noasm` for pure Go everywhere.

`github.com/spf13/pngn/flate` is the DEFLATE and zlib codec underneath, exported for whole buffers in memory.

### Install

	go get github.com/spf13/pngn

This fork of [gen2brain/pngn](https://github.com/gen2brain/pngn) keeps its own module path, so a downstream module imports it without a `replace` directive; Go ignores those in dependencies.

### Differences from image/png

* Animation, `DecodeAll` and `EncodeAll`
* EXIF, and the orientation applied on request
* Text, ICC profiles, color space, HDR and every other ancillary chunk, read and written
* Chunks it does not interpret survive a decode and re-encode
* A truncated file gives back the rows it carried instead of an error
* A wrong CRC is decodable on request
* Adam7 interlacing on encode, and a selectable row filter

### License

MIT, in [LICENSE](LICENSE).
