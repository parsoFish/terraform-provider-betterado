package organizationaccount

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	sdk "github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organizationaccount"
)

// organizationAccountModel is the Terraform state shared by the
// betterado_organization resource and data source.
type organizationAccountModel struct {
	ID                 types.String `tfsdk:"id"`
	Name               types.String `tfsdk:"name"`
	Type               types.String `tfsdk:"type"`
	Status             types.String `tfsdk:"status"`
	PreferredRegion    types.String `tfsdk:"preferred_region"`
	PreferredGeography types.String `tfsdk:"preferred_geography"`
	Collections        types.List   `tfsdk:"collections"`
	DateCreated        types.String `tfsdk:"date_created"`
	LastUpdated        types.String `tfsdk:"last_updated"`
	Properties         types.Map    `tfsdk:"properties"`
}

func organizationAccountCollectionAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"id":   types.StringType,
		"name": types.StringType,
		"data": types.MapType{ElemType: types.StringType},
	}
}

func organizationAccountCollectionObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: organizationAccountCollectionAttrTypes()}
}

// organizationAccountOrgName returns the organization name from the provider's
// organization service URL (https://dev.azure.com/<org>).
func organizationAccountOrgName(organizationURL string) (string, error) {
	parsed, err := url.Parse(organizationURL)
	if err != nil {
		return "", fmt.Errorf("invalid organization URL: %w", err)
	}
	name := strings.Trim(strings.SplitN(strings.Trim(parsed.Path, "/"), "/", 2)[0], " ")
	if name == "" {
		return "", fmt.Errorf("invalid organization URL: no organization name in the path")
	}
	return name, nil
}

// organizationAccountRead fetches Organizations/Me for the identity the provider authenticates as.
func organizationAccountRead(ctx context.Context, c *client.AggregatedClient) (*sdk.Organization, error) {
	if c == nil || c.OrganizationAccountClient == nil {
		return nil, fmt.Errorf("provider client not configured")
	}
	name, err := organizationAccountOrgName(c.OrganizationURL)
	if err != nil {
		return nil, err
	}
	org, err := c.OrganizationAccountClient.GetOrganizationMe(ctx, name)
	if err != nil {
		return nil, err
	}
	if org == nil || org.Id == nil || *org.Id == "" {
		return nil, fmt.Errorf("the organization response carries no id")
	}
	return org, nil
}

// organizationAccountString maps an absent string to null.
func organizationAccountString(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

// organizationAccountStringMap flattens a JSON object into map(string). A string
// value is kept as is; any other JSON value is stored as its JSON text.
func organizationAccountStringMap(in map[string]interface{}) (types.Map, diag.Diagnostics) {
	elems := make(map[string]attr.Value, len(in))
	for k, v := range in {
		switch typed := v.(type) {
		case string:
			elems[k] = types.StringValue(typed)
		default:
			raw, err := json.Marshal(typed)
			if err != nil {
				var diags diag.Diagnostics
				diags.AddError("Encoding organization data", fmt.Sprintf("key %q: %v", k, err))
				return types.MapNull(types.StringType), diags
			}
			elems[k] = types.StringValue(string(raw))
		}
	}
	return types.MapValue(types.StringType, elems)
}

// organizationAccountFlatten builds the Terraform state from the API object.
func organizationAccountFlatten(org *sdk.Organization) (organizationAccountModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	collections := []attr.Value{}
	if org.Collections != nil {
		for _, col := range *org.Collections {
			data, d := organizationAccountStringMap(col.Data)
			diags.Append(d...)
			obj, d := types.ObjectValue(organizationAccountCollectionAttrTypes(), map[string]attr.Value{
				"id":   organizationAccountString(col.Id),
				"name": organizationAccountString(col.Name),
				"data": data,
			})
			diags.Append(d...)
			collections = append(collections, obj)
		}
	}
	collectionList, d := types.ListValue(organizationAccountCollectionObjectType(), collections)
	diags.Append(d...)

	properties, d := organizationAccountStringMap(org.Properties)
	diags.Append(d...)

	return organizationAccountModel{
		ID:                 organizationAccountString(org.Id),
		Name:               organizationAccountString(org.Name),
		Type:               organizationAccountString(org.Type),
		Status:             organizationAccountString(org.Status),
		PreferredRegion:    organizationAccountString(org.PreferredRegion),
		PreferredGeography: organizationAccountString(org.PreferredGeography),
		Collections:        collectionList,
		DateCreated:        organizationAccountString(org.DateCreated),
		LastUpdated:        organizationAccountString(org.LastUpdated),
		Properties:         properties,
	}, diags
}
