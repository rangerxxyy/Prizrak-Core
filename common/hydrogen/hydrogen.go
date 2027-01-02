package hydrogen

import (
	"hash/maphash"
	"sync"
	"time"
)

const (
	defaultSize      = 4096
	maxShards        = 16
	maxFreq          = 3
	defaultAnchorCap = 8
	defaultAgeShift  = 2 // lazy sketch aging every 4 misses
)

// Option configures a Hydrogen cache instance.
type Option[K ~string, V any] func(*Hydrogen[K, V])

// WithSize sets the maximum number of cached entries (default 4096).
func WithSize[K ~string, V any](maxSize int) Option[K, V] {
	return func(h *Hydrogen[K, V]) {
		if maxSize > 0 {
			h.maxSize = maxSize
		}
	}
}

// WithShards sets the shard count (0 = adaptive power-of-2 up to 16).
func WithShards[K ~string, V any](shards int) Option[K, V] {
	return func(h *Hydrogen[K, V]) {
		if shards >= 0 {
			h.reqShards = shards
		}
	}
}

// WithStale controls whether GetWithExpire returns expired entries so callers
// (such as DNS stale-while-revalidate) can inspect expiry and refresh asynchronously.
func WithStale[K ~string, V any](stale bool) Option[K, V] {
	return func(h *Hydrogen[K, V]) {
		h.stale = stale
	}
}

type hCell[K ~string, V any] struct {
	key        K
	val        V
	expireUnix int64
	hash       uint64
	older      uint32
	newer      uint32
	chain      uint32
	freq       uint8 // SIEVE recency (0..3)
	est        uint8 // L1-resident hit counter (1..15), written back to sketch on evict
	flags      uint8 // bit0: ghost-promoted
}

type hShard[K ~string, V any] struct {
	mu sync.Mutex

	nodes      []hCell[K, V]
	buckets    []uint32
	bktMask    uint32
	sketch     []uint8
	sketchMask uint32
	agePos     uint32
	ghost      []uint32
	ghostMask  uint32

	head      uint32
	tail      uint32
	hand      uint32
	free      uint32
	used      int
	capacity  int
	stale     bool
	missTick  uint32
	ghostEWMA int32

	// 64-byte trailing pad isolates shards on both 64B (x86_64) and 128B (ARM64) cache lines.
	_ [64]byte
}

// Hydrogen is the production HYDROGEN v10s adaptive DNS cache engine.
// It combines:
//   - Adaptive power-of-2 cache-line-padded sharding (low multicore contention)
//   - Preallocated flat node arena + open-chained hash buckets + free list (0 steady-state allocs)
//   - Write-Back L1 Frequency (zero sketch/ghost touches on cache hits)
//   - 1-byte Dual-Timescale Sketch (recent + long EMA with O(1) lazy aging)
//   - 4-byte Direct-Mapped Ghost Ring + ghostEWMA working-set shift adaptation
//   - Pre-eviction Atomic Admission Gate with pure 1-hit scan shield & hot-anchor protection
type Hydrogen[K ~string, V any] struct {
	seed      maphash.Seed
	shards    []hShard[K, V]
	fast      *hShard[K, V]
	mask      uint32
	maxSize   int
	reqShards int
	stale     bool
}

// New creates a new HYDROGEN v10s cache.
func New[K ~string, V any](options ...Option[K, V]) *Hydrogen[K, V] {
	h := &Hydrogen[K, V]{
		seed:    maphash.MakeSeed(),
		maxSize: defaultSize,
		stale:   true,
	}
	for _, opt := range options {
		opt(h)
	}
	if h.maxSize < 16 {
		h.maxSize = 16
	}

	shards := h.reqShards
	if shards == 0 {
		switch {
		case h.maxSize >= 2048:
			shards = 16
		case h.maxSize >= 1024:
			shards = 8
		case h.maxSize >= 512:
			shards = 4
		case h.maxSize >= 256:
			shards = 2
		default:
			shards = 1
		}
	}
	if shards > maxShards {
		shards = maxShards
	}
	p := 1
	for p*2 <= shards && h.maxSize/(p*2) >= 16 {
		p *= 2
	}
	shards = p

	h.shards = make([]hShard[K, V], shards)
	h.mask = uint32(shards - 1)
	if shards == 1 {
		h.fast = &h.shards[0]
	}

	perShard := (h.maxSize + shards - 1) / shards
	if perShard < 16 {
		perShard = 16
	}
	for i := range h.shards {
		h.shards[i].init(perShard, h.stale)
	}
	return h
}

