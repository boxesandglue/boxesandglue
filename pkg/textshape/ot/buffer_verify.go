package ot

import (
	"errors"
	"fmt"
	"strings"
)

// bufferContextLength is the number of context characters a buffer keeps
// on each side.
// HarfBuzz equivalent: hb_buffer_t::CONTEXT_LENGTH (hb-buffer.hh:119)
const bufferContextLength = 5

// clusterLevelIsMonotone reports whether a cluster level keeps cluster
// values in monotone order.
// HarfBuzz equivalent: HB_BUFFER_CLUSTER_LEVEL_IS_MONOTONE (hb-buffer.h:478-481)
func clusterLevelIsMonotone(level int) bool {
	return level == 0 || level == 1
}

// newSimilarBuffer returns an empty buffer with the settings of src.
// HarfBuzz equivalent: hb_buffer_create_similar() / hb_buffer_t::similar
// (hb-buffer.cc:273-283): flags, cluster level and the not-found
// variation selector glyph; the segment properties are not copied.
func newSimilarBuffer(src *Buffer) *Buffer {
	b := NewBuffer()
	b.Flags = src.Flags
	b.ClusterLevel = src.ClusterLevel
	b.NotFoundVSGlyph = src.NotFoundVSGlyph
	return b
}

// overlaySegmentProperties fills the unset segment properties of b from
// src, as long as the set ones agree.
// HarfBuzz equivalent: hb_segment_properties_overlay() (hb-buffer.cc:113-133)
func (b *Buffer) overlaySegmentProperties(src *Buffer) {
	if b.Direction == 0 {
		b.Direction = src.Direction
	}
	if b.Direction != src.Direction {
		return
	}
	if b.Script == 0 {
		b.Script = src.Script
	}
	if b.Script != src.Script {
		return
	}
	if b.Language == 0 {
		b.Language = src.Language
		b.LanguageCandidates = append(b.LanguageCandidates[:0], src.LanguageCandidates...)
	}
}

// setSegmentProperties copies the segment properties of src to b.
// HarfBuzz equivalent: hb_buffer_get/set_segment_properties()
func (b *Buffer) setSegmentProperties(src *Buffer) {
	b.Direction = src.Direction
	b.Script = src.Script
	b.Language = src.Language
	b.LanguageCandidates = append(b.LanguageCandidates[:0], src.LanguageCandidates...)
}

// isUnicode reports whether the buffer still holds characters, that is
// it has not been shaped yet.
// HarfBuzz equivalent: content_type == HB_BUFFER_CONTENT_TYPE_UNICODE
func (b *Buffer) isUnicode() bool {
	return !b.shaped
}

// appendFrom appends the glyphs start..end of src, for an unshaped src
// together with the context characters around that range.
// HarfBuzz equivalent: hb_buffer_append() (hb-buffer.cc:2149-2210)
func (b *Buffer) appendFrom(src *Buffer, start, end int) {
	if end > len(src.Info) {
		end = len(src.Info)
	}
	if start > end {
		start = end
	}
	if start == end {
		return
	}
	origLen := len(b.Info)
	if origLen == 0 {
		b.shaped = src.shaped
	}
	b.overlaySegmentProperties(src)

	b.Info = append(b.Info, src.Info[start:end]...)
	if len(src.Pos) >= end {
		b.Pos = append(b.Pos, src.Pos[start:end]...)
	} else {
		b.Pos = append(b.Pos, make([]GlyphPos, end-start)...)
	}

	if src.isUnicode() {
		// Pre-context, nearest character first.
		if origLen == 0 && start+len(src.PreContext) > 0 {
			b.PreContext = b.PreContext[:0]
			for start > 0 && len(b.PreContext) < bufferContextLength {
				start--
				b.PreContext = append(b.PreContext, src.Info[start].Codepoint)
			}
			for i := 0; i < len(src.PreContext) && len(b.PreContext) < bufferContextLength; i++ {
				b.PreContext = append(b.PreContext, src.PreContext[i])
			}
		}

		// Post-context.
		b.PostContext = b.PostContext[:0]
		for end < len(src.Info) && len(b.PostContext) < bufferContextLength {
			b.PostContext = append(b.PostContext, src.Info[end].Codepoint)
			end++
		}
		for i := 0; i < len(src.PostContext) && len(b.PostContext) < bufferContextLength; i++ {
			b.PostContext = append(b.PostContext, src.PostContext[i])
		}
	}
}

