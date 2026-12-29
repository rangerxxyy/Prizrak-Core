package neighbor

import (
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/metacubex/mihomo/log"
)

const (
	tableTTL     = 30 * time.Second
	missInterval = time.Second
)

var (
	mutex   sync.Mutex
	table   map[netip.Addr]net.HardwareAddr
	updated time.Time
)

func Lookup(address netip.Addr) (net.HardwareAddr, bool) {
	address = address.Unmap().WithZone("")

	mutex.Lock()
	defer mutex.Unlock()

	hardware, found := table[address]
	age := time.Since(updated)
	if age > tableTTL || (!found && age > missInterval) {
		fresh, err := load()
		updated = time.Now()
		if err != nil {
			log.Warnln("[Neighbor] load table failed: %s", err)
		} else {
			table = fresh
			hardware, found = table[address]
		}
	}

	return hardware, found
}
