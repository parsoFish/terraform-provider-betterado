package accounts

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
)

// organizationPropertiesPriorKey is the private-state key of what the record
// held for the managed property names before Terraform first wrote them.
const organizationPropertiesPriorKey = "prior_properties"

// priorBag reads the record and returns what it holds for names, as a Bag.
func (r *organizationPropertiesResource) priorBag(ctx context.Context, scope organization.Scope, names []string) (adoption.Bag, error) {
	rec, err := r.record(ctx, scope, names)
	if err != nil {
		return nil, err
	}
	have, err := organizationPropertiesSelect(rec, names)
	if err != nil {
		return nil, err
	}
	return adoption.BagOf(names, have), nil
}

// recordAdopted records what the organization holds for the managed names
// before the first write.
func (r *organizationPropertiesResource) recordAdopted(ctx context.Context, store adoption.Store, scope organization.Scope, names []string) diag.Diagnostics {
	var diags diag.Diagnostics
	bag, err := r.priorBag(ctx, scope, names)
	if err != nil {
		diags.AddError("Error reading organization properties before setting them", err.Error())
		return diags
	}
	diags.Append(adoption.Record(ctx, store, organizationPropertiesPriorKey, bag)...)
	return diags
}

// recordAdded extends the record with the names the configuration manages now
// and the record does not know yet. Without a record (an imported resource)
// nothing is recorded: destroy leaves the properties alone.
func (r *organizationPropertiesResource) recordAdded(ctx context.Context, store adoption.Store, scope organization.Scope, names []string) diag.Diagnostics {
	recorded, found, diags := adoption.Recorded[adoption.Bag](ctx, store, organizationPropertiesPriorKey)
	if diags.HasError() || !found {
		return diags
	}
	var fresh []string
	for _, name := range names {
		if _, known := recorded[name]; !known {
			fresh = append(fresh, name)
		}
	}
	if len(fresh) == 0 {
		return diags
	}
	bag, err := r.priorBag(ctx, scope, fresh)
	if err != nil {
		diags.AddError("Error reading organization properties before adding to them", err.Error())
		return diags
	}
	have := map[string]string{}
	for name, value := range bag {
		if value != nil {
			have[name] = *value
		}
	}
	diags.Append(adoption.Record(ctx, store, organizationPropertiesPriorKey, recorded.Extend(fresh, have))...)
	return diags
}

// restorePrior puts every managed property back to what the record held when
// the resource adopted it: a property that existed gets its recorded value, one
// that did not is removed, and the read-back confirms both. A resource without
// a record (an imported one) leaves the properties as they are.
func (r *organizationPropertiesResource) restorePrior(ctx context.Context, store adoption.Store, scope organization.Scope, names []string) diag.Diagnostics {
	oc, orgName, err := r.organization()
	if err != nil {
		var diags diag.Diagnostics
		diags.AddError("Error restoring organization properties", err.Error())
		return diags
	}
	return adoption.Restore(ctx, store, adoption.Plan[adoption.Bag]{
		What: fmt.Sprintf("%s properties %v", scope, names),
		Key:  organizationPropertiesPriorKey,
		Put: func(ctx context.Context, want adoption.Bag) error {
			// The names to remove are the ones the record shows, and a stale read that does not show
			// a name yet would leave it there: take the record only once two reads agree.
			rec, err := r.waiter.until(ctx, r.recordReader(scope, names), nil, "the same properties")
			if err != nil {
				return err
			}
			existing, absent := want.Restorable(names)
			// Remove only what is still there: removing a missing name is an
			// error on some routes.
			present := map[string]string{}
			for _, name := range absent {
				if _, ok := organizationPropertiesLookup(rec, name); ok {
					present[name] = ""
				}
			}
			ops := organizationPropertiesPatch(present, existing)
			if len(ops) == 0 {
				return nil
			}
			return oc.UpdateProperties(ctx, orgName, scope, *rec.Id, ops)
		},
		Get:      func(ctx context.Context) (adoption.Bag, error) { return r.priorBag(ctx, scope, names) },
		Matches:  func(want, got adoption.Bag) bool { return want.Same(got, names) },
		Gone:     utils.ResponseWasNotFound,
		Timeout:  r.waiter.timeout,
		Interval: r.waiter.interval,
	})
}
