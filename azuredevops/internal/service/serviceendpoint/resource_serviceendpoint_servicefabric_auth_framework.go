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

// seServiceFabricApplyReadAuth fills the block of the scheme the service reports from its parameters, and
// empties the other two. A value the service never returns (the certificate, the passwords) is kept from
// state.
func seServiceFabricApplyReadAuth(state endpointValues, ep *serviceendpoint.ServiceEndpoint, scheme string) endpointValues {
	blockTypes := serviceEndpointServiceFabricSpec().resourceAttrTypes()
	block := func(name string, fill func(prior endpointValues) map[string]attr.Value) attr.Value {
		elem := blockTypes[name].(types.ListType).ElemType.(types.ObjectType)
		prior, _ := state.first(name)
		return types.ListValueMust(elem, []attr.Value{types.ObjectValueMust(elem.AttrTypes, fill(prior))})
	}
	empty := func(name string) attr.Value { return types.ListNull(blockTypes[name].(types.ListType).ElemType) }
	lookup := func(prior endpointValues) map[string]attr.Value {
		return map[string]attr.Value{
			"server_certificate_lookup":      seServiceFabricReadString(ep, "certLookup", prior.str("server_certificate_lookup")),
			"server_certificate_thumbprint":  seServiceFabricReadString(ep, "servercertthumbprint", prior.str("server_certificate_thumbprint")),
			"server_certificate_common_name": seServiceFabricReadString(ep, "servercertcommonname", prior.str("server_certificate_common_name")),
		}
	}
	switch scheme {
	case seServiceFabricSchemeCertificate:
		return state.
			with(seServiceFabricBlockCertificate, block(seServiceFabricBlockCertificate, func(prior endpointValues) map[string]attr.Value {
				v := lookup(prior)
				v["client_certificate"] = prior.str("client_certificate")
				v["client_certificate_password"] = prior.str("client_certificate_password")
				return v
			})).
			with(seServiceFabricBlockAAD, empty(seServiceFabricBlockAAD)).
			with(seServiceFabricBlockNone, empty(seServiceFabricBlockNone))
	case seServiceFabricSchemeUsernamePassword:
		return state.
			with(seServiceFabricBlockAAD, block(seServiceFabricBlockAAD, func(prior endpointValues) map[string]attr.Value {
				v := lookup(prior)
				v["username"] = seServiceFabricReadString(ep, "username", prior.str("username"))
				v["password"] = prior.str("password")
				return v
			})).
			with(seServiceFabricBlockCertificate, empty(seServiceFabricBlockCertificate)).
			with(seServiceFabricBlockNone, empty(seServiceFabricBlockNone))
	case seServiceFabricSchemeNone:
		return state.
			with(seServiceFabricBlockNone, block(seServiceFabricBlockNone, func(prior endpointValues) map[string]attr.Value {
				unsecured := types.BoolValue(false)
				if _, ok := state.first(seServiceFabricBlockNone); ok {
					unsecured = prior.boolean("unsecured")
				}
				if v, ok := seServiceFabricAuthParam(ep, "Unsecured"); ok {
					if parsed, err := strconv.ParseBool(v); err == nil {
						unsecured = types.BoolValue(parsed)
					}
				}
				return map[string]attr.Value{
					"unsecured":   unsecured,
					"cluster_spn": seServiceFabricReadString(ep, "ClusterSpn", prior.str("cluster_spn")),
				}
			})).
			with(seServiceFabricBlockCertificate, empty(seServiceFabricBlockCertificate)).
			with(seServiceFabricBlockAAD, empty(seServiceFabricBlockAAD))
	}
	return state
}
