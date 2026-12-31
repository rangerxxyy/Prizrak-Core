package cidr

import (
	"bytes"
	"fmt"
	"reflect"
	"testing"
	"testing/iotest"
)

func TestRangeBlocks(t *testing.T) {
	for _, n := range []int{127, 128, 129, 257} {
		s := NewIpCidrSet()
		for i := 0; i < n; i++ {
			a := fmt.Sprintf("10.%d.%d.0/24", i/256, i%256)
			if i%2 != 0 {
				a = fmt.Sprintf("2001:db8:%x::/64", i)
			}
			if err := s.AddIpCidrForString(a); err != nil {
				t.Fatal(err)
			}
		}
		var b bytes.Buffer
		if err := s.WriteBin(&b); err != nil {
			t.Fatal(err)
		}
		r, err := ReadIpCidrSet(iotest.OneByteReader(bytes.NewReader(b.Bytes())))
		if err != nil || !reflect.DeepEqual(s.rr, r.rr) {
			t.Fatalf("%d: %v", n, err)
		}
		for _, cut := range []int{1, 16, 31, 32} {
			if _, err := ReadIpCidrSet(bytes.NewReader(b.Bytes()[:b.Len()-cut])); err == nil {
				t.Fatal("truncated range accepted")
			}
		}
	}
}
