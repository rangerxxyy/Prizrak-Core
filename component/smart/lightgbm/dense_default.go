//go:build !smart_dense_aot

package lightgbm

const hasCompiledDense = false

func scoreFrozenDense([]float64, bool) float64 { panic("AOT disabled") }
