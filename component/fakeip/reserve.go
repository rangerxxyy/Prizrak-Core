package fakeip

const reserveSize = 1024

func (p *Pool) reserve() {
	cache, ok := p.store.(*cachefileStore)
	if !ok {
		return
	}
	if p.quota <= reserveSize/2 {
		mark := p.offset
		for step := 0; step < reserveSize; step++ {
			if mark = mark.Next(); !mark.Less(p.last) {
				mark = p.first
			}
		}
		cache.PutByHost(offsetKey, mark)
		p.quota = reserveSize
	}
	p.quota--
}
