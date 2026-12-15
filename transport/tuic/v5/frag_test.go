package v5

import (
	"bytes"
	"testing"
)

func testFragment(id uint16, total, index uint8, data []byte) *Packet {
	return &Packet{
		PKT_ID:     id,
		FRAG_TOTAL: total,
		FRAG_ID:    index,
		SIZE:       uint16(len(data)),
		DATA:       data,
	}
}

func TestDeFraggerOutOfOrderAndDuplicate(t *testing.T) {
	var d deFragger
	last := testFragment(7, 3, 2, []byte("ghi"))
	first := testFragment(7, 3, 0, []byte("abc"))
	first.ADDR = Address{TYPE: AtypIPv4, ADDR: []byte{192, 0, 2, 1}, PORT: 53}
	if d.Feed(last) != nil || d.Feed(first) != nil || d.Feed(first) != nil {
		t.Fatal("incomplete or duplicate fragment completed a packet")
	}
	got := d.Feed(testFragment(7, 3, 1, []byte("def")))
	if got == nil || string(got.DATA) != "abcdefghi" || got.SIZE != 9 || got.FRAG_TOTAL != 1 || got.FRAG_ID != 0 {
		t.Fatalf("unexpected packet: %+v", got)
	}
	if got.ADDR.PORT != 53 || !bytes.Equal(got.ADDR.ADDR, first.ADDR.ADDR) {
		t.Fatal("first fragment address was not preserved")
	}
	if d.lru.Exist(7) {
		t.Fatal("completed packet retained in cache")
	}
}

func TestDeFraggerResetOnFragmentCountChange(t *testing.T) {
	var d deFragger
	if d.Feed(testFragment(8, 3, 0, []byte("old"))) != nil {
		t.Fatal("unexpected packet")
	}
	if d.Feed(testFragment(8, 2, 1, []byte("new"))) != nil {
		t.Fatal("unexpected packet")
	}
	got := d.Feed(testFragment(8, 2, 0, []byte("a")))
	if got == nil || string(got.DATA) != "anew" || got.SIZE != 4 {
		t.Fatalf("unexpected reset result: %+v", got)
	}
}

func TestDeFraggerSizeLimit(t *testing.T) {
	var d deFragger
	a := bytes.Repeat([]byte{1}, 32768)
	b := bytes.Repeat([]byte{2}, 32768)
	if d.Feed(testFragment(9, 2, 0, a)) != nil || d.Feed(testFragment(9, 2, 1, b)) != nil {
		t.Fatal("oversized packet must be discarded")
	}
	if d.lru.Exist(9) {
		t.Fatal("oversized packet retained in cache")
	}
	if d.Feed(testFragment(9, 2, 0, a)) != nil {
		t.Fatal("unexpected packet")
	}
	got := d.Feed(testFragment(9, 2, 1, b[:32767]))
	if got == nil || len(got.DATA) != maxReassembledPacketSize || int(got.SIZE) != len(got.DATA) {
		t.Fatalf("valid boundary packet rejected: %+v", got)
	}
	if !bytes.Equal(got.DATA[:len(a)], a) || !bytes.Equal(got.DATA[len(a):], b[:32767]) {
		t.Fatal("assembled payload differs")
	}
}

func TestDeFraggerUnfragmentedAndInvalidIndex(t *testing.T) {
	var d deFragger
	packet := testFragment(10, 1, 0, []byte("plain"))
	if d.Feed(packet) != packet {
		t.Fatal("unfragmented packet must pass through")
	}
	if d.Feed(testFragment(11, 2, 2, []byte("bad"))) != nil || d.lru != nil {
		t.Fatal("invalid index must not initialize cache")
	}
}

func BenchmarkDeFraggerFeed(b *testing.B) {
	const count = 16
	const fragmentSize = 1024
	var d deFragger
	fragments := make([]*Packet, count)
	for i := range fragments {
		fragments[i] = testFragment(1, count, uint8(i), make([]byte, fragmentSize))
	}
	b.ReportAllocs()
	b.SetBytes(count * fragmentSize)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, fragment := range fragments {
			d.Feed(fragment)
		}
	}
}
