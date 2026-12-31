package provider

import (
	"testing"
	"time"

	"github.com/metacubex/mihomo/component/pingconfig"
	C "github.com/metacubex/mihomo/constant"
)

func TestConcurrentProxyRefresh(t *testing.T) {
	nodes, _ := pingProxies(2)
	hc := NewHealthCheck(nodes, "", 100, 0, false, nil)
	defer hc.close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 1000; i++ {
			hc.setProxies(nodes[:i%2])
		}
	}()
	for i := 0; i < 1000; i++ {
		hc.check()
	}
	<-done
}

type closingProxy struct {
	*pingProxy
	onName func()
}

func (p *closingProxy) Name() string {
	if p.onName != nil {
		f := p.onName
		p.onName = nil
		f()
	}
	return p.name
}

func TestCloseDuringPingPlanning(t *testing.T) {
	p := &closingProxy{pingProxy: newPingProxy("node")}
	hc := NewHealthCheck([]C.Proxy{p}, plainURL, 100, 300, false, nil)
	defer pingconfig.Release(hc)
	hc.registerHealthCheckTask(pingURL, nil, "node", 1)
	p.onName = hc.close
	runCycle(hc, pingProfile(pingURL, time.Millisecond, 1), map[C.Proxy]time.Time{})
	next := new(int)
	defer pingconfig.Release(next)
	if !pingconfig.Claim(next, p, pingURL) {
		t.Fatal("closed provider reclaimed node during planning")
	}
}
