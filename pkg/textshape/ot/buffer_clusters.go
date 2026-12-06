package ot

// Cluster merging and glyph flags of the buffer.
//
// HarfBuzz keeps the glyph flags in the low bits of hb_glyph_info_t.mask,
// textshape in GlyphInfo.Flags. Everything else follows hb-buffer.hh and
// hb-buffer.cc 1:1, without max_ops/successful (textshape has no
// operation budget).

// clusterLevelIsGraphemes reports whether the cluster level merges marks
// into their base.
// HarfBuzz equivalent: HB_BUFFER_CLUSTER_LEVEL_IS_GRAPHEMES (hb-buffer.h:492-495)
func clusterLevelIsGraphemes(level int) bool {
	return level == 0 || level == 3
}

// setCluster sets the cluster of info. If the cluster changes, the glyph
// flags of info are replaced by the ones in flags.
// HarfBuzz equivalent: hb_buffer_t::set_cluster() in hb-buffer.hh:657-663
func setCluster(info *GlyphInfo, cluster int, flags GlyphFlags) {
	if info.Cluster != cluster {
		info.Flags = flags & GlyphFlagDefined
	}
	info.Cluster = cluster
}

// infosSetGlyphFlags adds flags to the glyphs in infos[start:end] whose
// cluster is not cluster. With monotone clusters only the glyphs between
// the cluster and the other end of the range get them.
// HarfBuzz equivalent: hb_buffer_t::_infos_set_glyph_flags() in hb-buffer.hh:664-701
func (b *Buffer) infosSetGlyphFlags(infos []GlyphInfo, start, end, cluster int, flags GlyphFlags) {
	if start == end {
		return
	}

	clusterFirst := infos[start].Cluster
	clusterLast := infos[end-1].Cluster

	if !clusterLevelIsMonotone(b.ClusterLevel) ||
		(cluster != clusterFirst && cluster != clusterLast) {
		for i := start; i < end; i++ {
			if cluster != infos[i].Cluster {
				infos[i].Flags |= flags
			}
		}
		return
	}

	// Monotone clusters
	if cluster == clusterFirst {
		for i := end; start < i && infos[i-1].Cluster != clusterFirst; i-- {
			infos[i-1].Flags |= flags
		}
	} else { // cluster == clusterLast
		for i := start; i < end && infos[i].Cluster != clusterLast; i++ {
			infos[i].Flags |= flags
		}
	}
}

// infosFindMinCluster returns the smallest cluster in infos[start:end] and
// cluster. With monotone clusters it looks at the ends only.
// HarfBuzz equivalent: hb_buffer_t::_infos_find_min_cluster() in hb-buffer.hh:702-718
func (b *Buffer) infosFindMinCluster(infos []GlyphInfo, start, end, cluster int) int {
	if start == end {
		return cluster
	}

	if !clusterLevelIsMonotone(b.ClusterLevel) {
		for i := start; i < end; i++ {
			cluster = min(cluster, infos[i].Cluster)
		}
		return cluster
	}

	return min(cluster, min(infos[start].Cluster, infos[end-1].Cluster))
}

// maxCluster stands in for UINT_MAX, the start value of
// _infos_find_min_cluster in HarfBuzz.
const maxCluster = int(^uint(0) >> 1)

// setGlyphFlagsImpl adds flags to the glyphs with clusters between start
// and end. With fromOutBuffer, start is an index into the output buffer.
// With interior, the cluster with the smallest value is skipped.
// HarfBuzz equivalent: hb_buffer_t::_set_glyph_flags_impl() in hb-buffer.hh:448-490
func (b *Buffer) setGlyphFlagsImpl(flags GlyphFlags, start, end int, interior, fromOutBuffer bool) {
	if !fromOutBuffer || !b.haveOutput {
		if !interior {
			for i := start; i < end; i++ {
				b.Info[i].Flags |= flags
			}
		} else {
			cluster := b.infosFindMinCluster(b.Info, start, end, maxCluster)
			b.infosSetGlyphFlags(b.Info, start, end, cluster, flags)
		}
		return
	}

	// HarfBuzz asserts start <= out_len and idx <= end here.
	if !interior {
		for i := start; i < b.outLen; i++ {
			b.outInfo[i].Flags |= flags
		}
		for i := b.Idx; i < end; i++ {
			b.Info[i].Flags |= flags
		}
	} else {
		cluster := b.infosFindMinCluster(b.Info, b.Idx, end, maxCluster)
		cluster = b.infosFindMinCluster(b.outInfo, start, b.outLen, cluster)

		b.infosSetGlyphFlags(b.outInfo, start, b.outLen, cluster, flags)
		b.infosSetGlyphFlags(b.Info, b.Idx, end, cluster, flags)
	}
}

