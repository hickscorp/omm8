package editor

import (
	"maps"
	"regexp"
	"slices"
	"strings"
)

// nameWords splits a parameter's name into its words, in capitals:
// letters and digits, cut at anything else ("TRANSP." is TRANSP,
// "tbl_tic" is TBL TIC).
func nameWords(name string) []string {
	return strings.FieldsFunc(strings.ToUpper(name), func(r rune) bool {
		return (r < 'A' || r > 'Z') && (r < '0' || r > '9')
	})
}

// minNameCut is the shortest abbreviation of a word: DEC for DECAY, not
// L for LEFT.
const minNameCut = 3

// abbreviates reports whether short is long with letters left out, from
// the same first letter: DEC for DECAY, AMT for AMOUNT, ATK for ATTACK.
func abbreviates(short, long string) bool {
	if short[0] != long[0] {
		return false
	}
	i := 0
	for j := 0; j < len(long) && i < len(short); j++ {
		if long[j] == short[i] {
			i++
		}
	}
	return i == len(short)
}

// closestName is the one name of names that asked means, when asked is
// not among them but close: the same words whatever the case and the
// punctuation ("transp" for "TRANSP."), else words abbreviated or spelled
// out ("MOD1 AMOUNT" for "MOD1 AMT", "TRANSPOSE" for "TRANSP."), else
// some of a name's words in their order ("REVERB SIZE" for "REVERB ROOM
// SIZE"). Each of these must match one name only: "DEPTH" names two
// effect settings, so none.
func closestName(asked string, names []string) (string, bool) {
	want := nameWords(asked)
	if len(want) == 0 {
		return "", false
	}
	same := func(have []string) bool { return slices.Equal(want, have) }
	cut := func(have []string) bool {
		if len(have) != len(want) {
			return false
		}
		for i, w := range want {
			h := have[i]
			short, long := w, h
			if len(short) > len(long) {
				short, long = long, short
			}
			if short != long && (len(short) < minNameCut || !abbreviates(short, long)) {
				return false
			}
		}
		return true
	}
	some := func(have []string) bool {
		i := 0
		for _, h := range have {
			if i < len(want) && h == want[i] {
				i++
			}
		}
		return i == len(want)
	}
	for _, match := range []func([]string) bool{same, cut, some} {
		var found []string
		for _, n := range names {
			if match(nameWords(n)) {
				found = append(found, n)
			}
		}
		switch len(found) {
		case 0:
			continue
		case 1:
			return found[0], true
		}
		return "", false
	}
	return "", false
}

// closeNames gives params under the names they mean: a name that is not
// in names but is close to one of them (closestName) becomes that name,
// unless params sets that one too. The others stay as they are, for the
// caller to refuse. The receipts name the cells written, so a caller sees
// what its name was taken for.
func closeNames(params map[string]string, names []string) map[string]string {
	if len(params) == 0 || len(names) == 0 {
		return params
	}
	out := make(map[string]string, len(params))
	for _, l := range slices.Sorted(maps.Keys(params)) {
		name := l
		if !slices.Contains(names, l) {
			if n, ok := closestName(l, names); ok {
				if _, given := params[n]; !given {
					if _, taken := out[n]; !taken {
						name = n
					}
				}
			}
		}
		out[name] = params[l]
	}
	return out
}

// modName matches a modulator's setting by its name: MOD1, "MOD2 DEST".
var modName = regexp.MustCompile(`(?i)^\s*MOD[0-9]\b`)

// modType matches the name callers give a modulator's type: "MOD1 TYPE".
// On the M8 that cell is named MOD1.
var modType = regexp.MustCompile(`(?i)^\s*(MOD[0-9])[ _]+TYPE\s*$`)
