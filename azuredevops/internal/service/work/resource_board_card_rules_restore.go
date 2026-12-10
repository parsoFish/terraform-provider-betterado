package work

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// boardCardRulesPriorKey names the private state entry that records the rules
// a board had when the resource first managed them.
const boardCardRulesPriorKey = "board_card_rules_prior"

// boardCardRulesGet reads the rules of a board.
func (r *BoardCardRulesResource) get(ctx context.Context, project, team, board string) (*adowork.BoardCardRuleSettings, error) {
	return r.client.WorkClient.GetBoardCardRuleSettings(ctx, adowork.GetBoardCardRuleSettingsArgs{
		Project: converter.String(project),
		Team:    converter.String(team),
		Board:   converter.String(board),
	})
}

// boardCardRulesRecordable returns the rules of an answer as they are recorded
// and sent back: by kind, in order, without the clauses the service derives
// from each filter and drops when it is given them.
func boardCardRulesRecordable(got *adowork.BoardCardRuleSettings) map[string][]adowork.Rule {
	out := map[string][]adowork.Rule{}
	if got == nil || got.Rules == nil {
		return out
	}
	for kind, rules := range *got.Rules {
		if len(rules) == 0 {
			continue
		}
		kept := make([]adowork.Rule, 0, len(rules))
		for _, rule := range rules {
			rule.Clauses = nil
			if rule.Settings == nil {
				empty := map[string]string{}
				rule.Settings = &empty
			}
			kept = append(kept, rule)
		}
		out[kind] = kept
	}
	return out
}

// boardCardRulesAdopt records the rules the board holds before the first
// write, so that destroying the resource can put them back.
func (r *BoardCardRulesResource) adopt(ctx context.Context, resp *resource.CreateResponse, project, team, board string) {
	got, err := r.get(ctx, project, team, board)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("creating board card rules", fmt.Sprintf("board %q of team %q in project %q does not exist", board, team, project))
			return
		}
		resp.Diagnostics.AddError("creating board card rules", fmt.Sprintf("Get card rules of board %q of team %q: %v", board, team, err))
		return
	}
	resp.Diagnostics.Append(adoption.Record(ctx, resp.Private, boardCardRulesPriorKey, boardCardRulesRecordable(got))...)
}

// boardCardRulesRestoreBody is the PATCH that puts recorded back: every kind
// the board holds now, or that the service knows, and the recorded one does
// not have is emptied, because the service keeps a kind whose key is absent.
func boardCardRulesRestoreBody(recorded map[string][]adowork.Rule, current *adowork.BoardCardRuleSettings) map[string][]adowork.Rule {
	body := map[string][]adowork.Rule{}
	for kind, rules := range recorded {
		body[kind] = rules
	}
	kinds := append([]string(nil), boardCardRulesKnownKinds...)
	if current != nil && current.Rules != nil {
		for kind := range *current.Rules {
			kinds = append(kinds, kind)
		}
	}
	for _, kind := range kinds {
		if _, ok := body[kind]; !ok {
			body[kind] = []adowork.Rule{}
		}
	}
	return body
}

// boardCardRulesSameRules reports whether got shows the rules in want: per
// kind the same rules in the same order, each with the same name, enabled
// flag, filter (as the service spells it) and style. A kind with no rules is
// the same as an absent kind.
func boardCardRulesSameRules(want, got map[string][]adowork.Rule) bool {
	kinds := map[string]bool{}
	for k := range want {
		kinds[k] = true
	}
	for k := range got {
		kinds[k] = true
	}
	for kind := range kinds {
		w, g := want[kind], got[kind]
		if len(w) != len(g) {
			return false
		}
		for i := range w {
			if !boardCardRulesSameRule(w[i], g[i]) {
				return false
			}
		}
	}
	return true
}

func boardCardRulesSameRule(w, g adowork.Rule) bool {
	if converter.ToString(w.Name, "") != converter.ToString(g.Name, "") ||
		!strings.EqualFold(converter.ToString(w.IsEnabled, ""), converter.ToString(g.IsEnabled, "")) ||
		!boardCardRulesSameFilter(converter.ToString(w.Filter, ""), converter.ToString(g.Filter, "")) {
		return false
	}
	ws, gs := map[string]string{}, map[string]string{}
	if w.Settings != nil {
		ws = *w.Settings
	}
	if g.Settings != nil {
		gs = *g.Settings
	}
	if len(ws) != len(gs) {
		return false
	}
	for k, v := range ws {
		if gv, ok := gs[k]; !ok || gv != v {
			return false
		}
	}
	return true
}

// boardCardRulesRestorePlan says how to put the recorded rules of one board back.
func (r *BoardCardRulesResource) restorePlan(ctx context.Context, project, team, board string) adoption.Plan[map[string][]adowork.Rule] {
	return adoption.Plan[map[string][]adowork.Rule]{
		What: fmt.Sprintf("board card rules of board %q of team %q", board, team),
		Key:  boardCardRulesPriorKey,
		Put: func(_ context.Context, recorded map[string][]adowork.Rule) error {
			current, err := r.get(ctx, project, team, board)
			if err != nil {
				return err
			}
			body := boardCardRulesRestoreBody(recorded, current)
			_, err = r.client.WorkClient.UpdateBoardCardRuleSettings(ctx, adowork.UpdateBoardCardRuleSettingsArgs{
				Project:               converter.String(project),
				Team:                  converter.String(team),
				Board:                 converter.String(board),
				BoardCardRuleSettings: &adowork.BoardCardRuleSettings{Rules: &body},
			})
			return err
		},
		Get: func(_ context.Context) (map[string][]adowork.Rule, error) {
			got, err := r.get(ctx, project, team, board)
			if err != nil {
				return nil, err
			}
			return boardCardRulesRecordable(got), nil
		},
		Matches:  boardCardRulesSameRules,
		Gone:     utils.ResponseWasNotFound,
		Timeout:  r.settleTimeout,
		Interval: r.settleInterval,
	}
}

// restore puts the recorded rules back (see adoption.Restore).
func (r *BoardCardRulesResource) restore(ctx context.Context, private adoption.Store, project, team, board string) diag.Diagnostics {
	return adoption.Restore(ctx, private, r.restorePlan(ctx, project, team, board))
}
