package serviceendpoint

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

// Names of the three mutually exclusive authentication blocks of a Service Fabric connection, the
// two ways the server certificate is looked up and the authorization schemes the API uses for them.
const (
	seServiceFabricBlockCertificate = "certificate"
	seServiceFabricBlockAAD         = "azure_active_directory"
	seServiceFabricBlockNone        = "none"

	seServiceFabricLookupThumbprint = "Thumbprint"
	seServiceFabricLookupCommonName = "CommonName"

	seServiceFabricSchemeCertificate      = "Certificate"
	seServiceFabricSchemeUsernamePassword = "UsernamePassword"
	seServiceFabricSchemeNone             = "None"
)

// seServiceFabricAuthBlocks lists the authentication blocks in the order they are reported.
var seServiceFabricAuthBlocks = []string{
	seServiceFabricBlockCertificate,
	seServiceFabricBlockAAD,
	seServiceFabricBlockNone,
}

var _ resource.ResourceWithConfigValidators = (*ServiceEndpointServiceFabricResource)(nil)

// ConfigValidators rejects at plan time what the builder would otherwise reject at apply time (no
// authentication block, more than one) and a server certificate lookup that lacks the value it
// needs or carries the one it ignores.
func (r *ServiceEndpointServiceFabricResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{seServiceFabricAuthValidator{}}
}

type seServiceFabricAuthValidator struct{}

func (seServiceFabricAuthValidator) Description(_ context.Context) string {
	return "exactly one of certificate, azure_active_directory and none is set, and the server certificate lookup names the value it needs"
}

func (v seServiceFabricAuthValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (seServiceFabricAuthValidator) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	blocks := make(map[string]types.List, len(seServiceFabricAuthBlocks))
	for _, name := range seServiceFabricAuthBlocks {
		var list types.List
		diags := req.Config.GetAttribute(ctx, path.Root(name), &list)
		resp.Diagnostics.Append(diags...)
		if diags.HasError() {
			return
		}
		blocks[name] = list
	}

	configured := make([]string, 0, len(blocks))
	anyUnknown := false
	for _, name := range seServiceFabricAuthBlocks {
		list := blocks[name]
		switch {
		case list.IsUnknown():
			anyUnknown = true
		case !list.IsNull() && len(list.Elements()) > 0:
			configured = append(configured, name)
		}
	}
	if !anyUnknown && len(configured) != 1 {
		resp.Diagnostics.AddError(
			"Invalid authentication configuration",
			fmt.Sprintf("Exactly one of the %s, %s and %s blocks must be set, got %d: %s.",
				seServiceFabricBlockCertificate, seServiceFabricBlockAAD, seServiceFabricBlockNone,
				len(configured), strings.Join(configured, ", ")),
		)
	}

	for _, name := range []string{seServiceFabricBlockCertificate, seServiceFabricBlockAAD} {
		list := blocks[name]
		if list.IsNull() || list.IsUnknown() {
			continue
		}
		for i, elem := range list.Elements() {
			obj, ok := elem.(types.Object)
			if !ok || obj.IsNull() || obj.IsUnknown() {
				continue
			}
			attrs := obj.Attributes()
			resp.Diagnostics.Append(seServiceFabricValidateLookup(
				path.Root(name).AtListIndex(i),
				seServiceFabricStringAttr(attrs, "server_certificate_lookup"),
				seServiceFabricStringAttr(attrs, "server_certificate_thumbprint"),
				seServiceFabricStringAttr(attrs, "server_certificate_common_name"),
			)...)
		}
	}
}

// seServiceFabricStringAttr reads a string attribute of a block object; anything else reads as null.
func seServiceFabricStringAttr(attrs map[string]attr.Value, name string) types.String {
	if s, ok := attrs[name].(types.String); ok {
		return s
	}
	return types.StringNull()
}

// seServiceFabricValidateLookup checks one block's server certificate lookup: it must name a
// supported method, the value that method needs must be set and the one it ignores must not be.
// Unknown values are skipped: they are checked again once known.
func seServiceFabricValidateLookup(block path.Path, lookup, thumbprint, commonName types.String) diag.Diagnostics {
	var diags diag.Diagnostics
	if lookup.IsNull() || lookup.IsUnknown() {
		return diags
	}
	var needed, ignored types.String
	var neededName, ignoredName string
	switch lookup.ValueString() {
	case seServiceFabricLookupThumbprint:
		needed, neededName = thumbprint, "server_certificate_thumbprint"
		ignored, ignoredName = commonName, "server_certificate_common_name"
	case seServiceFabricLookupCommonName:
		needed, neededName = commonName, "server_certificate_common_name"
		ignored, ignoredName = thumbprint, "server_certificate_thumbprint"
	default:
		diags.AddAttributeError(block.AtName("server_certificate_lookup"),
			"Invalid server certificate lookup",
			fmt.Sprintf("server_certificate_lookup must be %q or %q, got %q.",
				seServiceFabricLookupThumbprint, seServiceFabricLookupCommonName, lookup.ValueString()))
		return diags
	}
	if !needed.IsUnknown() && (needed.IsNull() || needed.ValueString() == "") {
		diags.AddAttributeError(block.AtName(neededName),
			"Missing server certificate value",
			fmt.Sprintf("%s is required when server_certificate_lookup is %q.", neededName, lookup.ValueString()))
	}
	if !ignored.IsNull() && !ignored.IsUnknown() {
		diags.AddAttributeError(block.AtName(ignoredName),
			"Unused server certificate value",
			fmt.Sprintf("%s is not used when server_certificate_lookup is %q; remove it.", ignoredName, lookup.ValueString()))
	}
	return diags
}

