package sudoku

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sync"
	"testing"
)

func TestConcurrentFirstUse(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			a := NewASCII(make([]byte, 32), "test")
			l := []Layout{Dense, LowEntropy}[i%2]
			src := make([]byte, 256)
			for j := range src {
				src[j] = byte(j)
			}
			enc := a.NewEncoder(l, 0).Append(nil, src)
			dst := make([]byte, 256)
			n, _, err := a.NewDecoder(l).Decode(dst, enc)
			if err != nil || n != 256 || !bytes.Equal(dst, src) {
				t.Errorf("n=%d err=%v", n, err)
			}
			k := Keys{Up: make([]byte, 32)}
			enc = NewPackedEncoder(k, Up, l, 0).Append(nil, src)
			dst = make([]byte, 4*len(enc))
			n, err = NewPackedDecoder(k, Up, l).Decode(dst, enc)
			if err != nil || n != len(src) || !bytes.Equal(dst[:n], src) {
				t.Errorf("packed n=%d err=%v", n, err)
			}
			dg := NewDatagrams(k, Up, l)
			enc = dg.NewEncoder(0).Append(nil, src)
			dst = make([]byte, 4*len(enc))
			n, err = dg.Decode(dst, enc)
			if err != nil || n != len(src) || !bytes.Equal(dst[:n], src) {
				t.Errorf("datagram n=%d err=%v", n, err)
			}
		}(i)
	}
	wg.Wait()
}

// TestGridPermutationCompatibility checks both the public stream and the
// compact representation against four consecutive permutations from r5.
func TestGridPermutationCompatibility(t *testing.T) {
	const want = "28c8d2502a781954272d0359ce1ca0553a6783281b30a37eb39960798e39e2b8"
	a := NewStream([]byte("compatibility"), "grid")
	b := NewStream([]byte("compatibility"), "grid")
	var grid [288]uint16
	h := sha256.New()
	for i := 0; i < 4; i++ {
		fillPermutation(a, grid[:])
		for j, v := range b.Perm(len(grid)) {
			if int(grid[j]) != v {
				t.Fatalf("round %d index %d: compact %d, public %d", i, j, grid[j], v)
			}
		}
		if err := binary.Write(h, binary.BigEndian, grid); err != nil {
			t.Fatal(err)
		}
	}
	if got := fmt.Sprintf("%x", h.Sum(nil)); got != want {
		t.Fatalf("unexpected grid permutation digest: %s", got)
	}
}

func BenchmarkSudokuFirstUse(b *testing.B) {
	key := make([]byte, 32)
	keys := Keys{Up: key}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		NewASCII(key, "test")
		NewPackedEncoder(keys, Up, Dense, 0)
		NewPackedDecoder(keys, Up, Dense)
		NewDatagrams(keys, Up, Dense)
	}
}
