package hydrogen

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestHydrogenBasicAndStale(t *testing.T) {
	c := New[string, int](WithSize[string, int](128), WithStale[string, int](true))
	exp := time.Now().Add(30 * time.Second).Truncate(time.Second)
	c.SetWithExpire("example.com:A", 42, exp)

	v, gotExp, ok := c.GetWithExpire("example.com:A")
	if !ok || v != 42 || !gotExp.Equal(exp) {
		t.Fatalf("unexpected GetWithExpire: v=%d exp=%v ok=%v", v, gotExp, ok)
	}

	// Expired entry is still returned when stale=true (matches DNS stale-while-revalidate).
	past := time.Now().Add(-5 * time.Second).Truncate(time.Second)
	c.SetWithExpire("stale.com:A", 7, past)
	v, gotExp, ok = c.GetWithExpire("stale.com:A")
	if !ok || v != 7 || !gotExp.Equal(past) {
		t.Fatalf("expected stale hit, got v=%d exp=%v ok=%v", v, gotExp, ok)
	}

	// With stale=false, expired entries are dropped on read.
	cStrict := New[string, int](WithSize[string, int](64), WithStale[string, int](false))
	cStrict.SetWithExpire("expired.com:A", 9, past)
	if _, _, ok := cStrict.GetWithExpire("expired.com:A"); ok {
		t.Fatal("expected miss on expired entry when stale=false")
	}

	c.Delete("example.com:A")
	if _, ok := c.Get("example.com:A"); ok {
		t.Fatal("expected miss after Delete")
	}

	c.Clear()
	if c.Len() != 0 || !c.CheckInvariants() {
		t.Fatalf("expected empty valid cache after Clear, len=%d", c.Len())
	}
}

func TestHydrogenScanResistanceAndHotProtection(t *testing.T) {
	c := New[string, int](WithSize[string, int](64), WithShards[string, int](1))
	exp := time.Now().Add(5 * time.Minute)

	// Populate 32 hot keys with repeated hits.
	for i := 0; i < 32; i++ {
		k := fmt.Sprintf("hot-%d.example.com:A", i)
		c.SetWithExpire(k, i, exp)
		for h := 0; h < 6; h++ {
			c.GetWithExpire(k)
		}
	}
	// Flood 500 one-hit scan keys.
	for i := 0; i < 500; i++ {
		k := fmt.Sprintf("scan-%d.invalid:A", i)
		c.SetWithExpire(k, i, exp)
	}
	// Hot keys must survive the 1-hit scan flood!
	survived := 0
	for i := 0; i < 32; i++ {
		k := fmt.Sprintf("hot-%d.example.com:A", i)
		if _, ok := c.Get(k); ok {
			survived++
		}
	}
	if survived < 28 {
		t.Fatalf("expected hot keys to survive 1-hit scan flood, only %d/32 survived", survived)
	}
	if !c.CheckInvariants() {
		t.Fatal("invariants broken after scan flood")
	}
}

func TestHydrogenLongUptimeExpiryAndConcurrency(t *testing.T) {
	c := New[string, int](WithSize[string, int](4096))

	// Verify multi-year expirations (25, 50, 90, 180, 365+ days) have no int32/uint32 wrap.
	for _, days := range []int{25, 50, 90, 180, 365, 1000} {
		exp := time.Now().Add(time.Duration(days) * 24 * time.Hour).Truncate(time.Second)
		k := fmt.Sprintf("long-%dd.example.com:A", days)
		c.SetWithExpire(k, days, exp)
		v, gotExp, ok := c.GetWithExpire(k)
		if !ok || v != days || !gotExp.Equal(exp) {
			t.Fatalf("day %d: unexpected result v=%d exp=%v ok=%v", days, v, gotExp, ok)
		}
	}

	// 16-goroutine concurrent -race stress.
	var wg sync.WaitGroup
	exp := time.Now().Add(2 * time.Minute)
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for step := 0; step < 2000; step++ {
				k := fmt.Sprintf("k-%d-%d", id%4, step%500)
				if step%3 == 0 {
					c.SetWithExpire(k, step, exp)
				} else if step%19 == 0 {
					c.Delete(k)
				} else {
					c.GetWithExpire(k)
				}
			}
		}(g)
	}
	wg.Wait()
	if !c.CheckInvariants() {
		t.Fatal("invariants broken after 16-goroutine concurrent stress")
	}
}

func BenchmarkHydrogenGetSet(b *testing.B) {
	c := New[string, int](WithSize[string, int](4096))
	keys := make([]string, 2048)
	exp := time.Now().Add(5 * time.Minute)
	for i := range keys {
		keys[i] = fmt.Sprintf("domain-%d.example.com:1", i)
		c.SetWithExpire(keys[i], i, exp)
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			k := keys[i&2047]
			if i&7 == 0 {
				c.SetWithExpire(k, i, exp)
			} else {
				c.GetWithExpire(k)
			}
			i++
		}
	})
}
