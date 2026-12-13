package core

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

// projectFeaturesPriorKey is the private-state key holding the state each managed
// feature had before the resource first changed it.
const projectFeaturesPriorKey = "prior_project_features"

// projectFeaturesPrior is the adoption record: feature short name to the state the
// service reported before the resource wrote it.
type projectFeaturesPrior map[string]string

// currentStates reads the state of every project feature, by short name.
func (r *ProjectFeaturesResource) currentStates(ctx context.Context, projectID string) (map[string]string, error) {
	states, err := getProjectFeatureStates(ctx, r.client.FeatureManagementClient, projectID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(*states))
	for k, v := range *states {
		out[string(k)] = string(v)
	}
	return out, nil
}

// adopt records the state the service reports now for every feature in features.
func (r *ProjectFeaturesResource) adopt(ctx context.Context, store adoption.Store, projectID string, features map[string]string) diag.Diagnostics {
	var diags diag.Diagnostics
	current, err := r.currentStates(ctx, projectID)
	if err != nil {
		diags.AddError("reading project features before adopting them", err.Error())
		return diags
	}
	prior := projectFeaturesPrior{}
	for k := range features {
		if state, ok := current[k]; ok {
			prior[k] = state
		}
	}
	diags.Append(adoption.Record(ctx, store, projectFeaturesPriorKey, prior)...)
	return diags
}

// extendRecord adds to an existing record the features an update starts to manage, with
// the state they have now. A resource without a record (an imported one) stays without.
func (r *ProjectFeaturesResource) extendRecord(ctx context.Context, from, to adoption.Store, projectID string, features map[string]string) diag.Diagnostics {
	prior, found, diags := adoption.Recorded[projectFeaturesPrior](ctx, from, projectFeaturesPriorKey)
	if diags.HasError() || !found {
		return diags
	}
	var added []string
	for k := range features {
		if _, ok := prior[k]; !ok {
			added = append(added, k)
		}
	}
	if len(added) == 0 {
		return diags
	}
	current, err := r.currentStates(ctx, projectID)
	if err != nil {
		diags.AddError("reading project features before managing more of them", err.Error())
		return diags
	}
	extended := projectFeaturesPrior{}
	for k, v := range prior {
		extended[k] = v
	}
	for _, k := range added {
		if state, ok := current[k]; ok {
			extended[k] = state
		}
	}
	diags.Append(adoption.Record(ctx, to, projectFeaturesPriorKey, extended)...)
	return diags
}

// restore puts every recorded feature back to its recorded state and reads the states back.
func (r *ProjectFeaturesResource) restore(ctx context.Context, store adoption.Store, projectID string) diag.Diagnostics {
	return adoption.Restore(ctx, store, adoption.Plan[projectFeaturesPrior]{
		What: fmt.Sprintf("features of project %s", projectID),
		Key:  projectFeaturesPriorKey,
		Put: func(ctx context.Context, want projectFeaturesPrior) error {
			if len(want) == 0 {
				return nil
			}
			_, err := r.applyFeatureStates(ctx, projectID, want, nil)
			return err
		},
		Get: func(ctx context.Context) (projectFeaturesPrior, error) {
			current, err := r.currentStates(ctx, projectID)
			return projectFeaturesPrior(current), err
		},
		Matches: func(want, got projectFeaturesPrior) bool {
			keys := make([]string, 0, len(want))
			for k := range want {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if got[k] != want[k] {
					return false
				}
			}
			return true
		},
		Gone: utils.ResponseWasNotFound,
	})
}
