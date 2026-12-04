package serviceendpoint

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// azureCRCombinationError describes one invalid combination of attributes.
type azureCRCombinationError struct {
	path    path.Path
	summary string
	detail  string
}

// azureCRCredentialsConfig is what ValidateConfig needs to know about the
// credentials block; known is false while the block is not yet known.
type azureCRCredentialsConfig struct {
	present bool
	known   bool
	key     types.String
	cert    types.String
}

// azureCRValidateCombination returns the invalid combinations of the scheme,
// the credentials block and the automatic-creation inputs. Unknown values are
// not judged: they are known again at apply time.
func azureCRValidateCombination(scheme types.String, creds azureCRCredentialsConfig, automaticInputs map[string]types.String) []azureCRCombinationError {
	var errs []azureCRCombinationError
	if scheme.IsUnknown() {
		return nil
	}
	schemeValue := string(ServicePrincipal)
	if !scheme.IsNull() {
		schemeValue = scheme.ValueString()
	}

	if creds.present && schemeValue == string(ManagedServiceIdentity) {
		errs = append(errs, azureCRCombinationError{
			path:    path.Root("credentials"),
			summary: "credentials is not allowed with ManagedServiceIdentity",
			detail:  "A ManagedServiceIdentity connection carries no service principal credentials. Remove the credentials block.",
		})
	}
	if creds.present && creds.known {
		hasKey := !creds.key.IsUnknown() && !creds.key.IsNull() && creds.key.ValueString() != ""
		hasCert := !creds.cert.IsUnknown() && !creds.cert.IsNull() && creds.cert.ValueString() != ""
		if hasKey && hasCert {
			errs = append(errs, azureCRCombinationError{
				path:    path.Root("credentials"),
				summary: "serviceprincipalkey and serviceprincipalcertificate are mutually exclusive",
				detail:  "Set either the service principal key or the service principal certificate, not both.",
			})
		}
		if schemeValue == string(WorkloadIdentityFederation) && (hasKey || hasCert) {
			errs = append(errs, azureCRCombinationError{
				path:    path.Root("credentials"),
				summary: "a WorkloadIdentityFederation connection takes no secret",
				detail:  "Only serviceprincipalid is used with the WorkloadIdentityFederation scheme. Remove the key or certificate.",
			})
		}
	}

	if creds.present || schemeValue == string(ManagedServiceIdentity) {
		reason := "a credentials block (manual creation)"
		if !creds.present {
			reason = "the ManagedServiceIdentity scheme"
		}
		names := make([]string, 0, len(automaticInputs))
		for name := range automaticInputs {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			value := automaticInputs[name]
			if value.IsUnknown() || value.IsNull() || value.ValueString() == "" {
				continue
			}
			errs = append(errs, azureCRCombinationError{
				path:    path.Root(name),
				summary: fmt.Sprintf("%s is only used when the service principal is created automatically", name),
				detail:  fmt.Sprintf("%s is not sent with %s. Remove it.", name, reason),
			})
		}
	}
	return errs
}

// ValidateConfig rejects combinations the service cannot honour, at plan time.
func (r *ServiceEndpointAzureCRResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var scheme, role, accessToken, method types.String
	var credentials types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("service_endpoint_authentication_scheme"), &scheme)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("role"), &role)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("access_token"), &accessToken)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("access_token_fetching_method"), &method)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("credentials"), &credentials)...)
	if resp.Diagnostics.HasError() {
		return
	}

	creds := azureCRCredentialsConfig{present: !credentials.IsNull() && len(credentials.Elements()) > 0}
	if credentials.IsUnknown() {
		creds.present = false
	}
	if creds.present {
		var elements []serviceEndpointAzureCRCredentialsModel
		if diags := credentials.ElementsAs(ctx, &elements, false); !diags.HasError() && len(elements) > 0 {
			creds.known = true
			creds.key = elements[0].ServicePrincipalKey
			creds.cert = elements[0].ServicePrincipalCertificate
		}
	}

	for _, e := range azureCRValidateCombination(scheme, creds, map[string]types.String{
		"role":                         role,
		"access_token":                 accessToken,
		"access_token_fetching_method": method,
	}) {
		resp.Diagnostics.AddAttributeError(e.path, e.summary, e.detail)
	}
}