func prevPow2(n int) int {
	p := 1
	for p*2 <= n {
		p <<= 1
	}
	return p
}

func (s *hShard[K, V]) init(capEntries int, stale bool) {
	s.capacity = capEntries
	s.stale = stale

	bktLen := prevPow2(capEntries * 2)
	if bktLen < capEntries {
		bktLen <<= 1
	}
	sketchLen := prevPow2(capEntries * 2)
	if sketchLen < 64 {
		sketchLen = 64
	}
	ghostLen := prevPow2(capEntries)
	if ghostLen < 32 {
		ghostLen = 32
	}

	s.nodes = make([]hCell[K, V], capEntries+1)
	s.buckets = make([]uint32, bktLen)
	s.bktMask = uint32(bktLen - 1)
	s.sketch = make([]uint8, sketchLen)
	s.sketchMask = uint32(sketchLen - 1)
	s.ghost = make([]uint32, ghostLen)
	s.ghostMask = uint32(ghostLen - 1)
	s.resetLists()
}

func (s *hShard[K, V]) resetLists() {
	var zeroK K
	var zeroV V
	s.head = 0
	s.tail = 0
	s.hand = 0
	s.free = 0
	s.used = 0
	s.missTick = 0
	s.ghostEWMA = 0
	s.agePos = 0
	for i := range s.buckets {
		s.buckets[i] = 0
	}
	for i := range s.sketch {
		s.sketch[i] = 0
	}
	for i := range s.ghost {
		s.ghost[i] = 0
	}
	for i := 1; i <= s.capacity; i++ {
		s.nodes[i] = hCell[K, V]{
			key:   zeroK,
			val:   zeroV,
			chain: s.free,
		}
		s.free = uint32(i)
	}
}

func (h *Hydrogen[K, V]) hashKey(key K) uint64 {
	return maphash.String(h.seed, string(key))
}

func (h *Hydrogen[K, V]) shardFor(hash uint64) *hShard[K, V] {
	if h.fast != nil {
		return h.fast
	}
	return &h.shards[uint32(hash>>16)&h.mask]
}

func (s *hShard[K, V]) unlink(i uint32) {
	x := &s.nodes[i]
	if s.hand == i {
		s.hand = x.newer
	}
	if x.older == 0 {
		s.head = x.newer
	} else {
		s.nodes[x.older].newer = x.newer
	}
	if x.newer == 0 {
		s.tail = x.older
	} else {
		s.nodes[x.newer].older = x.older
	}
}

func (s *hShard[K, V]) appendNode(i uint32) {
	x := &s.nodes[i]
	x.newer = 0
	x.older = s.tail
	if x.older == 0 {
		s.head = i
	} else {
		s.nodes[x.older].newer = i
	}
	s.tail = i
}

func (s *hShard[K, V]) drop(i uint32, evict bool) {
	var zeroK K
	var zeroV V
	x := &s.nodes[i]
	h := x.hash
	h1 := uint32(h >> 32)
	if evict {
		if x.est > 1 {
			si := h1 & s.sketchMask
			b := s.sketch[si]
			lng := b >> 4
			wb := x.est >> 1
			if wb > lng {
				if wb > 15 {
					wb = 15
				}
				s.sketch[si] = (wb << 4) | (b & 0x0f)
			}
		}
		tag := uint32(h) & 0xffff
		if tag == 0 {
			tag = 1
		}
		s.ghost[h1&s.ghostMask] = (tag << 16) | (s.missTick & 0xffff)
	}
	s.unlink(i)
	bkt := h1 & s.bktMask
	prev := &s.buckets[bkt]
	for *prev != i {
		prev = &s.nodes[*prev].chain
	}
	*prev = x.chain
	s.used--
	*x = hCell[K, V]{
		key:   zeroK,
		val:   zeroV,
		chain: s.free,
	}
	s.free = i
}

// nextVictimMut advances the SIEVE hand and returns the next evictable node and its score.
// Returns score = -1 if the entry is already expired (free reclamation).
func (s *hShard[K, V]) nextVictimMut(nowSec int64) (uint32, int) {
	if s.head == 0 {
		return 0, 0
	}
	nodes := s.nodes
	for j := 0; ; j++ {
		i := s.hand
		if i == 0 {
			i = s.head
		}
		x := &nodes[i]
		s.hand = x.newer
		if x.expireUnix > 0 && nowSec >= x.expireUnix {
			return i, -1
		}
		if x.freq == 0 || j >= 7 {
			return i, int(x.est) << 5
		}
		x.freq--
		if x.est > 1 {
			x.est--
		}
	}
}

