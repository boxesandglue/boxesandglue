package subset

import "math/bits"

// hbQsortInline sorts s like HarfBuzz' hb_qsort_inline: introsort with a
// median-of-three pivot, a two-way Hoare partition, heapsort past the
// depth limit and one final insertion sort. It is not stable; the port
// keeps the order HarfBuzz gives equivalent elements.
// HarfBuzz equivalent: hb-algs.hh:1592-1604 (hb_qsort_inline)
func hbQsortInline[T any](s []T, cmp func(a, b T) int) {
	hbQsortLoop(s, cmp, uint(2*bits.Len(uint(len(s)))))
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && cmp(s[j-1], s[j]) > 0; j-- {
			s[j-1], s[j] = s[j], s[j-1]
		}
	}
}

// hbQsortLoop is the partitioning loop of hb_qsort_inline.
// HarfBuzz equivalent: hb-algs.hh:1534-1590 (hb_qsort_loop)
func hbQsortLoop[T any](s []T, cmp func(a, b T) int, depthLimit uint) {
	for len(s) > 24 {
		if depthLimit == 0 {
			hbHeapsort(s, cmp)
			return
		}
		depthLimit--

		nel := len(s)
		last := nel - 1
		mid := nel / 2

		// Median-of-three pivot, parked at last-1.
		if cmp(s[0], s[mid]) > 0 {
			s[0], s[mid] = s[mid], s[0]
		}
		if cmp(s[mid], s[last]) > 0 {
			s[mid], s[last] = s[last], s[mid]
			if cmp(s[0], s[mid]) > 0 {
				s[0], s[mid] = s[mid], s[0]
			}
		}
		s[mid], s[last-1] = s[last-1], s[mid]
		pivot := last - 1

		// Two-way Hoare partition with s[0] <= pivot <= s[last] as
		// sentinels. The pivot stays at last-1 during the loop.
		i, j := 0, last-1
		for {
			for i++; cmp(s[i], s[pivot]) < 0; i++ {
			}
			for j--; cmp(s[j], s[pivot]) > 0; j-- {
			}
			if i >= j {
				break
			}
			s[i], s[j] = s[j], s[i]
		}
		s[i], s[last-1] = s[last-1], s[i]

		// Recurse on the smaller side, loop on the larger.
		left := i
		right := nel - left - 1
		if left < right {
			hbQsortLoop(s[:left], cmp, depthLimit)
			s = s[i+1:]
		} else {
			hbQsortLoop(s[i+1:], cmp, depthLimit)
			s = s[:left]
		}
	}
}

// hbHeapsort is hb_heapsort_inline.
// HarfBuzz equivalent: hb-algs.hh:1481-1510 (hb_heapsort_sift_down, hb_heapsort_inline)
func hbHeapsort[T any](s []T, cmp func(a, b T) int) {
	n := len(s)
	if n < 2 {
		return
	}
	siftDown := func(root, end int) {
		for {
			child := 2*root + 1
			if child >= end {
				return
			}
			if child+1 < end && cmp(s[child], s[child+1]) < 0 {
				child++
			}
			if cmp(s[root], s[child]) >= 0 {
				return
			}
			s[root], s[child] = s[child], s[root]
			root = child
		}
	}
	for i := n / 2; i > 0; {
		i--
		siftDown(i, n)
	}
	for end := n - 1; end > 0; end-- {
		s[0], s[end] = s[end], s[0]
		siftDown(0, end)
	}
}
