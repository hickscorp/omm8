package raster

// omap is a map that remembers insertion order:
// setting an existing key keeps its place, deleting then setting moves it
// to the end. The screen depends on that order where two things tie (the
// most common colour, two characters on one cell).
type omap[K comparable, V any] struct {
	idx  map[K]int
	ents []entry[K, V]
	dead int
}

// entry is one slot of an omap. A deleted entry stays, not live, until
// the map compacts.
type entry[K comparable, V any] struct {
	key  K
	val  V
	live bool
}

// newOmap returns an empty map.
func newOmap[K comparable, V any]() *omap[K, V] {
	return &omap[K, V]{idx: map[K]int{}}
}

// Len is the number of live entries.
func (m *omap[K, V]) Len() int { return len(m.idx) }

// Get returns the value of k.
func (m *omap[K, V]) Get(k K) (V, bool) {
	if i, ok := m.idx[k]; ok {
		return m.ents[i].val, true
	}
	var zero V
	return zero, false
}

// Set stores v under k; a new key goes last, an existing key keeps its place.
func (m *omap[K, V]) Set(k K, v V) {
	if i, ok := m.idx[k]; ok {
		m.ents[i].val = v
		return
	}
	m.idx[k] = len(m.ents)
	m.ents = append(m.ents, entry[K, V]{k, v, true})
}

// Delete removes k, compacting when many entries are dead.
func (m *omap[K, V]) Delete(k K) {
	i, ok := m.idx[k]
	if !ok {
		return
	}
	delete(m.idx, k)
	m.ents[i] = entry[K, V]{}
	m.dead++
	if m.dead > 64 && m.dead > len(m.ents)/2 {
		m.compact()
	}
}

// DeleteFunc deletes every entry for which del returns true.
func (m *omap[K, V]) DeleteFunc(del func(K, V) bool) {
	var gone []K // Delete may compact: never while iterating
	for _, e := range m.ents {
		if e.live && del(e.key, e.val) {
			gone = append(gone, e.key)
		}
	}
	for _, k := range gone {
		m.Delete(k)
	}
}

// First returns the oldest entry.
func (m *omap[K, V]) First() (K, bool) {
	for _, e := range m.ents {
		if e.live {
			return e.key, true
		}
	}
	var zero K
	return zero, false
}

// All calls f for each entry, oldest first, until f returns false.
func (m *omap[K, V]) All(f func(K, V) bool) {
	for _, e := range m.ents {
		if e.live && !f(e.key, e.val) {
			return
		}
	}
}

// Clear removes every entry.
func (m *omap[K, V]) Clear() {
	clear(m.ents) // drop the references
	clear(m.idx)
	m.ents = m.ents[:0]
	m.dead = 0
}

// compact drops the dead entries, keeping the order of the live ones.
func (m *omap[K, V]) compact() {
	live := m.ents[:0]
	for _, e := range m.ents {
		if e.live {
			m.idx[e.key] = len(live)
			live = append(live, e)
		}
	}
	clear(m.ents[len(live):])
	m.ents = live
	m.dead = 0
}

// Counter counts values and returns the most common one, the first seen
// winning a tie, so a reading that depends on it is the same every time.
// The zero Counter is ready to use.
type Counter[K comparable] struct {
	n     map[K]int
	order []K
}

// Add counts one more k.
func (c *Counter[K]) Add(k K) {
	if c.n == nil {
		c.n = map[K]int{}
	}
	if c.n[k] == 0 {
		c.order = append(c.order, k)
	}
	c.n[k]++
}

// MostCommon returns the value counted most, false if none.
func (c *Counter[K]) MostCommon() (K, bool) {
	var best K
	top := 0
	for _, k := range c.order {
		if c.n[k] > top {
			best, top = k, c.n[k]
		}
	}
	return best, top > 0
}
