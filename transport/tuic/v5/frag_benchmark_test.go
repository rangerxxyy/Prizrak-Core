package v5

import (
	"bytes"
	"fmt"
	"testing"
)

// Keep this benchmark independent of implementation-specific internals so
// the exact same source can be run on the r1 baseline and later revisions.
func BenchmarkQUICReassembly(b *testing.B) {
	for _, count := range []int{1, 2, 8, 16, 55} {
		for _, size := range []int{256, 1024} {
			b.Run(fmt.Sprintf("%dx%d", count, size), func(b *testing.B) {
				var d deFragger
				fragments := make([]*Packet, count)
				expected := make([]byte, 0, count*size)
				for i := range fragments {
					data := bytes.Repeat([]byte{byte(i)}, size)
					expected = append(expected, data...)
					fragments[i] = &Packet{
						PKT_ID:     1,
						FRAG_TOTAL: uint8(count),
						FRAG_ID:    uint8(i),
						SIZE:       uint16(size),
						DATA:       data,
					}
				}
				for i, fragment := range fragments {
					p := d.Feed(fragment)
					if i < len(fragments)-1 {
						if p != nil {
							b.Fatal("premature reassembly")
						}
					} else if p == nil || !bytes.Equal(p.DATA, expected) || int(p.SIZE) != len(expected) {
						b.Fatal("incorrect reassembled payload")
					}
				}
				b.ReportAllocs()
				b.SetBytes(int64(count * size))
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					for _, fragment := range fragments {
						d.Feed(fragment)
					}
				}
			})
		}
	}
}