// Get retrieves the value for key if present.
func (h *Hydrogen[K, V]) Get(key K) (V, bool) {
	v, _, ok := h.GetWithExpire(key)
	return v, ok
}

// GetWithExpire retrieves the value and expiration timestamp for key.
// On cache hit, executes the zero-overhead L1 Write-Back Frequency path (no sketch/ghost writes).
func (h *Hydrogen[K, V]) GetWithExpire(key K) (V, time.Time, bool) {
	var zeroV V
	hv := h.hashKey(key)
	s := h.shardFor(hv)
	h1 := uint32(hv >> 32)
	bkt := h1 & s.bktMask

	s.mu.Lock()
	nodes := s.nodes
	for i := s.buckets[bkt]; i != 0; i = nodes[i].chain {
		x := &nodes[i]
		if x.hash != hv || x.key != key {
			continue
		}
		if !s.stale && x.expireUnix > 0 && time.Now().Unix() >= x.expireUnix {
			s.drop(i, false)
			s.mu.Unlock()
			return zeroV, time.Time{}, false
		}
		if x.freq < maxFreq {
			x.freq++
		}
		if x.est < 15 {
			x.est++
		}
		val := x.val
		exp := x.expireUnix
		s.mu.Unlock()
		return val, time.Unix(exp, 0), true
	}
	s.mu.Unlock()
	return zeroV, time.Time{}, false
}

// Set stores key -> value with no explicit expiration.
func (h *Hydrogen[K, V]) Set(key K, value V) {
	h.SetWithExpire(key, value, time.Unix(0, 0))
}

// SetWithExpire stores key -> value with expiration time `expire`.
func (h *Hydrogen[K, V]) SetWithExpire(key K, value V, expire time.Time) {
	hv := h.hashKey(key)
	s := h.shardFor(hv)
	h1 := uint32(hv >> 32)
	bkt := h1 & s.bktMask
	expUnix := expire.Unix()
	if expire.IsZero() {
		expUnix = 0
	}

	s.mu.Lock()
	nodes := s.nodes

	// Fast path: update existing entry in-place without triggering eviction.
	for i := s.buckets[bkt]; i != 0; i = nodes[i].chain {
		x := &nodes[i]
		if x.hash == hv && x.key == key {
			x.val = value
			x.expireUnix = expUnix
			if x.freq < maxFreq {
				x.freq++
			}
			if x.est < 15 {
				x.est++
			}
			s.mu.Unlock()
			return
		}
	}

	// Cache miss insertion path: O(1) lazy aging + 4-byte ghost + 1-byte dual-timescale sketch.
	s.missTick++
	if s.missTick&((1<<defaultAgeShift)-1) == 0 {
		p := s.agePos & s.sketchMask
		b := s.sketch[p]
		if b != 0 {
			rec := b & 0x0f
			lng := b >> 4
			newLng := (lng + rec + 1) >> 1
			if newLng > 15 {
				newLng = 15
			}
			s.sketch[p] = newLng << 4
		}
		s.agePos++
	}

	tag := uint32(hv) & 0xffff
	if tag == 0 {
		tag = 1
	}
	gIdx := h1 & s.ghostMask
	ghostHit := false
	var ghostAge uint32
	if ge := s.ghost[gIdx]; ge != 0 && ge>>16 == tag {
		s.ghost[gIdx] = 0
		ghostHit = true
		ghostAge = (s.missTick - (ge & 0xffff)) & 0xffff
		s.ghostEWMA += (256 - s.ghostEWMA) >> 4
	} else {
		s.ghostEWMA -= s.ghostEWMA >> 5
	}

	sIdx := h1 & s.sketchMask
	sb := s.sketch[sIdx]
	rec := sb & 0x0f
	if rec < 15 {
		rec++
		s.sketch[sIdx] = (sb & 0xf0) | rec
	}
	lng := sb >> 4

	// Pre-eviction atomic admission gate when shard is full.
	if s.free == 0 {
		nowSec := time.Now().Unix()
		v, sc := s.nextVictimMut(nowSec)
		if v == 0 {
			s.mu.Unlock()
			return
		}
		if sc >= 0 && !ghostHit {
			inFreqScore := int(rec)<<1 + int(lng)
			if rec >= 2 && rec > lng {
				inFreqScore++
			}
			inScore := inFreqScore << 4
			if expUnix > 0 {
				ttlSec := expUnix - nowSec
				if ttlSec >= 30 {
					inScore += 3
				} else if ttlSec <= 5 {
					inScore -= 3
				}
			}
			isPureOneHit := rec == 1 && lng == 0
			vx := &nodes[v]
			anchorBlocked := vx.est >= defaultAnchorCap && inFreqScore < 4
			if anchorBlocked || (isPureOneHit && vx.est >= 2) || inScore < sc {
				if vx.freq == 0 && vx.est > 1 {
					vx.est >>= 1
				}
				s.mu.Unlock()
				return
			}
		}
		s.drop(v, true)
	}

	i := s.free
	x := &nodes[i]
	s.free = x.chain

	var initFreq uint8
	var flags uint8
	initEst := rec + (lng >> 1)
	if initEst < 1 {
		initEst = 1
	}
	if initEst > 15 {
		initEst = 15
	}
	if ghostHit {
		flags = 1
		if ghostAge <= uint32(s.capacity*2) {
			initFreq = 1
			if initEst < 2 {
				initEst = 2
			}
		}
	} else if s.ghostEWMA >= 28 && rec >= 2 {
		initFreq = 1
	}

	*x = hCell[K, V]{
		key:        key,
		val:        value,
		expireUnix: expUnix,
		hash:       hv,
		chain:      s.buckets[bkt],
		freq:       initFreq,
		est:        initEst,
		flags:      flags,
	}
	s.buckets[bkt] = i
	s.appendNode(i)
	s.used++
	s.mu.Unlock()
}

