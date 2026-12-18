//go:build noasm || !(amd64 || arm64 || (riscv64 && riscv64.rva23u64))

package flate

func simdTiers() []string { return []string{"scalar"} }

func setTier(string) {}

func restoreTier() {}

func hasKernel(string) bool { return false }

func fastLoops() []string { return []string{"go"} }

func setFastLoop(string) {}

func restoreFastLoop() {}
