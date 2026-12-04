package build

// resource_build_definition_framework_collections.go — helpers that turn the API's optional
// collections and scalars into model values for betterado_build_definition, and back.
//
// The service reports an unset collection as null, an empty list or an empty map depending on
// the field. The helpers fold all of those to null unless the prior value (the plan on a write,
// the state on a read) was an explicit empty collection, so a configuration that omits the
// attribute never shows a difference and one that sets it empty is kept as written.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// bdFwMapFromAPI maps an API string map onto a model map. When prior is known the result holds
// only the keys prior holds, so keys the service adds on its own never contradict a plan; an
// empty API map is null unless prior is an explicit empty map. Without a prior value every API
// key is reported.
func bdFwMapFromAPI(api map[string]string, prior types.Map) types.Map {
	if bdFwKnown(prior) {
		kept := make(map[string]string, len(prior.Elements()))
		for key := range prior.Elements() {
			if v, ok := api[key]; ok {
				kept[key] = v
			}
		}
		return bdFwMapValue(kept)
	}
	if len(api) == 0 {
		return types.MapNull(types.StringType)
	}
	return bdFwMapValue(api)
}

// bdFwOptionalMapFromAPI maps an API string map onto an Optional attribute: it is reported as
// given, and an empty one is null unless prior is an explicit empty map.
func bdFwOptionalMapFromAPI(api *map[string]string, prior types.Map) types.Map {
	if api == nil || len(*api) == 0 {
		if bdFwKnown(prior) && len(prior.Elements()) == 0 {
			return prior
		}
		return types.MapNull(types.StringType)
	}
	return bdFwMapValue(*api)
}

func bdFwMapValue(m map[string]string) types.Map {
	values := make(map[string]attr.Value, len(m))
	for k, v := range m {
		values[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, values)
}

// bdFwOptionalListFromAPI maps an API string slice onto an Optional list attribute.
func bdFwOptionalListFromAPI(api *[]string, prior types.List) types.List {
	if api == nil || len(*api) == 0 {
		if bdFwKnown(prior) && len(prior.Elements()) == 0 {
			return prior
		}
		return types.ListNull(types.StringType)
	}
	return bdFwStringList(*api)
}

func bdFwStringList(values []string) types.List {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.ListValueMust(types.StringType, elems)
}

// bdFwStringsFromList reads a list of strings; null and unknown yield nil.
func bdFwStringsFromList(ctx context.Context, list types.List) ([]string, error) {
	if !bdFwKnown(list) {
		return nil, nil
	}
	var out []string
	if diags := list.ElementsAs(ctx, &out, false); diags.HasError() {
		return nil, fmt.Errorf("reading a list of strings: %s", diags)
	}
	return out, nil
}

// bdFwStringsFromMap reads a map of strings; null and unknown yield nil.
func bdFwStringsFromMap(ctx context.Context, m types.Map) (map[string]string, error) {
	if !bdFwKnown(m) {
		return nil, nil
	}
	var out map[string]string
	if diags := m.ElementsAs(ctx, &out, false); diags.HasError() {
		return nil, fmt.Errorf("reading a map of strings: %s", diags)
	}
	return out, nil
}

// bdFwNonEmptyStringPtr returns a pointer to a known value, nil for null and unknown. Unlike
// bdFwStringPtr it also drops an empty string, which the API treats as "unset".
func bdFwNonEmptyStringPtr(v types.String) *string {
	if !bdFwKnown(v) || v.ValueString() == "" {
		return nil
	}
	s := v.ValueString()
	return &s
}
