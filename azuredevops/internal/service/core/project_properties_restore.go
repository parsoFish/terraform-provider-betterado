package core

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// projectPropertiesPriorKey is the private-state key of what the project held
	// for the managed property names (lower-cased: the service ignores case) before
	// Terraform first wrote them.
	projectPropertiesPriorKey = "prior_properties"
	// projectPropertiesSpellingKey is the private-state key of the spelling the service
	// held for each of those names that existed, so a restore puts the casing back too.
	projectPropertiesSpellingKey = "prior_property_spellings"
)

// readAll returns every property the project holds, by the spelling the service stores.
func (r *ProjectPropertiesResource) readAll(ctx context.Context, projectID uuid.UUID) (map[string]string, error) {
	props, err := r.client.CoreClient.GetProjectProperties(ctx, adocore.GetProjectPropertiesArgs{ProjectId: &projectID})
	if err != nil {
		return nil, err
	}
	return projectPropertiesToMap(props), nil
}

// recordNames extends the record (recorded may be empty) with the managed names it does not know
// yet, as the project holds them now. current is the whole bag, read before the write.
func (r *ProjectPropertiesResource) recordNames(ctx context.Context, store adoption.Store, recorded adoption.Bag, want, current map[string]string) diag.Diagnostics {
	var diags diag.Diagnostics
	var fresh []string
	for _, name := range projectPropertiesLowerKeys(want) {
		if _, known := recorded[name]; !known {
			fresh = append(fresh, name)
		}
	}
	if len(fresh) == 0 {
		return diags
	}
	extended := recorded.Extend(fresh, projectPropertiesFold(current))
	diags.Append(adoption.Record(ctx, store, projectPropertiesPriorKey, extended)...)
	if diags.HasError() {
		return diags
	}
	spellings, _, d := adoption.Recorded[map[string]string](ctx, store, projectPropertiesSpellingKey)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	held := make([]string, 0, len(current))
	for name := range current {
		held = append(held, name)
	}
	merged := map[string]string{}
	for k, v := range spellings {
		merged[k] = v
	}
	for k, v := range adoption.Spellings(fresh, held) {
		merged[k] = v
	}
	diags.Append(adoption.Record(ctx, store, projectPropertiesSpellingKey, merged)...)
	return diags
}

// restorePrior puts every managed property back to what the project held when
// the resource adopted it: a property that existed gets its recorded value (under
// the spelling the service stored), one that did not is removed, and the read-back
// confirms both. A resource without a record (an imported one) leaves the properties
// as they are.
func (r *ProjectPropertiesResource) restorePrior(ctx context.Context, store adoption.Store, projectID uuid.UUID, managed []string) diag.Diagnostics {
	names := projectPropertiesLowerKeys(toNameMap(managed))
	spellings, _, diags := adoption.Recorded[map[string]string](ctx, store, projectPropertiesSpellingKey)
	if diags.HasError() {
		return diags
	}
	diags.Append(adoption.Restore(ctx, store, adoption.Plan[adoption.Bag]{
		What: fmt.Sprintf("properties of project %s", projectID),
		Key:  projectPropertiesPriorKey,
		Put: func(_ context.Context, want adoption.Bag) error {
			existing, absent := want.Restorable(names)
			ops := make([]webapi.JsonPatchOperation, 0, len(existing)+len(absent))
			for _, name := range absent {
				ops = append(ops, webapi.JsonPatchOperation{
					Op:   converter.ToPtr(webapi.OperationValues.Remove),
					Path: converter.String("/" + name),
				})
			}
			for _, name := range sortedKeys(existing) {
				ops = append(ops, webapi.JsonPatchOperation{
					Op:    converter.ToPtr(webapi.OperationValues.Add),
					Path:  converter.String("/" + adoption.Spelling(spellings, name)),
					Value: converter.String(existing[name]),
				})
			}
			return r.patch(ctx, projectID, ops)
		},
		Get: func(context.Context) (adoption.Bag, error) {
			all, err := r.readAll(ctx, projectID)
			if err != nil {
				return nil, err
			}
			return adoption.BagOf(names, projectPropertiesFold(all)), nil
		},
		Matches:  func(want, got adoption.Bag) bool { return want.Same(got, names) },
		Gone:     utils.ResponseWasNotFound,
		Timeout:  defaultProjectPropertiesConverge.timeout,
		Interval: defaultProjectPropertiesConverge.interval,
	})...)
	return diags
}

func toNameMap(names []string) map[string]string {
	out := make(map[string]string, len(names))
	for _, n := range names {
		out[n] = ""
	}
	return out
}

// recordAdded extends the record with the names the configuration manages now
// and the record does not know yet. Without a record (an imported resource)
// nothing is recorded: destroy leaves the properties alone.
func (r *ProjectPropertiesResource) recordAdded(ctx context.Context, store adoption.Store, projectID uuid.UUID, want map[string]string) diag.Diagnostics {
	recorded, found, diags := adoption.Recorded[adoption.Bag](ctx, store, projectPropertiesPriorKey)
	if diags.HasError() || !found {
		return diags
	}
	current, err := r.readAll(ctx, projectID)
	if err != nil {
		diags.AddError("reading project properties before adding to them", err.Error())
		return diags
	}
	diags.Append(r.recordNames(ctx, store, recorded, want, current)...)
	return diags
}
