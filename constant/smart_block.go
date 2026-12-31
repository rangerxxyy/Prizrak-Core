package constant

import (
	"encoding/json"

	"github.com/metacubex/mihomo/common/atomic"
)

// SmartBlockState shares a connection's verdict across metadata snapshots.
// Only the cell is mutated once a tracker is visible to other goroutines.
type SmartBlockState struct {
	value *atomic.TypedValue[string]
}

// Init must run before publishing the metadata to the tracker manager.
func (s *SmartBlockState) Init() {
	if s.value == nil {
		s.value = new(atomic.TypedValue[string])
	}
}

func (s SmartBlockState) Load() string {
	if s.value == nil {
		return ""
	}
	return s.value.Load()
}

func (s *SmartBlockState) Block() {
	s.Init()
	s.value.Store("blocked")
}

// A background quality decision must not undo an explicit user block.
func (s *SmartBlockState) Degrade() {
	s.Init()
	s.value.CompareAndSwap("normal", "degraded")
	s.value.CompareAndSwap("", "degraded")
}

func (s SmartBlockState) MarshalJSON() ([]byte, error) { return json.Marshal(s.Load()) }

func (s *SmartBlockState) UnmarshalJSON(b []byte) error {
	var v string
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	s.Init()
	s.value.Store(v)
	return nil
}

func (s *SmartBlockState) MarkNormal() {
	s.Init()
	s.value.Store("normal")
}
