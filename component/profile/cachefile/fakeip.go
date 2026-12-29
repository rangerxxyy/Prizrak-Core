package cachefile

import (
	"net/netip"
	"sync"
	"time"

	"github.com/metacubex/mihomo/log"

	"github.com/metacubex/bbolt"
	"golang.org/x/exp/maps"
)

const fakeIpBatchDelay = 100 * time.Millisecond

type FakeIpStore struct {
	*CacheFile
	bucketName []byte

	mutex        sync.Mutex
	writeMutex   sync.Mutex
	pendingHosts map[string]netip.Addr
	pendingIPs   map[netip.Addr]string
	wake         chan struct{}
}

func newFakeIpStore(cache *CacheFile, bucketName []byte) *FakeIpStore {
	store := &FakeIpStore{
		CacheFile:    cache,
		bucketName:   bucketName,
		pendingHosts: make(map[string]netip.Addr),
		pendingIPs:   make(map[netip.Addr]string),
		wake:         make(chan struct{}, 1),
	}
	go store.worker()
	return store
}

func (c *CacheFile) initFakeIpStores() {
	c.fakeIpOnce.Do(func() {
		c.fakeIpStore = newFakeIpStore(c, bucketFakeip)
		c.fakeIpStore6 = newFakeIpStore(c, bucketFakeip6)
	})
}

func (c *CacheFile) FakeIpStore() *FakeIpStore {
	c.initFakeIpStores()
	return c.fakeIpStore
}

func (c *CacheFile) FakeIpStore6() *FakeIpStore {
	c.initFakeIpStores()
	return c.fakeIpStore6
}

func (c *FakeIpStore) GetByHost(host string) (ip netip.Addr, exist bool) {
	c.mutex.Lock()
	pending, found := c.pendingHosts[host]
	c.mutex.Unlock()
	if found {
		return pending, pending.IsValid()
	}

	if c.DB == nil {
		return
	}
	c.DB.View(func(t *bbolt.Tx) error {
		if bucket := t.Bucket(c.bucketName); bucket != nil {
			if value := bucket.Get([]byte(host)); value != nil {
				ip, exist = netip.AddrFromSlice(value)
			}
		}
		return nil
	})
	return
}

func (c *FakeIpStore) PutByHost(host string, ip netip.Addr) {
	if c.DB == nil {
		return
	}
	c.mutex.Lock()
	c.pendingHosts[host] = ip
	c.mutex.Unlock()
	c.notify()
}

func (c *FakeIpStore) GetByIP(ip netip.Addr) (host string, exist bool) {
	c.mutex.Lock()
	pending, found := c.pendingIPs[ip]
	c.mutex.Unlock()
	if found {
		return pending, pending != ""
	}

	if c.DB == nil {
		return
	}
	c.DB.View(func(t *bbolt.Tx) error {
		if bucket := t.Bucket(c.bucketName); bucket != nil {
			if value := bucket.Get(ip.AsSlice()); value != nil {
				host, exist = string(value), true
			}
		}
		return nil
	})
	return
}

func (c *FakeIpStore) PutByIP(ip netip.Addr, host string) {
	if c.DB == nil {
		return
	}
	c.mutex.Lock()
	c.pendingIPs[ip] = host
	c.mutex.Unlock()
	c.notify()
}

func (c *FakeIpStore) DelByIP(ip netip.Addr) {
	if c.DB == nil {
		return
	}
	host, exist := c.GetByIP(ip)
	c.mutex.Lock()
	c.pendingIPs[ip] = ""
	if exist {
		c.pendingHosts[host] = netip.Addr{}
	}
	c.mutex.Unlock()
	c.notify()
}

func (c *FakeIpStore) FlushFakeIP() error {
	if c.DB == nil {
		return nil
	}
	c.writeMutex.Lock()
	defer c.writeMutex.Unlock()

	c.mutex.Lock()
	maps.Clear(c.pendingHosts)
	maps.Clear(c.pendingIPs)
	c.mutex.Unlock()

	return c.DB.Update(func(t *bbolt.Tx) error {
		if t.Bucket(c.bucketName) == nil {
			return nil
		}
		return t.DeleteBucket(c.bucketName)
	})
}

func (c *FakeIpStore) Sync() error {
	if c.DB == nil {
		return nil
	}
	c.writeMutex.Lock()
	defer c.writeMutex.Unlock()

	c.mutex.Lock()
	hosts, ips := maps.Clone(c.pendingHosts), maps.Clone(c.pendingIPs)
	c.mutex.Unlock()
	if len(hosts) == 0 && len(ips) == 0 {
		return nil
	}

	err := c.DB.Update(func(t *bbolt.Tx) error {
		bucket, err := t.CreateBucketIfNotExists(c.bucketName)
		if err != nil {
			return err
		}
		for host, ip := range hosts {
			if ip.IsValid() {
				err = bucket.Put([]byte(host), ip.AsSlice())
			} else {
				err = bucket.Delete([]byte(host))
			}
			if err != nil {
				return err
			}
		}
		for ip, host := range ips {
			if host != "" {
				err = bucket.Put(ip.AsSlice(), []byte(host))
			} else {
				err = bucket.Delete(ip.AsSlice())
			}
			if err != nil {
				return err
			}
		}
		return nil
	})

	c.mutex.Lock()
	maps.DeleteFunc(c.pendingHosts, func(host string, ip netip.Addr) bool {
		written, found := hosts[host]
		return found && written == ip
	})
	maps.DeleteFunc(c.pendingIPs, func(ip netip.Addr, host string) bool {
		written, found := ips[ip]
		return found && written == host
	})
	c.mutex.Unlock()

	return err
}

func (c *FakeIpStore) notify() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *FakeIpStore) worker() {
	for range c.wake {
		time.Sleep(fakeIpBatchDelay)
		if err := c.Sync(); err != nil {
			log.Warnln("[CacheFile] write cache to %s failed: %s", c.DB.Path(), err.Error())
		}
	}
}