// ── Read: reflect the authentication the service holds ───────────────────────

// seServiceFabricAuthParam returns an authorization parameter by name, ignoring case because the
// service does not preserve the case of parameter names.
func seServiceFabricAuthParam(ep *serviceendpoint.ServiceEndpoint, name string) (string, bool) {
	if ep == nil || ep.Authorization == nil || ep.Authorization.Parameters == nil {
		return "", false
	}
	for k, v := range *ep.Authorization.Parameters {
		if strings.EqualFold(k, name) {
			return v, true
		}
	}
	return "", false
}

// seServiceFabricReadString returns the service's value for a non-secret parameter, keeping the
// prior value when the service returns none (a null stays null, never becomes an empty string).
func seServiceFabricReadString(ep *serviceendpoint.ServiceEndpoint, name string, prior types.String) types.String {
	v, ok := seServiceFabricAuthParam(ep, name)
	if !ok || (v == "" && prior.IsNull()) {
		return prior
	}
	return types.StringValue(v)
}

// seServiceFabricApplyReadAuth sets the authentication blocks of state from what the service
// returns. The scheme picks the block; secrets are never returned, so they keep their prior
// values (null after an import). A block present in state is updated in place.
func seServiceFabricApplyReadAuth(state *serviceEndpointServiceFabricModel, ep *serviceendpoint.ServiceEndpoint, scheme string) {
	switch scheme {
	case seServiceFabricSchemeCertificate:
		cert := seServiceFabricCertModel{
			ServerCertificateLookup:     types.StringNull(),
			ServerCertificateThumbprint: types.StringNull(),
			ServerCertificateCommonName: types.StringNull(),
			ClientCertificate:           types.StringNull(),
			ClientCertificatePassword:   types.StringNull(),
		}
		if len(state.Certificate) > 0 {
			cert = state.Certificate[0]
		}
		cert.ServerCertificateLookup = seServiceFabricReadString(ep, "certLookup", cert.ServerCertificateLookup)
		cert.ServerCertificateThumbprint = seServiceFabricReadString(ep, "servercertthumbprint", cert.ServerCertificateThumbprint)
		cert.ServerCertificateCommonName = seServiceFabricReadString(ep, "servercertcommonname", cert.ServerCertificateCommonName)
		state.Certificate = []seServiceFabricCertModel{cert}
		state.AzureActiveDirectory, state.None = nil, nil
	case seServiceFabricSchemeUsernamePassword:
		aad := seServiceFabricAADModel{
			ServerCertificateLookup:     types.StringNull(),
			ServerCertificateThumbprint: types.StringNull(),
			ServerCertificateCommonName: types.StringNull(),
			Username:                    types.StringNull(),
			Password:                    types.StringNull(),
		}
		if len(state.AzureActiveDirectory) > 0 {
			aad = state.AzureActiveDirectory[0]
		}
		aad.ServerCertificateLookup = seServiceFabricReadString(ep, "certLookup", aad.ServerCertificateLookup)
		aad.ServerCertificateThumbprint = seServiceFabricReadString(ep, "servercertthumbprint", aad.ServerCertificateThumbprint)
		aad.ServerCertificateCommonName = seServiceFabricReadString(ep, "servercertcommonname", aad.ServerCertificateCommonName)
		aad.Username = seServiceFabricReadString(ep, "username", aad.Username)
		state.AzureActiveDirectory = []seServiceFabricAADModel{aad}
		state.Certificate, state.None = nil, nil
	case seServiceFabricSchemeNone:
		none := seServiceFabricNoneModel{Unsecured: types.BoolValue(false), ClusterSPN: types.StringNull()}
		if len(state.None) > 0 {
			none = state.None[0]
		}
		if v, ok := seServiceFabricAuthParam(ep, "Unsecured"); ok {
			if unsecured, err := strconv.ParseBool(v); err == nil {
				none.Unsecured = types.BoolValue(unsecured)
			}
		}
		none.ClusterSPN = seServiceFabricReadString(ep, "ClusterSpn", none.ClusterSPN)
		state.None = []seServiceFabricNoneModel{none}
		state.Certificate, state.AzureActiveDirectory = nil, nil
	}
}
