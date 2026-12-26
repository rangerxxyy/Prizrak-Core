//go:build no_sudoku

package generator

import "errors"

func sudokuKeyPair() (privateKey string, publicKey string, err error) {
	return "", "", errors.New("Sudoku support is disabled by \"no_sudoku\" build tag")
}

func sudokuV2KeyPair() (privateKey, publicKey string, err error) {
	return sudokuKeyPair()
}

func sudokuV2User() (privateKey, credential string, err error) {
	return sudokuKeyPair()
}
