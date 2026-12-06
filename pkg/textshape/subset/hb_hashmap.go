package subset

import "math/bits"

// hbHashmapOrder replays the bucket layout of an hb_hashmap_t into which
// distinct keys are inserted once each, without deletions, so that the
// keys can be visited in HarfBuzz' iteration order (bucket order). Where
// HarfBuzz picks the first of equal candidates while iterating a hash
// map, the result depends on this order.
// HarfBuzz equivalent: hb_hashmap_t in hb-map.hh:43-560 (alloc,
// set_with_hash, prime_for, iter)
type hbHashmapOrder struct {
	mask, prime           uint32
	maxChainLength        uint32
	population, occupancy uint32
	used                  []bool
	hashes                []uint32
	keys                  []int
}

// hbPrimeMod is the prime_mod table of hb_hashmap_t::prime_for.
var hbPrimeMod = [32]uint32{
	1, 2, 3, 7, 13, 31, 61, 127, 251, 509, 1021, 2039, 4093, 8191, 16381,
	32749, 65521, 131071, 262139, 524287, 1048573, 2097143, 4194301,
	8388593, 16777213, 33554393, 67108859, 134217689, 268435399,
	536870909, 1073741789, 2147483647,
}

// hbBitStorage is hb_bit_storage: the number of bits needed for v.
func hbBitStorage(v uint32) uint32 { return uint32(bits.Len32(v)) }

// alloc is hb_hashmap_t::alloc.
func (m *hbHashmapOrder) alloc(newPopulation uint32) {
	if newPopulation != 0 && newPopulation+newPopulation/2 < m.mask {
		return
	}
	power := hbBitStorage(max(max(m.population, newPopulation)*2, 4))
	newSize := uint32(1) << power
	oldUsed, oldHashes, oldKeys := m.used, m.hashes, m.keys
	m.population, m.occupancy = 0, 0
	m.mask = newSize - 1
	if power >= uint32(len(hbPrimeMod)) {
		m.prime = hbPrimeMod[len(hbPrimeMod)-1]
	} else {
		m.prime = hbPrimeMod[power]
	}
	m.maxChainLength = power * 2
	m.used = make([]bool, newSize)
	m.hashes = make([]uint32, newSize)
	m.keys = make([]int, newSize)
	for i := range oldUsed {
		if oldUsed[i] {
			m.insert(oldHashes[i], oldKeys[i])
		}
	}
}

// insert adds a key that is not in the map yet with its hash.
// HarfBuzz equivalent: hb_hashmap_t::set_with_hash in hb-map.hh:269-329
func (m *hbHashmapOrder) insert(hash uint32, key int) {
	if m.occupancy+m.occupancy/2 >= m.mask {
		m.alloc(0)
	}
	hash &= 0x3FFFFFFF
	i := hash % m.prime
	length, step := uint32(0), uint32(0)
	for m.used[i] {
		step++
		i = (i + step) & m.mask
		length++
	}
	m.used[i] = true
	m.hashes[i] = hash
	m.keys[i] = key
	m.occupancy++
	m.population++
	if length > m.maxChainLength && m.occupancy > m.mask/8 {
		m.alloc(m.mask - 8)
	}
}

// order returns the keys in iteration order.
func (m *hbHashmapOrder) order() []int {
	out := make([]int, 0, m.population)
	for i, u := range m.used {
		if u {
			out = append(out, m.keys[i])
		}
	}
	return out
}

// hbHashBools is hb_hash of an hb_vector_t<bool>: FNV-1a over the
// elements, each hashed as an integer (Knuth's multiplicative hash).
// HarfBuzz equivalent: hb_array_t::hash in hb-array.hh:147-158, hb_hash
// of integers in hb-algs.hh:537
func hbHashBools(v []bool) uint32 {
	cur := uint32(0x84222325)
	for _, b := range v {
		var h uint32
		if b {
			h = 2654435761
		}
		cur ^= h
		cur *= 16777619
	}
	return cur
}
