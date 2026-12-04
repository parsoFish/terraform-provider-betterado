package security

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var _ datasource.DataSource = &securityNamespacesDataSource{}

// securityNamespacesDataSource is the terraform-plugin-framework data source for
// betterado_security_namespaces.
type securityNamespacesDataSource struct {
	client *client.AggregatedClient
}

// NewSecurityNamespacesDataSource returns a new framework data source for
// betterado_security_namespaces.
func NewSecurityNamespacesDataSource() datasource.DataSource {
	return &securityNamespacesDataSource{}
}

// ── Model ─────────────────────────────────────────────────────────────────────

type securityNamespacesModel struct {
	LocalOnly  types.Bool `tfsdk:"local_only"`
	Namespaces types.List `tfsdk:"namespaces"`
}

// securityNamespacesActionAttrTypes is the plural data source's action object. It
// extends the singular data source's actionAttrTypes with the owning namespace id.
var securityNamespacesActionAttrTypes = map[string]attr.Type{
	"name":         types.StringType,
	"display_name": types.StringType,
	"bit":          types.Int64Type,
	"namespace_id": types.StringType,
}

var namespaceAttrTypes = map[string]attr.Type{
	"id":                   types.StringType,
	"name":                 types.StringType,
	"display_name":         types.StringType,
	"dataspace_category":   types.StringType,
	"element_length":       types.Int64Type,
	"extension_type":       types.StringType,
	"is_remotable":         types.BoolType,
	"read_permission":      types.Int64Type,
	"separator_value":      types.StringType,
	"structure_value":      types.Int64Type,
	"system_bit_mask":      types.Int64Type,
	"use_token_translator": types.BoolType,
	"write_permission":     types.Int64Type,
	"actions": types.ListType{
		ElemType: types.ObjectType{AttrTypes: securityNamespacesActionAttrTypes},
	},
}

// ── Metadata / Schema ─────────────────────────────────────────────────────────

func (d *securityNamespacesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_security_namespaces"
}

