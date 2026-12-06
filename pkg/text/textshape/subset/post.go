package subset

import (
	"encoding/binary"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// subsetPost writes the post header as version 3.0 (no glyph names), or
// with FlagGlyphNames keeps the version and, for version 2.0, subsets the
// glyph names. It returns nil when the source table does not sanitize.
//
// An instance gets the MVAR deltas of underlinePosition and
// underlineThickness.
//
// HarfBuzz equivalent: hb-ot-post-table.hh:82-129 (post::serialize,
// post::subset) and :297-305 (post::sanitize)
func (p *Plan) subsetPost() []byte {
	data, err := p.source.TableData(ot.TagPost)
	if err != nil || len(data) < 32 {
		return nil
	}
	version := binary.BigEndian.Uint32(data[0:])
	switch version {
	case 0x00010000, 0x00030000:
	case 0x00020000:
		// v2X.sanitize: the glyphNameIndex array must be complete.
		if len(data) < 34 || 34+2*int(binary.BigEndian.Uint16(data[32:])) > len(data) {
			return nil
		}
	default:
		return nil // version 2.5 and unknown versions do not sanitize
	}

	glyphNames := p.input.Flags&FlagGlyphNames != 0
	out := make([]byte, 32)
	copy(out, data[:32]) // post::min_size
	if !glyphNames {
		// Only the major version is set: 2.5 would become 3.5, but it
		// never gets here.
		binary.BigEndian.PutUint16(out[0:], 3)
	}

	// HarfBuzz equivalent: hb-ot-post-table.hh:105-114
	if p.IsInstanced() {
		p.applyMvarDeltas(p.parseMvar(), out, []mvarField{
			{ot.MakeTag('u', 'n', 'd', 's'), 10, true}, // underlineThickness
			{ot.MakeTag('u', 'n', 'd', 'o'), 8, true},  // underlinePosition
		})
	}

	// HarfBuzz equivalent: hb-ot-post-table.hh:116-121
	if r, ok := p.userAxesLocation[ot.MakeTag('s', 'l', 'n', 't')]; ok {
		// HBFixed::to_float / set_float in float32.
		const mult = float32(1.0 / 65536)
		italicAngle := max(-90, min(r.Default, 90))
		if float32(int32(binary.BigEndian.Uint32(out[4:])))*mult != italicAngle {
			v := int32(roundf32(italicAngle / mult))
			binary.BigEndian.PutUint32(out[4:], uint32(v))
		}
	}

	if glyphNames && version>>16 == 2 {
		post, err := ot.ParsePostTable(data)
		if err != nil {
			return nil
		}
		out = append(out, p.subsetPostV2(post)...)
	}
	return out
}

// subsetPostV2 writes the glyphNameIndex array and the string pool of a
// version 2.0 table for the output glyphs. Standard Macintosh names keep
// their index, other names are numbered from 258 in new glyph order, and
// a name equal to a standard one uses the standard index.
// HarfBuzz equivalent: hb-ot-post-table-v2subset.hh:38-66 (postV2Tail::serialize)
// and :68-147 (postV2Tail::subset)
func (p *Plan) subsetPostV2(post *ot.PostTable) []byte {
	numGlyphs := p.numOutputGlyphs
	oldNewIndex := make(map[uint16]int)
	oldGIDNewIndex := make(map[ot.GlyphID]int)
	nameToNewIndex := make(map[string]int)
	i := 0

	// new_to_old_gid_list, sorted by new glyph ID.
	for newGID := 0; newGID < numGlyphs; newGID++ {
		oldGID, ok := p.reverseMap[ot.GlyphID(newGID)]
		if !ok {
			continue
		}
		oldIndex := post.GlyphNameIndex(oldGID)
		var newIndex int
		if oldIndex <= 257 {
			newIndex = int(oldIndex)
		} else if n, ok := oldNewIndex[oldIndex]; ok {
			newIndex = n
		} else {
			s := post.GetGlyphName(oldGID)
			n, ok := nameToNewIndex[s]
			if !ok {
				if std := ot.StandardGlyphNameIndex(s); std >= 0 {
					n = std
				} else {
					n = 258 + i
					i++
				}
				nameToNewIndex[s] = n
			}
			newIndex = n
			oldNewIndex[oldIndex] = newIndex
		}
		oldGIDNewIndex[oldGID] = newIndex
	}

	out := make([]byte, 2+2*numGlyphs)
	binary.BigEndian.PutUint16(out[0:], uint16(numGlyphs))
	type entry struct {
		gid      ot.GlyphID // old glyph ID, or the new one for a hole
		newIndex int
	}
	entries := make([]entry, numGlyphs)
	for newGID := 0; newGID < numGlyphs; newGID++ {
		// Retain-gid holes get index 0, the name .notdef.
		e := entry{gid: ot.GlyphID(newGID)}
		if oldGID, ok := p.reverseMap[ot.GlyphID(newGID)]; ok {
			e = entry{gid: oldGID, newIndex: oldGIDNewIndex[oldGID]}
		}
		entries[newGID] = e
		binary.BigEndian.PutUint16(out[2+2*newGID:], uint16(e.newIndex))
	}

	copied := make(map[int]bool)
	for _, e := range entries {
		if e.newIndex < 258 || copied[e.newIndex] {
			continue
		}
		copied[e.newIndex] = true
		s := post.GetGlyphName(e.gid)
		out = append(out, byte(len(s)))
		out = append(out, s...)
	}
	return out
}
