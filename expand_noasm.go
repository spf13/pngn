//go:build !amd64 || noasm

package pngn

func expandKernel([]byte, []byte, *[32]byte, int) int { return 0 }