// Delete removes key from the cache if present.
func (h *Hydrogen[K, V]) Delete(key K) {
	hv := h.hashKey(key)
	s := h.shardFor(hv)
	h1 := uint32(hv >> 32)
	bkt := h1 & s.bktMask

	s.mu.Lock()
	for i := s.buckets[bkt]; i != 0; i = s.nodes[i].chain {
		if s.nodes[i].hash == hv && s.nodes[i].key == key {
			s.drop(i, false)
			break
		}
	}
	s.mu.Unlock()
}

// Clear removes all entries and resets internal sketch/ghost state across all shards.
func (h *Hydrogen[K, V]) Clear() {
	for i := range h.shards {
		s := &h.shards[i]
		s.mu.Lock()
		s.resetLists()
		s.mu.Unlock()
	}
}

// Len returns the current number of cached entries across all shards.
func (h *Hydrogen[K, V]) Len() int {
	total := 0
	for i := range h.shards {
		s := &h.shards[i]
		s.mu.Lock()
		total += s.used
		s.mu.Unlock()
	}
	return total
}

// CheckInvariants verifies structural integrity across every shard (list symmetry,
// free-list accounting, hash bucket count, and SIEVE hand validity).
func (h *Hydrogen[K, V]) CheckInvariants() bool {
	for i := range h.shards {
		s := &h.shards[i]
		s.mu.Lock()
		fwdCnt := 0
		handFound := s.hand == 0
		var prev uint32
		for j := s.head; j != 0; j = s.nodes[j].newer {
			fwdCnt++
			if fwdCnt > s.capacity || s.nodes[j].older != prev {
				s.mu.Unlock()
				return false
			}
			if j == s.hand {
				handFound = true
			}
			prev = j
		}
		if prev != s.tail || fwdCnt != s.used || !handFound {
			s.mu.Unlock()
			return false
		}
		freeCnt := 0
		for j := s.free; j != 0; j = s.nodes[j].chain {
			freeCnt++
			if freeCnt > s.capacity {
				s.mu.Unlock()
				return false
			}
		}
		if freeCnt+s.used != s.capacity {
			s.mu.Unlock()
			return false
		}
		bktCnt := 0
		for _, head := range s.buckets {
			for j := head; j != 0; j = s.nodes[j].chain {
				bktCnt++
				if bktCnt > s.capacity {
					s.mu.Unlock()
					return false
				}
			}
		}
		if bktCnt != s.used {
			s.mu.Unlock()
			return false
		}
		s.mu.Unlock()
	}
	return true
}
