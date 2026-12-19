package mcpserver

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"omm8/internal/model"
	"omm8/internal/turns"
)

// m8_state is called often over a long session: its answer stays small.

// maxStateChanges is how many of the user's changes m8_state lists.
const maxStateChanges = 40

// changeReport is m8_state's changes: the user's, one per cell (from its
// first value to its last), the latest maxStateChanges of them, and how
// many were left out; then how many cells omm8 changed, which its own
// answers (receipts) have already reported. Stepping one parameter from
// SAW to PULSE shows each value in between: that is one change.
func changeReport(changes []model.Change, now time.Time) (list []map[string]any, older, ours int) {
	user := map[string]*model.Change{}
	omm8 := map[string]bool{}
	for _, c := range changes {
		if c.Source != "user" {
			omm8[c.Cell] = true
			continue
		}
		if u, ok := user[c.Cell]; ok {
			u.After, u.At = c.After, c.At
			continue
		}
		user[c.Cell] = &c
	}
	var kept []*model.Change
	for _, c := range user {
		if c.Before != c.After { // put back as it was: no change
			kept = append(kept, c)
		}
	}
	slices.SortFunc(kept, func(a, b *model.Change) int { return a.At.Compare(b.At) })
	if len(kept) > maxStateChanges {
		older = len(kept) - maxStateChanges
		kept = kept[older:]
	}
	list = []map[string]any{}
	for _, c := range kept {
		list = append(list, c.Report(now))
	}
	return list, older, len(omm8)
}

// knownReport is what omm8 has seen, as number ranges by kind, such as
// {"phrase": "00-0F 1A"}, from model.Known's "phrase 1A".
func knownReport(known []string) map[string]string {
	byKind := map[string][]int{}
	for _, k := range known {
		kind, num, _ := strings.Cut(k, " ")
		n, err := strconv.ParseInt(num, 16, 32)
		if err != nil {
			continue
		}
		byKind[kind] = append(byKind[kind], int(n))
	}
	out := map[string]string{}
	for kind, nums := range byKind {
		slices.Sort(nums)
		var parts []string
		for i := 0; i < len(nums); {
			j := i
			for j+1 < len(nums) && nums[j+1] == nums[j]+1 {
				j++
			}
			if j > i {
				parts = append(parts, fmt.Sprintf("%02X-%02X", nums[i], nums[j]))
			} else {
				parts = append(parts, fmt.Sprintf("%02X", nums[i]))
			}
			i = j + 1
		}
		out[kind] = strings.Join(parts, " ")
	}
	return out
}

// compactJSON is v, an object, with one key per line and each value on
// its line: easy to read, and much shorter than fully indented.
func compactJSON(v map[string]any) string {
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	b.WriteString("{")
	for i, k := range keys {
		val, _ := turns.JSON(v[k], "")
		key, _ := turns.JSON(k, "")
		if list, ok := v[k].([]map[string]any); ok && len(list) > 0 {
			// A list of objects: one per line.
			var items []string
			for _, item := range list {
				line, _ := turns.JSON(item, "")
				items = append(items, "  "+string(line))
			}
			val = []byte("[\n" + strings.Join(items, ",\n") + "\n ]")
		}
		sep := ","
		if i == len(keys)-1 {
			sep = ""
		}
		fmt.Fprintf(&b, "\n %s: %s%s", key, val, sep)
	}
	b.WriteString("\n}")
	return b.String()
}
