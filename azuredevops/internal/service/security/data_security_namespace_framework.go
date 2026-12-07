package security

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource                     = &securityNamespaceDataSource{}
	_ datasource.DataSourceWithConfigValidators = &securityNamespaceDataSource{}
)

// securityNamespaceDataSource is the terraform-plugin-framework data source for
// betterado_security_namespace.
type securityNamespaceDataSource struct {
	client *client.AggregatedClient
}

// NewSecurityNamespaceDataSource returns a new framework data source for
// betterado_security_namespace.
func NewSecurityNamespaceDataSource() datasource.DataSource {
	return &securityNamespaceDataSource{}
}

// ── Model ─────────────────────────────────────────────────────────────────────

type securityNamespaceModel struct {
	ID                 types.String `tfsdk:"id"`
	Name               types.String `tfsdk:"name"`
	DisplayName        types.String `tfsdk:"display_name"`
	DataspaceCategory  types.String `tfsdk:"dataspace_category"`
	ElementLength      types.Int64  `tfsdk:"element_length"`
	ExtensionType      types.String `tfsdk:"extension_type"`
	IsRemotable        types.Bool   `tfsdk:"is_remotable"`
	ReadPermission     types.Int64  `tfsdk:"read_permission"`
	SeparatorValue     types.String `tfsdk:"separator_value"`
	StructureValue     types.Int64  `tfsdk:"structure_value"`
	SystemBitMask      types.Int64  `tfsdk:"system_bit_mask"`
	UseTokenTranslator types.Bool   `tfsdk:"use_token_translator"`
	WritePermission    types.Int64  `tfsdk:"write_permission"`
	Actions            types.List   `tfsdk:"actions"`
}

// securityNamespaceActionAttrTypes is the element type of the singular data
// source's actions list. It is the plural data source's actionAttrTypes plus
// the namespace the action belongs to.
var securityNamespaceActionAttrTypes = map[string]attr.Type{
	"name":         types.StringType,
	"display_name": types.StringType,
	"bit":          types.Int64Type,
	"namespace_id": types.StringType,
}

var actionAttrTypes = map[string]attr.Type{
	"name":         types.StringType,
	"display_name": types.StringType,
	"bit":          types.Int64Type,
}

// ── Metadata / Schema ─────────────────────────────────────────────────────────

func (d *securityNamespaceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_security_namespace"
}

func (d *securityNamespaceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads an Azure DevOps security namespace by name or ID.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the security namespace.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the security namespace.",
			},
			"display_name": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the security namespace.",
			},
			"dataspace_category": schema.StringAttribute{
				Computed:    true,
				Description: "The dataspace category that describes where the security information of this namespace is stored.",
			},
			"element_length": schema.Int64Attribute{
				Computed:    true,
				Description: "The length security tokens of this namespace are split on to determine their elements, or -1 when they are not split.",
			},
			"extension_type": schema.StringAttribute{
				Computed:    true,
				Description: "The type of the extension loaded from the plugins directory to extend this namespace.",
			},
			"is_remotable": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the namespace is remotable, allowing another service to proxy it.",
			},
			"read_permission": schema.Int64Attribute{
				Computed:    true,
				Description: "The permission bits a user needs in order to read security data of this namespace.",
			},
			"separator_value": schema.StringAttribute{
				Computed:    true,
				Description: "The character security tokens of this namespace are split on to determine their elements.",
			},
			"structure_value": schema.Int64Attribute{
				Computed:    true,
				Description: "Information about the structure of the security namespace, as the service reports it.",
			},
			"system_bit_mask": schema.Int64Attribute{
				Computed:    true,
				Description: "The permission bits reserved by the system store.",
			},
			"use_token_translator": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the security service expects a token translator plugin for this namespace.",
			},
			"write_permission": schema.Int64Attribute{
				Computed:    true,
				Description: "The permission bits a user needs in order to modify security data of this namespace.",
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
							Description: "The ID of the namespace this action belongs to.",
						},
					},
				},
			},
		},
	}
}

