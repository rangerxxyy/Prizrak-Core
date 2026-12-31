package sudoku

import (
	"bytes"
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
