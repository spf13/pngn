//go:build (arm64 || (riscv64 && riscv64.rva23u64)) && !noasm

package pngn

// simdTiers lists the instruction sets this machine can run.
func simdTiers() []string { return []string{"native"} }

func setTier(string) {}

func restoreTier() {}

func hasKernel(string) bool { return true }

func hasBaseKernel() bool { return true }