// ConfigValidators requires exactly one lookup key: a namespace is selected by
// its id or by its name, never both and never neither.
func (d *securityNamespaceDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (d *securityNamespaceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *securityNamespaceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_security_namespace data source Read: provider client not configured")
		return
	}

	var model securityNamespaceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := model.Name.ValueString()
	namespaceID := model.ID.ValueString()

	if name == "" && namespaceID == "" {
		resp.Diagnostics.AddError("Configuration error", "either 'name' or 'id' must be specified")
		return
	}

	// Fetch all namespaces.
	allNamespaces, err := d.client.SecurityClient.QuerySecurityNamespaces(d.client.Ctx, security.QuerySecurityNamespacesArgs{})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("querying security namespaces: %v", err))
		return
	}

	if allNamespaces == nil || len(*allNamespaces) == 0 {
		resp.Diagnostics.AddError("Read error", "no security namespaces found")
		return
	}

	found, err := findSecurityNamespace(*allNamespaces, name, namespaceID)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}

	actionsList, diags := flattenSecurityNamespaceActions(found.Actions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := flattenSecurityNamespace(found)
	state.Actions = actionsList
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// findSecurityNamespace selects the namespace that matches every lookup key that
// is set. A name shared by more than one namespace is an error that lists the
// candidate ids, because picking one of them silently would make the result
// depend on the order the service happens to return.
func findSecurityNamespace(all []security.SecurityNamespaceDescription, name, namespaceID string) (*security.SecurityNamespaceDescription, error) {
	var matches []*security.SecurityNamespaceDescription
	for i := range all {
		ns := &all[i]
		if name != "" && (ns.Name == nil || !strings.EqualFold(*ns.Name, name)) {
			continue
		}
		if namespaceID != "" && (ns.NamespaceId == nil || !strings.EqualFold(ns.NamespaceId.String(), namespaceID)) {
			continue
		}
		matches = append(matches, ns)
	}

	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("security namespace not found with name=%q or id=%q", name, namespaceID)
	case 1:
		return matches[0], nil
	}
	ids := make([]string, 0, len(matches))
	for _, m := range matches {
		if m.NamespaceId != nil {
			ids = append(ids, m.NamespaceId.String())
		}
	}
	return nil, fmt.Errorf("%d security namespaces are named %q (ids: %s); look the namespace up by id instead", len(matches), name, strings.Join(ids, ", "))
}

// flattenSecurityNamespace maps a namespace description to the data source
// model, leaving the actions list for flattenSecurityNamespaceActions. A field
// the service omits is null, not a zero value.
func flattenSecurityNamespace(ns *security.SecurityNamespaceDescription) securityNamespaceModel {
	m := securityNamespaceModel{
		ID:                 types.StringNull(),
		Name:               types.StringPointerValue(ns.Name),
		DisplayName:        types.StringPointerValue(ns.DisplayName),
		DataspaceCategory:  types.StringPointerValue(ns.DataspaceCategory),
		ElementLength:      securityNamespaceInt64(ns.ElementLength),
		ExtensionType:      types.StringPointerValue(ns.ExtensionType),
		IsRemotable:        types.BoolPointerValue(ns.IsRemotable),
		ReadPermission:     securityNamespaceInt64(ns.ReadPermission),
		SeparatorValue:     types.StringPointerValue(ns.SeparatorValue),
		StructureValue:     securityNamespaceInt64(ns.StructureValue),
		SystemBitMask:      securityNamespaceInt64(ns.SystemBitMask),
		UseTokenTranslator: types.BoolPointerValue(ns.UseTokenTranslator),
		WritePermission:    securityNamespaceInt64(ns.WritePermission),
	}
	if ns.NamespaceId != nil {
		m.ID = types.StringValue(ns.NamespaceId.String())
	}
	return m
}

func securityNamespaceInt64(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

func flattenSecurityNamespaceActions(actions *[]security.ActionDefinition) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: securityNamespaceActionAttrTypes}
	values := []attr.Value{}
	if actions != nil {
		for _, action := range *actions {
			namespaceID := types.StringNull()
			if action.NamespaceId != nil {
				namespaceID = types.StringValue(action.NamespaceId.String())
			}
			obj, diags := types.ObjectValue(securityNamespaceActionAttrTypes, map[string]attr.Value{
				"name":         types.StringValue(securityNamespaceString(action.Name)),
				"display_name": types.StringValue(securityNamespaceString(action.DisplayName)),
				"bit":          securityNamespaceInt64(action.Bit),
				"namespace_id": namespaceID,
			})
			if diags.HasError() {
				return types.ListNull(elemType), diags
			}
			values = append(values, obj)
		}
	}
	return types.ListValue(elemType, values)
}

func securityNamespaceString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