// setGlyphFlags checks the range and calls setGlyphFlagsImpl. end -1
// stands for the end of the buffer; ranges of more than 255 glyphs are
// ignored.
// HarfBuzz equivalent: hb_buffer_t::_set_glyph_flags() in hb-buffer.hh:492-509
func (b *Buffer) setGlyphFlags(flags GlyphFlags, start, end int, interior, fromOutBuffer bool) {
	// HarfBuzz compares unsigned: end < start wraps around and is > 255.
	if end != -1 && (end < start || end-start > 255) {
		return
	}

	if end == -1 || end > len(b.Info) {
		end = len(b.Info)
	}

	if interior && !fromOutBuffer && end-start < 2 {
		return
	}

	b.setGlyphFlagsImpl(flags, start, end, interior, fromOutBuffer)
}

// unsafeToBreak marks the cluster boundaries inside [start, end) as unsafe
// to break (and to concat).
// HarfBuzz equivalent: hb_buffer_t::unsafe_to_break() in hb-buffer.hh:512-517
func (b *Buffer) unsafeToBreak(start, end int) {
	b.setGlyphFlags(GlyphFlagUnsafeToBreak|GlyphFlagUnsafeToConcat, start, end, true, false)
}

// safeToInsertTatweel marks [start, end) as safe to insert a tatweel; without
// BufferFlagProduceSafeToInsertTatweel the range becomes unsafe to break.
// HarfBuzz equivalent: hb_buffer_t::safe_to_insert_tatweel() in hb-buffer.hh:518-528
func (b *Buffer) safeToInsertTatweel(start, end int) {
	if b.Flags&BufferFlagProduceSafeToInsertTatweel == 0 {
		b.unsafeToBreak(start, end)
		return
	}
	b.setGlyphFlags(GlyphFlagSafeToInsertTatweel, start, end, true, false)
}

// unsafeToConcat marks all glyphs in [start, end) as unsafe to concat, only
// with BufferFlagProduceUnsafeToConcat.
// HarfBuzz equivalent: hb_buffer_t::unsafe_to_concat() in hb-buffer.hh:529-538
func (b *Buffer) unsafeToConcat(start, end int) {
	if b.Flags&BufferFlagProduceUnsafeToConcat == 0 {
		return
	}
	b.setGlyphFlags(GlyphFlagUnsafeToConcat, start, end, false, false)
}

// unsafeToBreakFromOutbuffer is unsafeToBreak for a range that starts at
// output buffer index start and ends at input index end.
// HarfBuzz equivalent: hb_buffer_t::unsafe_to_break_from_outbuffer() in hb-buffer.hh:540-545
func (b *Buffer) unsafeToBreakFromOutbuffer(start, end int) {
	b.setGlyphFlags(GlyphFlagUnsafeToBreak|GlyphFlagUnsafeToConcat, start, end, true, true)
}

// unsafeToBreakInOutbuffer is unsafeToBreak for a range of the output
// buffer, both ends are output buffer indices.
// HarfBuzz equivalent: hb_buffer_t::unsafe_to_break_in_outbuffer() in hb-buffer.hh:546-556
func (b *Buffer) unsafeToBreakInOutbuffer(start, end int) {
	if end-start < 2 {
		return
	}
	cluster := b.infosFindMinCluster(b.outInfo, start, end, maxCluster)
	b.infosSetGlyphFlags(b.outInfo, start, end, cluster, GlyphFlagUnsafeToBreak|GlyphFlagUnsafeToConcat)
}

// unsafeToConcatFromOutbuffer is unsafeToConcat for a range that starts at
// output buffer index start and ends at input index end.
// HarfBuzz equivalent: hb_buffer_t::unsafe_to_concat_from_outbuffer() in hb-buffer.hh:557-566
func (b *Buffer) unsafeToConcatFromOutbuffer(start, end int) {
	if b.Flags&BufferFlagProduceUnsafeToConcat == 0 {
		return
	}
	b.setGlyphFlags(GlyphFlagUnsafeToConcat, start, end, false, true)
}

// MergeClusters merges the clusters of the glyphs in [start, end) into the
// smallest of them. With a non-monotone cluster level the range is marked
// unsafe to break instead.
// HarfBuzz equivalent: hb_buffer_t::merge_clusters() in hb-buffer.hh:398-408
func (b *Buffer) MergeClusters(start, end int) {
	if end-start < 2 {
		return
	}
	if start < 0 || end > len(b.Info) {
		return
	}
	if !clusterLevelIsMonotone(b.ClusterLevel) {
		b.unsafeToBreak(start, end)
		return
	}
	b.mergeClustersImpl(start, end)
}

