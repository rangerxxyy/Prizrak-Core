package dns

import (
	"testing"
	"time"

	"github.com/metacubex/mihomo/common/hydrogen"

	D "github.com/miekg/dns"
)

func TestConfigNewCacheHydrogen(t *testing.T) {
	for _, alg := range []string{"hydrogen", "HYDROGEN"} {
		c := Config{CacheAlgorithm: alg, CacheMaxSize: 512}.newCache()
		if _, ok := c.(*hydrogen.Hydrogen[string, *D.Msg]); !ok {
			t.Fatalf("alg=%q: expected *hydrogen.Hydrogen cache, got %T", alg, c)
		}
		msg := new(D.Msg)
		msg.SetQuestion("example.com.", D.TypeA)
		exp := time.Now().Add(time.Minute).Truncate(time.Second)
		c.SetWithExpire("example.com.:1", msg, exp)
		got, gotExp, hit := c.GetWithExpire("example.com.:1")
		if !hit || got == nil || !gotExp.Equal(exp) {
			t.Fatalf("alg=%q: unexpected cache lookup hit=%v got=%v exp=%v", alg, hit, got, gotExp)
		}
		c.Clear()
		if _, _, hit := c.GetWithExpire("example.com.:1"); hit {
			t.Fatalf("alg=%q: expected miss after Clear", alg)
		}
	}
}