// bufferDiffFlags reports how two shaped buffers differ.
// HarfBuzz equivalent: hb_buffer_diff_flags_t (hb-buffer.h)
type bufferDiffFlags uint32

const (
	bufferDiffLengthMismatch     bufferDiffFlags = 0x0001
	bufferDiffCodepointMismatch  bufferDiffFlags = 0x0010
	bufferDiffClusterMismatch    bufferDiffFlags = 0x0020
	bufferDiffGlyphFlagsMismatch bufferDiffFlags = 0x0040
	bufferDiffPositionMismatch   bufferDiffFlags = 0x0080
)

// diffShapedBuffers compares two shaped buffers glyph by glyph, positions
// without fuzz.
// HarfBuzz equivalent: hb_buffer_diff() (hb-buffer.cc:2331-2408) with
// dottedcircle_glyph = -1 and position_fuzz = 0, as hb-buffer-verify.cc
// calls it
func diffShapedBuffers(buffer, reference *Buffer) bufferDiffFlags {
	count := len(reference.Info)
	if len(buffer.Info) != count {
		return bufferDiffLengthMismatch
	}
	var result bufferDiffFlags
	for i := 0; i < count; i++ {
		b, r := &buffer.Info[i], &reference.Info[i]
		if b.GlyphID != r.GlyphID {
			result |= bufferDiffCodepointMismatch
		}
		if b.Cluster != r.Cluster {
			result |= bufferDiffClusterMismatch
		}
		if (b.Flags^r.Flags)&GlyphFlagDefined != 0 {
			result |= bufferDiffGlyphFlagsMismatch
		}
	}
	for i := 0; i < count; i++ {
		b, r := buffer.Pos[i], reference.Pos[i]
		if b.XAdvance != r.XAdvance || b.YAdvance != r.YAdvance ||
			b.XOffset != r.XOffset || b.YOffset != r.YOffset {
			result |= bufferDiffPositionMismatch
			break
		}
	}
	return result
}

// verifyMonotone checks that the clusters are in text order.
// HarfBuzz equivalent: buffer_verify_monotone() (hb-buffer-verify.cc:63-86)
func verifyMonotone(buffer *Buffer) error {
	if !clusterLevelIsMonotone(buffer.ClusterLevel) {
		// Cannot perform this check without monotone clusters.
		return nil
	}
	isForward := buffer.Direction.IsForward()
	info := buffer.Info
	for i := 1; i < len(info); i++ {
		if info[i-1].Cluster != info[i].Cluster &&
			(info[i-1].Cluster < info[i].Cluster) != isForward {
			return errors.New("clusters are not monotone")
		}
	}
	return nil
}

