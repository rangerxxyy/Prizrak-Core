package constant

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestSmartBlockRace(t *testing.T) {
	m := &Metadata{}
	m.SmartBlock.MarkNormal()
	snapshot := m.Clone()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 1000; i++ {
			m.SmartBlock.Block()
		}
	}()
	for i := 0; i < 30; i++ {
		snapshot.SmartBlock.Degrade()
		if _, err := json.Marshal(m); err != nil {
			t.Fatal(err)
		}
	}
	<-done
	snapshot.SmartBlock.Degrade()
	if m.SmartBlock.Load() != "blocked" {
		t.Fatal("degradation overwrote explicit block")
	}
}

func TestSmartBlockJSON(t *testing.T) {
	for _, v := range []string{"", "normal", "blocked", "degraded"} {
		var m Metadata
		want := []byte(`"smartBlock":"` + v + `"`)
		if v != "" {
			if err := json.Unmarshal([]byte("{"+string(want)+"}"), &m); err != nil {
				t.Fatal(err)
			}
		}
		data, err := json.Marshal(&m)
		if err != nil || !bytes.Contains(data, want) {
			t.Fatalf("missing %s: %v", want, err)
		}
	}
}
func TestSmartBlockZeroValue(t *testing.T) {
	var m Metadata
	m.SmartBlock.Degrade()
	if m.SmartBlock.Load() != "degraded" {
		t.Fatal("missing degradation")
	}
	var fresh Metadata
	fresh.SmartBlock.Block()
	if fresh.SmartBlock.Load() != "blocked" {
		t.Fatal("missing block")
	}
}
