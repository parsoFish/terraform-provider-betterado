package core

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

// projectPropertiesPriorKey is the private-state key of what the project held
// for the managed property names before Terraform first wrote them.
const projectPropertiesPriorKey = "prior_properties"

// readAll returns every property the project holds.
func (r *ProjectPropertiesResource) readAll(projectID uuid.UUID) (map[string]string, error) {
	props, err := r.client.CoreClient.GetProjectProperties(r.client.Ctx, adocore.GetProjectPropertiesArgs{ProjectId: &projectID})
	if err != nil {
		return nil, err
	}
	return projectPropertiesToMap(props), nil
}

// restorePrior puts every managed property back to what the project held when
// the resource adopted it: a property that existed gets its recorded value, one
// that did not is removed, and the read-back confirms both. A resource without
// a record (an imported one) leaves the properties as they are.
func (r *ProjectPropertiesResource) restorePrior(ctx context.Context, store adoption.Store, projectID uuid.UUID, managed []string) diag.Diagnostics {
	return adoption.Restore(ctx, store, adoption.Plan[adoption.Bag]{
		What: fmt.Sprintf("properties of project %s", projectID),
		Key:  projectPropertiesPriorKey,
		Put: func(_ context.Context, want adoption.Bag) error {
			existing, absent := want.Restorable(managed)
			dropped := make(map[string]string, len(absent))
			for _, name := range absent {
				dropped[name] = ""
			}
			return r.patch(projectID, projectPropertiesPatch(dropped, existing))
		},
		Get: func(context.Context) (adoption.Bag, error) {
			all, err := r.readAll(projectID)
			if err != nil {
				return nil, err
			}
			return adoption.BagOf(managed, all), nil
		},
		Matches:  func(want, got adoption.Bag) bool { return want.Same(got, managed) },
		Gone:     utils.ResponseWasNotFound,
		Timeout:  defaultProjectPropertiesConverge.timeout,
		Interval: defaultProjectPropertiesConverge.interval,
	})
}

// recordAdded extends the record with the names the configuration manages now
// and the record does not know yet. Without a record (an imported resource)
// nothing is recorded: destroy leaves the properties alone.
func (r *ProjectPropertiesResource) recordAdded(ctx context.Context, store adoption.Store, projectID uuid.UUID, want map[string]string) diag.Diagnostics {
	recorded, found, diags := adoption.Recorded[adoption.Bag](ctx, store, projectPropertiesPriorKey)
	if diags.HasError() || !found {
		return diags
	}
	var fresh []string
	for _, name := range sortedKeys(want) {
		if _, known := recorded[name]; !known {
			fresh = append(fresh, name)
		}
	}
	if len(fresh) == 0 {
		return diags
	}
	current, err := r.readAll(projectID)
	if err != nil {
		diags.AddError("reading project properties before adding to them", err.Error())
		return diags
	}
	diags.Append(adoption.Record(ctx, store, projectPropertiesPriorKey, recorded.Extend(fresh, current))...)
	return diags
}
