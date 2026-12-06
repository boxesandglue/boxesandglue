package subset

import (
	"encoding/binary"
	"fmt"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// Partial instancing of CFF2: some axes pinned or limited, others kept.
// The blends of the CharStrings and Private DICTs are rewritten against
// an instanced ItemVariationStore. Each VarData is instanced once with
// identity delta rows; the surviving tuples give, per VarData, a linear
// map from the old per-region deltas to the new ones. The contribution
// that folds into each blend's default value is the old store's region
// scalars at the new default location (the gains).
// HarfBuzz equivalent: the comment of cff2_instancing_plan_t in
// hb-subset-cff2.cc:45-61 (a port of fontTools' instantiateCFF2)

// cff2VarDataTransform maps the deltas of one old VarData onto its
// surviving regions.
// HarfBuzz equivalent: cff2_instancing_plan_t::vardata_transform_t in
// hb-subset-cff2.cc:65-90
type cff2VarDataTransform struct {
	// matrix[j][i]: the share of old delta i in new delta j.
	matrix [][]float32
	// gains are the old region scalars at the new default location.
	gains []float32
	// regions are the surviving regions, parallel to matrix.
	regions []axisTuples
	// regionIndices index the new region list, per new region.
	regionIndices []int
	newMajor      int
	alive         bool
}

// transformDelta returns the delta of new region j from the old deltas
// of one value.
// HarfBuzz equivalent: vardata_transform_t::transform_delta in
// hb-subset-cff2.cc:81-89
func (t *cff2VarDataTransform) transformDelta(j int, deltas []float64) float64 {
	col := t.matrix[j]
	d := 0.0
	for c := 0; c < min(len(col), len(deltas)); c++ {
		d += float64(col[c]) * deltas[c]
	}
	return d
}

// cff2InstancingPlan is the instancing plan of a partially instanced
// CFF2 table: create, noteUse for every retained blend, then finalize.
// HarfBuzz equivalent: cff2_instancing_plan_t in hb-subset-cff2.cc:63-333
type cff2InstancingPlan struct {
	transforms    []cff2VarDataTransform // per old VarData (vsindex)
	newRegions    []axisTuples           // the new region list
	usedMajors    map[int]bool
	newMajorCount int
	origRegions   []axisTuples
}

func (ip *cff2InstancingPlan) hasVariations() bool { return ip.newMajorCount > 0 }

func (ip *cff2InstancingPlan) transform(major int) *cff2VarDataTransform {
	if major < 0 || major >= len(ip.transforms) {
		return nil
	}
	return &ip.transforms[major]
}

// noteUse records that a retained blend refers to VarData major. A
// vsindex that names no VarData is left out.
// HarfBuzz equivalent: cff2_instancing_plan_t::note_use in
// hb-subset-cff2.cc:102-106
func (ip *cff2InstancingPlan) noteUse(major int) {
	if major >= 0 && major < len(ip.transforms) {
		ip.usedMajors[major] = true
	}
}

// remapIVS returns the new vsindex of the old one; a VarData that died
// maps to 0, its blends have become static.
// HarfBuzz equivalent: cff2_instancing_plan_t::remap_ivs in
// hb-subset-cff2.cc:108-114
func (ip *cff2InstancingPlan) remapIVS(old int) int {
	if t := ip.transform(old); t != nil && t.alive {
		return t.newMajor
	}
	return 0
}

// foldDeltas returns the contribution of the old deltas at the new
// default location.
// HarfBuzz equivalent: cff2_instancing_plan_t::fold_deltas in
// hb-subset-cff2.cc:116-124
func (ip *cff2InstancingPlan) foldDeltas(ivs int, deltas []float64) float64 {
	t := ip.transform(ivs)
	if t == nil || len(t.gains) != len(deltas) {
		return 0
	}
	v := 0.0
	for i, g := range t.gains {
		v += float64(g) * deltas[i]
	}
	return v
}

// newCFF2InstancingPlan instances every VarData of the store of c with
// identity delta rows.
// HarfBuzz equivalent: cff2_instancing_plan_t::create in
// hb-subset-cff2.cc:126-195 (without the budget)
func newCFF2InstancingPlan(c *ot.CFF2, p *Plan) (*cff2InstancingPlan, error) {
	vs := c.VarStore
	ip := &cff2InstancingPlan{usedMajors: make(map[int]bool)}
	majorCount := vs.VarDataCount()
	ip.transforms = make([]cff2VarDataTransform, majorCount)
	var ok bool
	if ip.origRegions, ok = regionsOfStore(c.VarStoreData, p.axesOldIndexTagMap); !ok {
		return nil, fmt.Errorf("CFF2: invalid VarRegionList")
	}
	for m := 0; m < majorCount; m++ {
		k := vs.RegionIndexCount(m)
		t := &ip.transforms[m]
		t.gains = vs.RegionScalars(m, p.normalizedCoords, k)

		var tuples tupleVariations
		for r := 0; r < k; r++ {
			tuple := tupleDelta{
				indices: make([]bool, k),
				deltasX: make([]float32, k),
			}
			for i := range tuple.indices {
				tuple.indices[i] = true
			}
			tuple.deltasX[r] = 1
			ri := vs.RegionIndex(m, r)
			if ri < 0 || ri >= len(ip.origRegions) {
				return nil, fmt.Errorf("CFF2: VarData %d refers to region %d of %d", m, ri, len(ip.origRegions))
			}
			tuple.axisTuples = ip.origRegions[ri].clone()
			tuples.tupleVars = append(tuples.tupleVars, tuple)
		}
		tuples.instantiate(p.axesLocation, p.axesTripleDistances)

		// The solver can split a region into several; the surviving
		// tuples' columns are kept.
		for _, tuple := range tuples.tupleVars {
			if len(tuple.deltasX) != k {
				return nil, fmt.Errorf("CFF2: instanced VarData %d has %d deltas, want %d", m, len(tuple.deltasX), k)
			}
			t.matrix = append(t.matrix, append([]float32(nil), tuple.deltasX...))
			t.regions = append(t.regions, tuple.axisTuples)
		}
	}
	return ip, nil
}

// finalize decides which VarData survive, numbers them, and builds the
// new region list: the surviving original regions first, in their
// original order, then the regions the solver split off, in order of
// appearance.
// HarfBuzz equivalent: cff2_instancing_plan_t::finalize in
// hb-subset-cff2.cc:197-266
func (ip *cff2InstancingPlan) finalize() {
	for m := range ip.transforms {
		t := &ip.transforms[m]
		t.alive = len(t.matrix) > 0 && ip.usedMajors[m]
		if t.alive {
			t.newMajor = ip.newMajorCount
			ip.newMajorCount++
		}
	}

	// Regions by content: -1 until numbered.
	regionIdx := make(map[string]int)
	for _, t := range ip.transforms {
		if !t.alive {
			continue
		}
		for _, r := range t.regions {
			if _, ok := regionIdx[r.key()]; !ok {
				regionIdx[r.key()] = -1
			}
		}
	}
	number := func(r axisTuples) {
		if idx, ok := regionIdx[r.key()]; ok && idx == -1 {
			regionIdx[r.key()] = len(ip.newRegions)
			ip.newRegions = append(ip.newRegions, r)
		}
	}
	for _, r := range ip.origRegions {
		number(r)
	}
	for _, t := range ip.transforms {
		if !t.alive {
			continue
		}
		for _, r := range t.regions {
			number(r)
		}
	}
	for m := range ip.transforms {
		t := &ip.transforms[m]
		if !t.alive {
			continue
		}
		for _, r := range t.regions {
			t.regionIndices = append(t.regionIndices, regionIdx[r.key()])
		}
	}
}

// serializeVarStore writes the instanced store with its 2-byte length:
// VarData without items, only region indexes (the deltas live in the
// CharStrings and Private DICTs), then the region list.
// HarfBuzz equivalent: cff2_instancing_plan_t::serialize_var_store in
// hb-subset-cff2.cc:268-329, VarRegionList::serialize in
// hb-ot-layout-common.hh:2840-2891
func (ip *cff2InstancingPlan) serializeVarStore(axisTags []ot.Tag) ([]byte, error) {
	dataCount := ip.newMajorCount
	headerSize := 2 + 4 + 2 + 4*dataCount
	offset := headerSize
	var dataOffsets []int
	for _, t := range ip.transforms {
		if !t.alive {
			continue
		}
		dataOffsets = append(dataOffsets, offset)
		offset += 6 + 2*len(t.regionIndices)
	}
	regionsOffset := offset
	total := offset + 4 + len(ip.newRegions)*len(axisTags)*6
	if total > 0xFFFFFFFF || dataCount > 0xFFFF || len(axisTags) > 0xFFFF || len(ip.newRegions) > 0x7FFF {
		return nil, fmt.Errorf("CFF2: instanced ItemVariationStore too large")
	}
	if len(axisTags) == 0 || len(ip.newRegions) == 0 {
		return nil, fmt.Errorf("CFF2: instanced ItemVariationStore without axes or regions")
	}

	// OFF 2026 5.3.3.11.2 permits larger stores with length 65535.
	b := binary.BigEndian.AppendUint16(nil, uint16(min(total, 0xFFFF)))
	b = binary.BigEndian.AppendUint16(b, 1) // format
	b = binary.BigEndian.AppendUint32(b, uint32(regionsOffset))
	b = binary.BigEndian.AppendUint16(b, uint16(dataCount))
	for _, o := range dataOffsets {
		b = binary.BigEndian.AppendUint32(b, uint32(o))
	}
	for _, t := range ip.transforms {
		if !t.alive {
			continue
		}
		k := len(t.regionIndices)
		if k > 0xFFFF {
			return nil, fmt.Errorf("CFF2: VarData with %d regions", k)
		}
		b = binary.BigEndian.AppendUint16(b, 0) // itemCount
		b = binary.BigEndian.AppendUint16(b, 0) // wordSizeCount
		b = binary.BigEndian.AppendUint16(b, uint16(k))
		for _, ri := range t.regionIndices {
			if ri > 0xFFFF {
				return nil, fmt.Errorf("CFF2: region index %d", ri)
			}
			b = binary.BigEndian.AppendUint16(b, uint16(ri))
		}
	}
	b = binary.BigEndian.AppendUint16(b, uint16(len(axisTags)))
	b = binary.BigEndian.AppendUint16(b, uint16(len(ip.newRegions)))
	for _, region := range ip.newRegions {
		for _, tag := range axisTags {
			if c, ok := region[tag]; ok {
				b = binary.BigEndian.AppendUint16(b, f2dot14(c.minimum))
				b = binary.BigEndian.AppendUint16(b, f2dot14(c.middle))
				b = binary.BigEndian.AppendUint16(b, f2dot14(c.maximum))
			} else {
				b = append(b, 0, 0, 0, 0, 0, 0)
			}
		}
	}
	return b, nil
}
