//go:build (arm64 || (riscv64 && riscv64.rva23u64)) && !noasm

package flate

// simdTiers lists the instruction sets this machine can run.
func simdTiers() []string { return []string{"native"} }

func setTier(string) {}

func restoreTier() {}

func hasKernel(string) bool { return true }

func fastLoops() []string { return []string{"go"} }

func setFastLoop(string) {}

func restoreFastLoop() {}
