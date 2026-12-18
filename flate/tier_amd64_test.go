//go:build amd64 && !noasm

package flate

// simdTiers lists the instruction sets this machine can run, widest last.
func simdTiers() []string {
	tiers := []string{"scalar"}

	if hasSSE4 {
		tiers = append(tiers, "sse")
	}

	if hasAVX2 {
		tiers = append(tiers, "avx2")
	}

	return tiers
}

func setTier(name string) {
	hasAVX2 = name == "avx2"
	hasSSE4 = name == "avx2" || name == "sse"
}

func restoreTier() {
	hasAVX2 = cpuidAVX2()
	hasSSE4 = cpuidSSE41()
}

// hasKernel reports whether a tier is expected to reach assembly.
func hasKernel(tier string) bool { return tier != "scalar" }

// fastLoops lists the inflate fast loops this machine can run.
func fastLoops() []string {
	loops := []string{"go", "asm"}

	if cpuidBMI2() {
		loops = append(loops, "bmi2")
	}

	return loops
}

func setFastLoop(name string) {
	fastAsm = name != "go"
	fastBMI2 = name == "bmi2"
}

func restoreFastLoop() {
	fastAsm = true
	fastBMI2 = cpuidBMI2()
}
