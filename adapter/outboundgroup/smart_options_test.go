package outboundgroup

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/metacubex/mihomo/component/smart"
	C "github.com/metacubex/mihomo/constant"
)

func TestSmartDialBatchBoundsWithCustomParams(t *testing.T) {
	// prefix=2, parallel=3, total=10 -> [0,1), [1,2), [2,5), [5,8), [8,10)
	want := [][2]int{{0, 1}, {1, 2}, {2, 5}, {5, 8}, {8, 10}, {0, 0}}
	for i, w := range want {
		b, e := smartDialBatchBoundsWith(10, i, false, 2, 3)
		if b != w[0] || e != w[1] {
			t.Fatalf("iter %d: got [%d,%d), want [%d,%d)", i, b, e, w[0], w[1])
		}
	}

	// pinned always dials 1 by 1 regardless of prefix/parallel
	for i := 0; i < 3; i++ {
		b, e := smartDialBatchBoundsWith(5, i, true, 0, 5)
		if b != i || e != i+1 {
			t.Fatalf("pinned iter %d: got [%d,%d), want [%d,%d)", i, b, e, i, i+1)
		}
	}
}

type optionTestFallback struct{ C.Proxy }

func (optionTestFallback) Name() string { return "DIRECT" }

func TestSmartOptionDefaultsClampingAndMarshalJSON(t *testing.T) {
	s := &Smart{
		GroupBase: NewGroupBase(GroupBaseOption{
			Name: "SMART-TEST", EmptyFallback: optionTestFallback{},
		}),
		maxRetries:          maxRetries,
		parallelDials:       parallelDials,
		deterministicPrefix: deterministicDialPrefix,
		allowedWeight:       smart.AllowedWeight,
		maxDelay:            250,
		connectThreshold:    3.5,
		hostFailTTL:         6 * time.Hour,
		sampleRate:          1,
	}

	raw, err := s.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON() error: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("json.Unmarshal() error: %v", err)
	}

	checks := map[string]any{
		"maxRetries":          float64(maxRetries),
		"parallelDials":       float64(parallelDials),
		"deterministicPrefix": float64(deterministicDialPrefix),
		"allowedWeight":       smart.AllowedWeight,
		"maxDelay":            float64(250),
		"connectThreshold":    3.5,
		"hostFailTTL":         "6h0m0s",
	}
	for k, want := range checks {
		if got := m[k]; got != want {
			t.Fatalf("MarshalJSON[%q] = %#v, want %#v", k, got, want)
		}
	}
}

func TestSmartSelectedConcurrentAccess(t *testing.T) {
	s := &Smart{
		GroupBase: NewGroupBase(GroupBaseOption{
			Name: "SMART-RACE", EmptyFallback: optionTestFallback{},
		}),
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				if j%2 == 0 {
					s.ForceSet("node-a")
				} else {
					s.ForceSet("")
				}
				_ = s.Now()
				_, _ = s.MarshalJSON()
			}
		}(i)
	}
	wg.Wait()
}