// verifyUnsafeToBreak checks that shaping the text in pieces split at the
// safe-to-break positions gives the same result.
// HarfBuzz equivalent: buffer_verify_unsafe_to_break() (hb-buffer-verify.cc:89-197)
func (s *Shaper) verifyUnsafeToBreak(buffer, textBuffer *Buffer, features []Feature) error {
	if !clusterLevelIsMonotone(buffer.ClusterLevel) {
		// Cannot perform this check without monotone clusters.
		return nil
	}

	// Check that breaking up shaping at safe-to-break is indeed safe.
	fragment := newSimilarBuffer(buffer)
	fragment.Flags &^= BufferFlagVerify
	reconstruction := newSimilarBuffer(buffer)
	reconstruction.Flags &^= BufferFlagVerify

	info := buffer.Info
	numGlyphs := len(info)
	text := textBuffer.Info
	numChars := len(text)

	// Chop text and shape fragments.
	forward := buffer.Direction.IsForward()
	textStart := 0
	if !forward {
		textStart = numChars
	}
	textEnd := textStart
	for end := 1; end < numGlyphs+1; end++ {
		if end < numGlyphs {
			flagged := end
			if !forward {
				flagged = end - 1
			}
			if info[end].Cluster == info[end-1].Cluster ||
				info[flagged].Flags&GlyphFlagUnsafeToBreak != 0 {
				continue
			}
		}

		// Shape segment corresponding to glyphs start..end.
		if end == numGlyphs {
			if forward {
				textEnd = numChars
			} else {
				textStart = 0
			}
		} else {
			if forward {
				cluster := info[end].Cluster
				for textEnd < numChars && text[textEnd].Cluster < cluster {
					textEnd++
				}
			} else {
				cluster := info[end-1].Cluster
				for textStart > 0 && text[textStart-1].Cluster >= cluster {
					textStart--
				}
			}
		}
		if textStart >= textEnd {
			return errors.New("unsafe-to-break text range is invalid")
		}

		fragment.Info = fragment.Info[:0]
		fragment.Pos = fragment.Pos[:0]
		fragment.shaped = false
		fragment.Direction, fragment.Script, fragment.Language = 0, 0, 0
		fragment.LanguageCandidates = fragment.LanguageCandidates[:0]
		fragment.PreContext = fragment.PreContext[:0]
		fragment.PostContext = fragment.PostContext[:0]

		flags := fragment.Flags
		if 0 < textStart {
			flags &^= BufferFlagBOT
		}
		if textEnd < numChars {
			flags &^= BufferFlagEOT
		}
		fragment.Flags = flags

		fragment.appendFrom(textBuffer, textStart, textEnd)
		s.shapeFull(fragment, features)
		reconstruction.appendFrom(fragment, 0, fragment.Len())

		if forward {
			textStart = textEnd
		} else {
			textEnd = textStart
		}
	}

	if diff := diffShapedBuffers(reconstruction, buffer); diff&^bufferDiffGlyphFlagsMismatch != 0 {
		// Return the reconstructed result instead so it can be inspected.
		buffer.replaceContents(reconstruction)
		return errors.New("unsafe-to-break test failed")
	}
	return nil
}