func (d *securityNamespacesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads all Azure DevOps security namespaces.",
		Attributes: map[string]schema.Attribute{
			"local_only": schema.BoolAttribute{
				Optional:    true,
				Description: "If true, only the namespaces local to the organization are returned (the service's `localOnly` query filter). Defaults to false: all namespaces.",
			},
			"namespaces": schema.ListNestedAttribute{
				Computed:    true,
				Description: "List of all security namespaces.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the security namespace.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the security namespace.",
						},
						"display_name": schema.StringAttribute{
							Computed:    true,
							Description: "The display name of the security namespace.",
						},
						"dataspace_category": schema.StringAttribute{
							Computed:    true,
							Description: "The dataspace category describing where the security information of this namespace is stored.",
						},
						"element_length": schema.Int64Attribute{
							Computed:    true,
							Description: "The length the namespace's security tokens are split on to determine their elements, or -1 when they are not split by length.",
						},
						"extension_type": schema.StringAttribute{
							Computed:    true,
							Description: "The type of the extension loaded to extend this security namespace.",
						},
						"is_remotable": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the namespace is remotable, allowing another service to proxy it.",
						},
						"read_permission": schema.Int64Attribute{
							Computed:    true,
							Description: "The permission bits a user needs to read security data in this namespace.",
						},
						"separator_value": schema.StringAttribute{
							Computed:    true,
							Description: "The character the namespace's security tokens are split on to determine their elements.",
						},
						"structure_value": schema.Int64Attribute{
							Computed:    true,
							Description: "Information about the structure of the security namespace.",
						},
						"system_bit_mask": schema.Int64Attribute{
							Computed:    true,
							Description: "The permission bits reserved by the system store.",
						},
						"use_token_translator": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the security service expects a token translator plugin to exist for this namespace.",
						},
						"write_permission": schema.Int64Attribute{
							Computed:    true,
							Description: "The permission bits a user needs to modify security data in this namespace.",
						},
						"actions": schema.ListNestedAttribute{
							Computed:    true,
							Description: "Available actions (permissions) in this namespace.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"name": schema.StringAttribute{
										Computed:    true,
										Description: "The name of the action/permission.",
									},
									"display_name": schema.StringAttribute{
										Computed:    true,
										Description: "The display name of the action/permission.",
									},
									"bit": schema.Int64Attribute{
										Computed:    true,
										Description: "The bit value for this permission.",
									},
									"namespace_id": schema.StringAttribute{
										Computed:    true,
										Description: "The ID of the namespace the action belongs to, as reported by the service (the all-zero GUID when the service does not fill it in).",
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (d *securityNamespacesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

// ── Read ──────────────────────────────────────────────────────────────────────

func (d *securityNamespacesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_security_namespaces data source Read: provider client not configured")
		return
	}

	var model securityNamespacesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := security.QuerySecurityNamespacesArgs{}
	if !model.LocalOnly.IsNull() && !model.LocalOnly.IsUnknown() {
		args.LocalOnly = model.LocalOnly.ValueBoolPointer()
	}
	allNamespaces, err := d.client.SecurityClient.QuerySecurityNamespaces(d.client.Ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("querying security namespaces: %v", err))
		return
	}

	if allNamespaces == nil || len(*allNamespaces) == 0 {
		resp.Diagnostics.AddError("Read error", "no security namespaces found")
		return
	}

	nsList, diags := flattenSecurityNamespacesList(*allNamespaces)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.Namespaces = nsList

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// ── Flatten ───────────────────────────────────────────────────────────────────

// securityNamespacesIntPtr converts an optional API integer to a state value (null when absent).
func securityNamespacesIntPtr(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// flattenSecurityNamespacesList maps the namespace descriptions returned by the
// service to the data source's `namespaces` list. Optional metadata the service
// omits is null, never a made-up zero value.
func flattenSecurityNamespacesList(namespaces []security.SecurityNamespaceDescription) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	nsElemType := types.ObjectType{AttrTypes: namespaceAttrTypes}
	actionElemType := types.ObjectType{AttrTypes: securityNamespacesActionAttrTypes}

	nsValues := make([]attr.Value, 0, len(namespaces))
	for _, ns := range namespaces {
		nsID := ""
		if ns.NamespaceId != nil {
			nsID = ns.NamespaceId.String()
		}

		actionValues := make([]attr.Value, 0)
		if ns.Actions != nil {
			for _, action := range *ns.Actions {
				actionNamespaceID := types.StringNull()
				if action.NamespaceId != nil {
					actionNamespaceID = types.StringValue(action.NamespaceId.String())
				}
				actionObj, d := types.ObjectValue(securityNamespacesActionAttrTypes, map[string]attr.Value{
					"name":         types.StringPointerValue(action.Name),
					"display_name": types.StringPointerValue(action.DisplayName),
					"bit":          securityNamespacesIntPtr(action.Bit),
					"namespace_id": actionNamespaceID,
				})
				diags.Append(d...)
				if diags.HasError() {
					return types.ListNull(nsElemType), diags
				}
				actionValues = append(actionValues, actionObj)
			}
		}
		actionsList, d := types.ListValue(actionElemType, actionValues)
		diags.Append(d...)
		if diags.HasError() {
			return types.ListNull(nsElemType), diags
		}

		nsObj, d := types.ObjectValue(namespaceAttrTypes, map[string]attr.Value{
			"id":                   types.StringValue(nsID),
			"name":                 types.StringPointerValue(ns.Name),
			"display_name":         types.StringPointerValue(ns.DisplayName),
			"dataspace_category":   types.StringPointerValue(ns.DataspaceCategory),
			"element_length":       securityNamespacesIntPtr(ns.ElementLength),
			"extension_type":       types.StringPointerValue(ns.ExtensionType),
			"is_remotable":         types.BoolPointerValue(ns.IsRemotable),
			"read_permission":      securityNamespacesIntPtr(ns.ReadPermission),
			"separator_value":      types.StringPointerValue(ns.SeparatorValue),
			"structure_value":      securityNamespacesIntPtr(ns.StructureValue),
			"system_bit_mask":      securityNamespacesIntPtr(ns.SystemBitMask),
			"use_token_translator": types.BoolPointerValue(ns.UseTokenTranslator),
			"write_permission":     securityNamespacesIntPtr(ns.WritePermission),
			"actions":              actionsList,
		})
		diags.Append(d...)
		if diags.HasError() {
			return types.ListNull(nsElemType), diags
		}
		nsValues = append(nsValues, nsObj)
	}

	return types.ListValue(nsElemType, nsValues)
}
