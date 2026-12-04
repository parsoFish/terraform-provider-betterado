package workitemtracking

// data_workitem_type_shared_framework.go — helpers shared by the project-level
// work item type data sources (betterado_workitem_types,
// betterado_workitem_type_categories, betterado_workitem_type_category,
// betterado_workitem_type_states, betterado_workitem_type_fields and
// betterado_workitem_type_colors_icons).

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// witTypeDSConfigure extracts the aggregated client from the provider data.
func witTypeDSConfigure(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.AggregatedClient {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return nil
	}
	return c
}

// witTypeDSProjectAttribute is the required project_id attribute every one of
// these data sources takes.
func witTypeDSProjectAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Required:    true,
		Description: "The ID or the name of the project.",
		Validators: []validator.String{
			stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
		},
	}
}

// witTypeDSRequiredText is a required, non-blank string attribute.
func witTypeDSRequiredText(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Required:    true,
		Description: description,
		Validators: []validator.String{
			stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
		},
	}
}

// witTypeDSReadError turns a failed API call into a diagnostic: a 404 is a
// "Not found" error, anything else a "Read error". Nothing is swallowed.
func witTypeDSReadError(diags *diag.Diagnostics, datasourceName, what string, err error) {
	if utils.ResponseWasNotFound(err) {
		diags.AddError("Not found", fmt.Sprintf("%s: %s not found: %+v", datasourceName, what, err))
		return
	}
	diags.AddError("Read error", fmt.Sprintf("%s: reading %s failed: %+v", datasourceName, what, err))
}

// witTypeDSStringList converts an optional string slice to a (never null)
// list of strings.
func witTypeDSStringList(ctx context.Context, values *[]string) (types.List, diag.Diagnostics) {
	items := []string{}
	if values != nil {
		items = *values
	}
	return types.ListValueFrom(ctx, types.StringType, items)
}

// witTypeDSString returns the pointed-to string, or "" when nil.
func witTypeDSString(s *string) types.String {
	if s == nil {
		return types.StringValue("")
	}
	return types.StringValue(*s)
}

// witTypeDSBool returns the pointed-to bool, or false when nil.
func witTypeDSBool(b *bool) types.Bool {
	if b == nil {
		return types.BoolValue(false)
	}
	return types.BoolValue(*b)
}

// witTypeDSAnyText renders a JSON value of unknown type (a field's default or
// allowed value) as text: strings as they are, null as "", everything else as
// its JSON encoding.
func witTypeDSAnyText(v interface{}) (string, error) {
	switch x := v.(type) {
	case nil:
		return "", nil
	case string:
		return x, nil
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return "", fmt.Errorf("encoding value %v: %w", x, err)
		}
		return string(b), nil
	}
}

// witTypeDSObjectList builds a list of objects, reporting any conversion
// failure as a diagnostic.
func witTypeDSObjectList(ctx context.Context, attrTypes map[string]attr.Type, items interface{}) (types.List, diag.Diagnostics) {
	return types.ListValueFrom(ctx, types.ObjectType{AttrTypes: attrTypes}, items)
}
