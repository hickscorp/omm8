package mcpserver

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"omm8/internal/recipe"
	"omm8/internal/turns"
)

// recipes are the table recipes: the options', or omm8's own.
func (s *Server) recipes() map[string]recipe.Recipe {
	if s.opts.Recipes != nil {
		return s.opts.Recipes
	}
	return recipe.BuiltIn()
}

// addRecipeTools adds m8_table_recipe.
func (s *Server) addRecipeTools(ts toolset) {
	type recipeIn struct {
		Recipe     string            `json:"recipe,omitempty" jsonschema:"The recipe's name; none lists the recipes with their settings"`
		Settings   map[string]string `json:"settings,omitempty" jsonschema:"The recipe's settings by name, such as {\"chance\": \"75\"}; the others take their defaults"`
		Instrument string            `json:"instrument,omitempty" jsonschema:"Instrument number 00-7F (hex): write its table. Give this or table"`
		Table      string            `json:"table,omitempty" jsonschema:"Table number 00-FF (hex), or \"auto\" for an empty one of 80-FF that no TBX or TBL omm8 has seen plays. Give this or instrument"`
		Force      bool              `json:"force,omitempty" jsonschema:"Don't wait for the user: only when they asked for this now"`
	}
	tool(ts, "m8_table_recipe", `Write a named table pattern: a vibrato that wavers, a random transpose
of the song, a drift, a gate, an octave jump. Without recipe, lists the
recipes, their settings (type, default) and their rows.
- It expands the recipe with the settings given, then writes the table as
  m8_set_table with exact=true would: the rows not in the recipe are
  emptied. The answer has the rows written (edit them with m8_set_table)
  and what the table does.
- Each effect command the table didn't have costs about 2 s on the M8:
  a first write takes 10 to 15 s, the same recipe again with other
  values about 1 s.
- Recipes come from omm8, then the user's and the project's settings files
  ("recipes" in ~/.config/omm8/config.json and .omm8/config.json).
- Put TBX with the table's number in a phrase to play a table of 80-FF.
- A recipe of your own: a TIC in every FX column (each column runs at
  its own; the transpose and volume follow FX1's), and a HOP or THO on a
  row of its own, after the last: that row takes no time.`,
		func(ctx context.Context, in recipeIn) (*mcp.CallToolResult, error) {
			all := s.recipes()
			names := slices.Sorted(maps.Keys(all))
			if in.Recipe == "" {
				b, err := turns.JSON(map[string]any{"recipes": all, "types": recipe.Types}, " ")
				if err != nil {
					return nil, err
				}
				return text("ok\n" + string(b)), nil
			}
			r, ok := all[in.Recipe]
			if !ok {
				return failed("no recipe %q (recipes: %s)", in.Recipe, strings.Join(names, ", ")), nil
			}
			rows, err := r.Expand(in.Settings)
			if err != nil {
				return failed("%s: %v", in.Recipe, err), nil
			}
			steps := make([]TableStep, len(rows))
			for i, row := range rows {
				steps[i] = TableStep{Row: row.Row, Transpose: row.Transpose, Volume: row.Volume, FX1: row.FX1, FX2: row.FX2, FX3: row.FX3}
			}
			return s.setTable(ctx, setTableIn{Instrument: in.Instrument, Table: in.Table, Rows: steps, Exact: true, Force: in.Force},
				map[string]any{"recipe": in.Recipe, "rows": rows})
		})
}
