package collection

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/orgcollection"
)

// collectionPropertiesPriorKey is the private-state key of what the bag held
// for the managed property names before Terraform first wrote them.
const collectionPropertiesPriorKey = "prior_properties"

// collectionPropertiesLowerKeys returns the sorted lower-cased names of m: the
// service keys the bag case-insensitively, so the record does too.
func collectionPropertiesLowerKeys(m map[string]string) []string {
	lower := make(map[string]string, len(m))
	for k := range m {
		lower[strings.ToLower(k)] = ""
	}
	return collectionSortedKeys(lower)
}

// recordNames records what the bag holds for the names in want that the record
// does not know yet. current is the whole bag, read before the write.
func (r *collectionPropertiesResource) recordNames(ctx context.Context, store adoption.Store, want map[string]string, current map[string]string) diag.Diagnostics {
	recorded, found, diags := adoption.Recorded[adoption.Bag](ctx, store, collectionPropertiesPriorKey)
	if diags.HasError() {
		return diags
	}
	names := collectionPropertiesLowerKeys(want)
	if !found {
		recorded = adoption.Bag{}
	}
	diags.Append(adoption.Record(ctx, store, collectionPropertiesPriorKey, recorded.Extend(names, current))...)
	return diags
}

// recordAdded extends an existing record with the names the configuration
// manages now. Without a record (an imported resource) nothing is recorded:
// destroy leaves the properties alone.
func (r *collectionPropertiesResource) recordAdded(ctx context.Context, store adoption.Store, want map[string]string) diag.Diagnostics {
	recorded, found, diags := adoption.Recorded[adoption.Bag](ctx, store, collectionPropertiesPriorKey)
	if diags.HasError() || !found {
		return diags
	}
	var fresh []string
	for _, name := range collectionPropertiesLowerKeys(want) {
		if _, known := recorded[name]; !known {
			fresh = append(fresh, name)
		}
	}
	if len(fresh) == 0 {
		return diags
	}
	_, current, err := r.bag(ctx)
	if err != nil {
		diags.AddError("Reading the collection property bag before adding to it failed", err.Error())
		return diags
	}
	diags.Append(adoption.Record(ctx, store, collectionPropertiesPriorKey, recorded.Extend(fresh, current))...)
	return diags
}

// restorePrior puts every managed property back to what the bag held when the
// resource adopted it: a property that existed gets its recorded value, one that
// did not is removed, and the read-back confirms both. A resource without a
// record (an imported one) leaves the properties as they are.
func (r *collectionPropertiesResource) restorePrior(ctx context.Context, store adoption.Store, collectionID string, managed map[string]string) diag.Diagnostics {
	names := collectionPropertiesLowerKeys(managed)
	cfg := r.settle.withDefaults()
	return adoption.Restore(ctx, store, adoption.Plan[adoption.Bag]{
		What: fmt.Sprintf("properties of collection %s", collectionID),
		Key:  collectionPropertiesPriorKey,
		Put: func(ctx context.Context, want adoption.Bag) error {
			existing, absent := want.Restorable(names)
			dropped := make(map[string]string, len(absent))
			for _, name := range absent {
				dropped[name] = ""
			}
			ops := collectionPropertiesDiff(dropped, nil)
			for _, name := range collectionSortedKeys(existing) {
				ops = append(ops, orgcollection.PropertyPatchOperation{Op: collectionPropertiesOpAdd, Path: collectionPropertyPointer(name), Value: existing[name]})
			}
			if len(ops) == 0 {
				return nil
			}
			return r.collections.PatchProperties(ctx, collectionID, ops)
		},
		Get: func(ctx context.Context) (adoption.Bag, error) {
			_, bag, err := r.bag(ctx)
			if err != nil {
				return nil, err
			}
			return adoption.BagOf(names, bag), nil
		},
		Matches:  func(want, got adoption.Bag) bool { return want.Same(got, names) },
		Gone:     orgcollection.IsNotFound,
		Timeout:  cfg.timeout,
		Interval: cfg.interval,
	})
}
