package trie

import (
	"bytes"
	"fmt"
	"reflect"
	"testing"
	"testing/iotest"
)

func TestDomainBlocks(t *testing.T) {
	var builder DomainSetBuilder
	for i := 0; i < 5000; i++ {
		if err := builder.Insert(fmt.Sprintf("test-long-prefix-for-blocks-%d.subdomain.example", i)); err != nil {
			t.Fatal(err)
		}
	}
	s := builder.Build()
	if len(s.leaves) <= 512 || len(s.labelBitmap) <= 512 {
		t.Fatal("fixture too small")
	}
	var b bytes.Buffer
	if err := s.WriteBin(&b); err != nil {
		t.Fatal(err)
	}
	r, err := ReadDomainSetBin(iotest.OneByteReader(bytes.NewReader(b.Bytes())))
	if err != nil || !reflect.DeepEqual(s, r) {
		t.Fatalf("roundtrip: %v", err)
	}
	for _, end := range []int{9 + 4095, 17 + 8*len(s.leaves) + 4095, b.Len() - 1} {
		if _, err := ReadDomainSetBin(bytes.NewReader(b.Bytes()[:end])); err == nil {
			t.Fatal("truncated data accepted")
		}
	}
}