// mergeGraphemeClusters is MergeClusters for grapheme clusters: it merges
// at the grapheme cluster levels 0 and 3.
// HarfBuzz equivalent: hb_buffer_t::merge_grapheme_clusters() in hb-buffer.hh:409-418
func (b *Buffer) mergeGraphemeClusters(start, end int) {
	if end-start < 2 {
		return
	}
	if !clusterLevelIsGraphemes(b.ClusterLevel) {
		b.unsafeToBreak(start, end)
		return
	}
	b.mergeClustersImpl(start, end)
}

// mergeClustersImpl extends [start, end) over neighbors with the same
// clusters (back to the cursor, then into the output buffer) and gives
// them all the smallest cluster.
// HarfBuzz equivalent: hb_buffer_t::merge_clusters_impl() in hb-buffer.cc:591-626
func (b *Buffer) mergeClustersImpl(start, end int) {
	info := b.Info
	cluster := info[start].Cluster

	for i := start + 1; i < end; i++ {
		cluster = min(cluster, info[i].Cluster)
	}

	// Extend end
	if cluster != info[end-1].Cluster {
		for end < len(info) && info[end-1].Cluster == info[end].Cluster {
			end++
		}
	}

	// Extend start
	if cluster != info[start].Cluster {
		for b.Idx < start && info[start-1].Cluster == info[start].Cluster {
			start--
		}
	}

	// If we hit the start of buffer, continue in out-buffer.
	if b.Idx == start && info[start].Cluster != cluster {
		for j := b.outLen; j > 0 && b.outInfo[j-1].Cluster == info[start].Cluster; j-- {
			setCluster(&b.outInfo[j-1], cluster, 0)
		}
	}

	for i := start; i < end; i++ {
		setCluster(&info[i], cluster, 0)
	}
}

// mergeOutClusters is MergeClusters for a range of the output buffer.
// HarfBuzz equivalent: hb_buffer_t::merge_out_clusters() in hb-buffer.hh:420-427
func (b *Buffer) mergeOutClusters(start, end int) {
	if end-start < 2 {
		return
	}
	if !clusterLevelIsMonotone(b.ClusterLevel) {
		return
	}
	b.mergeOutClustersImpl(start, end)
}

// mergeOutGraphemeClusters is mergeGraphemeClusters for a range of the
// output buffer.
// HarfBuzz equivalent: hb_buffer_t::merge_out_grapheme_clusters() in hb-buffer.hh:428-437
func (b *Buffer) mergeOutGraphemeClusters(start, end int) {
	if end-start < 2 {
		return
	}
	if !clusterLevelIsGraphemes(b.ClusterLevel) {
		b.unsafeToBreakInOutbuffer(start, end)
		return
	}
	b.mergeOutClustersImpl(start, end)
}

// mergeOutClustersImpl is mergeClustersImpl for the output buffer; at its
// end it continues in the input buffer.
// HarfBuzz equivalent: hb_buffer_t::merge_out_clusters_impl() in hb-buffer.cc:628-663
func (b *Buffer) mergeOutClustersImpl(start, end int) {
	outInfo := b.outInfo
	cluster := outInfo[start].Cluster

	for i := start + 1; i < end; i++ {
		cluster = min(cluster, outInfo[i].Cluster)
	}

	// Extend start
	if cluster != outInfo[start].Cluster {
		for start > 0 && outInfo[start-1].Cluster == outInfo[start].Cluster {
			start--
		}
	}

	// Extend end
	if cluster != outInfo[end-1].Cluster {
		for end < b.outLen && outInfo[end-1].Cluster == outInfo[end].Cluster {
			end++
		}
	}

	// If we hit the end of out-buffer, continue in buffer.
	if end == b.outLen {
		for j := b.Idx; j < len(b.Info) && b.Info[j].Cluster == outInfo[end-1].Cluster; j++ {
			setCluster(&b.Info[j], cluster, 0)
		}
	}

	for i := start; i < end; i++ {
		setCluster(&outInfo[i], cluster, 0)
	}
}

// deleteGlyph deletes the current glyph: its cluster goes to the previous
// output glyph or the next input glyph, then the cursor skips it.
// HarfBuzz equivalent: hb_buffer_t::delete_glyph() in hb-buffer.cc:665-703
func (b *Buffer) deleteGlyph() {
	// The logic here is duplicated in deleteGlyphsInplace.
	cluster := b.Info[b.Idx].Cluster
	if (b.Idx+1 < len(b.Info) && cluster == b.Info[b.Idx+1].Cluster) ||
		(b.outLen > 0 && cluster == b.outInfo[b.outLen-1].Cluster) {
		// Cluster survives; do nothing.
		b.Idx++
		return
	}

	if b.outLen > 0 {
		// Merge cluster backward.
		if cluster < b.outInfo[b.outLen-1].Cluster {
			flags := b.Info[b.Idx].Flags
			oldCluster := b.outInfo[b.outLen-1].Cluster
			for i := b.outLen; i > 0 && b.outInfo[i-1].Cluster == oldCluster; i-- {
				setCluster(&b.outInfo[i-1], cluster, flags)
			}
		}
		b.Idx++
		return
	}

	if b.Idx+1 < len(b.Info) {
		// Merge cluster forward.
		b.MergeClusters(b.Idx, b.Idx+2)
	}
	b.Idx++
}

