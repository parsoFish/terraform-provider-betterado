package taskagent

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
)

// secureFileIdentityName is the display name of an identity, or "" when the service sent none.
func secureFileIdentityName(ref *webapi.IdentityRef) types.String {
	if ref == nil || ref.DisplayName == nil {
		return types.StringValue("")
	}
	return types.StringValue(*ref.DisplayName)
}

// secureFileTimestamp renders a service timestamp as RFC 3339, or "" when absent.
func secureFileTimestamp(t *time.Time) types.String {
	if t == nil || t.IsZero() {
		return types.StringValue("")
	}
	return types.StringValue(t.UTC().Format(time.RFC3339))
}

// secureFilePropertiesValue turns the service's property map into a Terraform map
// (an absent map is an empty one).
func secureFilePropertiesValue(ctx context.Context, props *map[string]string) (types.Map, diag.Diagnostics) {
	elems := map[string]attr.Value{}
	if props != nil {
		for k, v := range *props {
			elems[k] = types.StringValue(v)
		}
	}
	return types.MapValueFrom(ctx, types.StringType, elems)
}

// secureFilePropertiesFromMap converts a planned property map for the API.
func secureFilePropertiesFromMap(ctx context.Context, m types.Map) (map[string]string, diag.Diagnostics) {
	out := map[string]string{}
	if m.IsNull() || m.IsUnknown() {
		return out, nil
	}
	diags := m.ElementsAs(ctx, &out, false)
	return out, diags
}

// secureFileDescribed copies the server-described fields of a secure file into the
// shared part of the resource and data source models.
type secureFileDescribed struct {
	Name       types.String
	Properties types.Map
	CreatedBy  types.String
	CreatedOn  types.String
	ModifiedBy types.String
	ModifiedOn types.String
}

func secureFileDescribe(ctx context.Context, f *taskagent.SecureFile) (secureFileDescribed, diag.Diagnostics) {
	props, diags := secureFilePropertiesValue(ctx, f.Properties)
	d := secureFileDescribed{
		Name:       types.StringValue(""),
		Properties: props,
		CreatedBy:  secureFileIdentityName(f.CreatedBy),
		ModifiedBy: secureFileIdentityName(f.ModifiedBy),
		CreatedOn:  types.StringValue(""),
		ModifiedOn: types.StringValue(""),
	}
	if f.Name != nil {
		d.Name = types.StringValue(*f.Name)
	}
	if f.CreatedOn != nil {
		d.CreatedOn = secureFileTimestamp(&f.CreatedOn.Time)
	}
	if f.ModifiedOn != nil {
		d.ModifiedOn = secureFileTimestamp(&f.ModifiedOn.Time)
	}
	return d, diags
}