// verifyUnsafeToConcat checks that shaping the safe-to-concat segments in
// two interleaved streams gives the same result.
// HarfBuzz equivalent: buffer_verify_unsafe_to_concat() (hb-buffer-verify.cc:200-372)
func (s *Shaper) verifyUnsafeToConcat(buffer, textBuffer *Buffer, features []Feature) error {
	if !clusterLevelIsMonotone(buffer.ClusterLevel) {
		// Cannot perform this check without monotone clusters.
		return nil
	}

	// Check that shuffling up text before shaping at safe-to-concat
	// points is indeed safe.
	//
	// 1. We shape text once. Then segment the text at all the
	//    safe-to-concat points;
	// 2. Then we create two buffers, one containing all the even segments
	//    and one all the odd segments.
	// 3. Because all these segments were safe-to-concat at both ends, we
	//    expect that concatenating them and shaping should NOT change the
	//    shaping results of each segment. As such, we expect that after
	//    shaping the two buffers, we still get cluster boundaries at the
	//    segment boundaries, and that those all are safe-to-concat points.
	//    Moreover, that there are NOT any safe-to-concat points within the
	//    segments.
	// 4. Finally, we reconstruct the shaping results of the original text
	//    by simply interleaving the shaping results of the segments from
	//    the two buffers, and assert that the total shaping results is the
	//    same as the one from original buffer in step 1.
	fragments := [2]*Buffer{newSimilarBuffer(buffer), newSimilarBuffer(buffer)}
	fragments[0].Flags &^= BufferFlagVerify
	fragments[1].Flags &^= BufferFlagVerify
	reconstruction := newSimilarBuffer(buffer)
	reconstruction.Flags &^= BufferFlagVerify
	fragments[0].setSegmentProperties(buffer)
	fragments[1].setSegmentProperties(buffer)
	reconstruction.setSegmentProperties(buffer)

	numGlyphs := len(buffer.Info)
	text := textBuffer.Info
	numChars := len(text)

	forward := buffer.Direction.IsForward()
	if !forward {
		buffer.Reverse()
	}
	info := buffer.Info

	// Split text into segments and collect into to fragment streams.
	{
		fragmentIdx := 0
		textStart := 0
		textEnd := 0
		for end := 1; end < numGlyphs+1; end++ {
			if end < numGlyphs &&
				(info[end].Cluster == info[end-1].Cluster ||
					info[end].Flags&GlyphFlagUnsafeToConcat != 0) {
				continue
			}

			// Accumulate segment corresponding to glyphs start..end.
			if end == numGlyphs {
				textEnd = numChars
			} else {
				cluster := info[end].Cluster
				for textEnd < numChars && text[textEnd].Cluster < cluster {
					textEnd++
				}
			}
			if textStart >= textEnd {
				// HarfBuzz asserts (text_start < text_end) here.
				if !forward {
					buffer.Reverse()
				}
				return errors.New("unsafe-to-concat text range is invalid")
			}

			fragments[fragmentIdx].appendFrom(textBuffer, textStart, textEnd)

			textStart = textEnd
			fragmentIdx = 1 - fragmentIdx
		}
	}

	// Shape the two fragment streams.
	s.shapeFull(fragments[0], features)
	s.shapeFull(fragments[1], features)

	if !forward {
		fragments[0].Reverse()
		fragments[1].Reverse()
	}

	// Reconstruct results.
	{
		fragmentIdx := 0
		var fragmentStart [2]int
		fragmentInfo := [2][]GlyphInfo{fragments[0].Info, fragments[1].Info}
		for fragmentStart[0] < len(fragmentInfo[0]) || fragmentStart[1] < len(fragmentInfo[1]) {
			fi := fragmentInfo[fragmentIdx]
			fragmentEnd := fragmentStart[fragmentIdx] + 1
			for fragmentEnd < len(fi) &&
				(fi[fragmentEnd].Cluster == fi[fragmentEnd-1].Cluster ||
					fi[fragmentEnd].Flags&GlyphFlagUnsafeToConcat != 0) {
				fragmentEnd++
			}

			reconstruction.appendFrom(fragments[fragmentIdx], fragmentStart[fragmentIdx], fragmentEnd)

			fragmentStart[fragmentIdx] = fragmentEnd
			fragmentIdx = 1 - fragmentIdx
		}
	}

	if !forward {
		buffer.Reverse()
		reconstruction.Reverse()
	}

	// Diff results.
	if diff := diffShapedBuffers(reconstruction, buffer); diff&^bufferDiffGlyphFlagsMismatch != 0 {
		// Return the reconstructed result instead so it can be inspected.
		buffer.replaceContents(reconstruction)
		return errors.New("unsafe-to-concat test failed")
	}
	return nil
}

// replaceContents replaces the glyphs of b by those of src.
// HarfBuzz equivalent: hb_buffer_set_length (buffer, 0) followed by
// hb_buffer_append (buffer, src, 0, -1)
func (b *Buffer) replaceContents(src *Buffer) {
	b.Info = append(b.Info[:0], src.Info...)
	b.Pos = append(b.Pos[:0], src.Pos...)
}

// verifyBuffer runs the checks of BufferFlagVerify on a shaped buffer.
// HarfBuzz equivalent: hb_buffer_t::verify() (hb-buffer-verify.cc:380-415)
func (s *Shaper) verifyBuffer(buffer, textBuffer *Buffer, features []Feature) error {
	var errs []string
	err := verifyMonotone(buffer)
	monotone := err == nil
	if err != nil {
		errs = append(errs, err.Error())
	}
	if monotone {
		if err := s.verifyUnsafeToBreak(buffer, textBuffer, features); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if monotone && buffer.Flags&BufferFlagProduceUnsafeToConcat != 0 {
		if err := s.verifyUnsafeToConcat(buffer, textBuffer, features); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if len(errs) == 0 {
		return nil
	}
	cps := make([]string, len(textBuffer.Info))
	for i, info := range textBuffer.Info {
		cps[i] = fmt.Sprintf("U+%04X", info.Codepoint)
	}
	return fmt.Errorf("buffer verify error: %s; text was: <%s>",
		strings.Join(errs, "; "), strings.Join(cps, ","))
}