// sort sorts Info[start:end] stably with compare (insertion sort) and
// merges the clusters of every range a glyph moves across.
// HarfBuzz equivalent: hb_buffer_t::sort() in hb-buffer.cc:2292-2310
func (b *Buffer) sort(start, end int, compare func(a, b *GlyphInfo) int) {
	for i := start + 1; i < end; i++ {
		j := i
		for j > start && compare(&b.Info[j-1], &b.Info[i]) > 0 {
			j--
		}
		if i == j {
			continue
		}
		// Move item i to occupy place for item j, shift what's in between.
		b.MergeClusters(j, i+1)
		t := b.Info[i]
		copy(b.Info[j+1:i+1], b.Info[j:i])
		b.Info[j] = t
	}
}

// propagateFlags gives all glyphs of a cluster the same glyph flags, the
// OR of the flags of its glyphs, and resolves SAFE_TO_INSERT_TATWEEL
// against UNSAFE_TO_BREAK.
// HarfBuzz equivalent: hb_propagate_flags() in hb-ot-shape.cc:1112-1170
func propagateFlags(buffer *Buffer) {
	// Propagate cluster-level glyph flags to be the same on all cluster
	// glyphs. Simplifies using them.
	andMask := GlyphFlagDefined
	if buffer.Flags&BufferFlagProduceUnsafeToConcat == 0 {
		andMask &^= GlyphFlagUnsafeToConcat
	}

	info := buffer.Info
	n := len(info)

	if buffer.Flags&BufferFlagProduceSafeToInsertTatweel == 0 {
		// HarfBuzz: foreach_cluster (buffer, start, end)
		for start := 0; start < n; {
			end := nextCluster(info, start)
			if end-start == 1 {
				info[start].Flags &= andMask
				start = end
				continue
			}

			var flags GlyphFlags
			for i := start; i < end; i++ {
				flags |= info[i].Flags
			}

			flags &= andMask

			for i := start; i < end; i++ {
				info[i].Flags = flags
			}
			start = end
		}
		return
	}

	// If we are producing SAFE_TO_INSERT_TATWEEL, then do two things:
	//
	// - If the places that the Arabic shaper marked as
	//   SAFE_TO_INSERT_TATWEEL, are UNSAFE_TO_BREAK, then clear the
	//   SAFE_TO_INSERT_TATWEEL,
	// - Any place that is SAFE_TO_INSERT_TATWEEL, is also now
	//   UNSAFE_TO_BREAK.
	//
	// We couldn't make this interaction earlier. It has to be done this way.
	for start := 0; start < n; {
		end := nextCluster(info, start)
		var flags GlyphFlags
		for i := start; i < end; i++ {
			flags |= info[i].Flags
		}

		if flags&GlyphFlagUnsafeToBreak != 0 {
			flags &^= GlyphFlagSafeToInsertTatweel
		}
		if flags&GlyphFlagSafeToInsertTatweel != 0 {
			flags |= GlyphFlagUnsafeToBreak | GlyphFlagUnsafeToConcat
		}

		flags &= andMask

		for i := start; i < end; i++ {
			info[i].Flags = flags
		}
		start = end
	}
}

// nextCluster returns the end of the cluster that starts at start.
// HarfBuzz equivalent: the step of foreach_cluster in hb-buffer.hh:736-737
func nextCluster(info []GlyphInfo, start int) int {
	cluster := info[start].Cluster
	end := start + 1
	for end < len(info) && info[end].Cluster == cluster {
		end++
	}
	return end
}

// unsafeToBreakSyllables marks every syllable unsafe to break, the loop
// the syllabic shapers run after find_syllables.
// HarfBuzz equivalent: foreach_syllable (buffer, start, end)
// buffer->unsafe_to_break (start, end); in setup_syllables_indic/khmer/
// myanmar/use (hb-ot-shaper-indic.cc:419-423 and the others). HarfBuzz
// main also cuts syllables at HB_MAX_SYLLABLE_LENGTH (64) glyphs, textshape
// not yet.
func unsafeToBreakSyllables(buf *Buffer) {
	for start, n := 0, len(buf.Info); start < n; {
		end := start + 1
		for end < n && buf.Info[end].Syllable == buf.Info[start].Syllable {
			end++
		}
		buf.unsafeToBreak(start, end)
		start = end
	}
}
