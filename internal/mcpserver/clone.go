package mcpserver

import (
	"strconv"

	"omm8/internal/editor"
	"omm8/internal/model"
)

// clonedPhrases is what a deep clone made of orig's phrases, row by row,
// from chain clone as the model saw it last: the original phrase -> its
// copy ("03" -> "07"). Rows the model hasn't seen fresh are left out.
func (s *Server) clonedPhrases(orig editor.Grid, clone int) map[string]string {
	out := map[string]string{}
	for r, cells := range orig.Rows {
		row, err := strconv.ParseInt(r, 16, 0)
		p := cells["phrase"]
		if err != nil || p == "" {
			continue
		}
		if c, ok := s.model.Fresh(model.GridKey(model.Chain, clone, int(row), "phrase")); ok && c != "" {
			out[p] = c
		}
	}
	return out
}
