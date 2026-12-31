package lightgbm

import (
	"sync"
	"testing"
)

func TestConcurrentKeywordPriority(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			host := apiServiceKeywords[0] + "." + dnsServiceKeywords[0] + ".example"
			if got := extractDomainTypeFeature(host); got != 104 {
				t.Errorf("domain type = %d, want DNS priority", got)
			}
		}()
	}
	wg.Wait()
}
