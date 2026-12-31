// Package grid enumerates the solved 4x4 sudoku grids that both versions of
// the sudoku protocol encode bytes as.
package grid

// A Grid is a solved 4x4 sudoku; cell i (row i/4, column i%4) holds 0..3.
type Grid [16]uint8

//go:generate go test -run ^TestGridOrder$ -update-grids
