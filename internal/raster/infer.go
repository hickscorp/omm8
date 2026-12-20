package raster

import "slices"

// step is the grid pitch: the greatest common divisor of the gaps between
// distinct positions (sparse screens skip rows, so the most common gap can
// be a multiple of the pitch). If stray positions make the divisor
// implausibly small, it falls back to the smallest gap that is at least
// half as common as the most common one.
func step(values []int) (int, bool) {
	vs := slices.Clone(values)
	slices.Sort(vs)
	vs = slices.Compact(vs)
	var gaps []int
	for i := 1; i < len(vs); i++ {
		if g := vs[i] - vs[i-1]; g >= 3 {
			gaps = append(gaps, g)
		}
	}
	if len(gaps) == 0 {
		return 0, false
	}
	d := 0
	for _, g := range gaps {
		d = gcd(d, g)
	}
	if d >= 6 {
		return d, true
	}
	counts := map[int]int{}
	top := 0
	for _, g := range gaps {
		counts[g]++
		top = max(top, counts[g])
	}
	best := 0
	for g, c := range counts {
		if float64(c) >= float64(top)*0.5 && (best == 0 || g < best) {
			best = g
		}
	}
	return best, true
}

// gcd is the greatest common divisor.
func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// origin is the most common offset of the positions on the grid.
func origin(values []int, step int) int {
	var cnt Counter[int]
	for _, v := range values {
		cnt.Add(((v % step) + step) % step)
	}
	o, _ := cnt.MostCommon()
	return o
}

// sortPlaced sorts items by the (y, x) pair key returns, keeping the order
// of equal ones.
func sortPlaced[T any](items []T, key func(T) (int, int)) {
	slices.SortStableFunc(items, func(a, b T) int {
		ay, ax := key(a)
		by, bx := key(b)
		if ay != by {
			return ay - by
		}
		return ax - bx
	})
}

// sortRC sorts grid positions by row, then column.
func sortRC(keys []rc) {
	slices.SortFunc(keys, func(a, b rc) int {
		if a.r != b.r {
			return a.r - b.r
		}
		return a.c - b.c
	})
}
