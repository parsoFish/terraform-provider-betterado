package identity

import (
	"context"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = &identityScopeIdentitiesDataSource{}
	_ datasource.DataSourceWithConfigure = &identityScopeIdentitiesDataSource{}
)

// identityScopeIdentitiesDataSource is the data source for
// betterado_identity_scope_identities: every identity inside a scope, read from
// GET _apis/identities?scopeId=.
type identityScopeIdentitiesDataSource struct {
	client *client.AggregatedClient
}

// NewIdentityScopeIdentitiesDataSource returns a new data source for betterado_identity_scope_identities.
func NewIdentityScopeIdentitiesDataSource() datasource.DataSource {
	return &identityScopeIdentitiesDataSource{}
}

type identityScopeIdentitiesModel struct {
	ID              types.String `tfsdk:"id"`
	ScopeID         types.String `tfsdk:"scope_id"`
	QueryMembership types.String `tfsdk:"query_membership"`
	Properties      types.String `tfsdk:"properties"`
	Identities      types.Set    `tfsdk:"identities"`
}

// identityScopeIdentityAttrTypes is the object type of one entry of `identities`.
var identityScopeIdentityAttrTypes = map[string]attr.Type{
	"id":                  types.StringType,
	"descriptor":          types.StringType,
	"subject_descriptor":  types.StringType,
	"display_name":        types.StringType,
	"custom_display_name": types.StringType,
	"is_active":           types.BoolType,
	"is_container":        types.BoolType,
	"properties":          types.MapType{ElemType: types.StringType},
}

func (d *identityScopeIdentitiesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_identity_scope_identities"
}

func (d *identityScopeIdentitiesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists every identity (groups, users, service identities) inside an identity scope, such as a project, " +
			"through the Azure DevOps Identity API. betterado_identity_groups lists the groups of a project only.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The scope id.",
			},
			"scope_id": schema.StringAttribute{
				Required:    true,
				Validators:  identityMembershipIDValidators(),
				Description: "The id (a GUID) of the scope to list, for a project the project id.",
			},
			"query_membership": schema.StringAttribute{
				Optional:   true,
				Validators: identityMembershipQueryValidators(),
				Description: "How membership is expanded on each identity: one of `None`, `Direct`, `Expanded`, `ExpandedUp`, `ExpandedDown`. " +
					"The service default applies when unset.",
			},
			"properties": schema.StringAttribute{
				Optional:    true,
				Description: "Comma separated names of the identity properties to return, or `*` for all of them.",
			},
			"identities": schema.SetNestedAttribute{
				Computed:    true,
				Description: "The identities inside the scope.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                  schema.StringAttribute{Computed: true, Description: "The identity id (storage key)."},
						"descriptor":          schema.StringAttribute{Computed: true, Description: "The identity descriptor."},
						"subject_descriptor":  schema.StringAttribute{Computed: true, Description: "The subject (graph) descriptor of the identity."},
						"display_name":        schema.StringAttribute{Computed: true, Description: "The display name given by the source identity provider."},
						"custom_display_name": schema.StringAttribute{Computed: true, Description: "The custom display name, empty when none is set."},
						"is_active":           schema.BoolAttribute{Computed: true, Description: "Whether the identity has a membership in any group of the organization."},
						"is_container":        schema.BoolAttribute{Computed: true, Description: "Whether the identity is a group."},
						"properties": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The identity properties the service returned, by name, as strings.",
						},
					},
				},
			},
		},
	}
}

func (d *identityScopeIdentitiesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *identityScopeIdentitiesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_identity_scope_identities data source Read: provider client not configured")
		return
	}

	var model identityScopeIdentitiesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	scopeID, err := uuid.Parse(model.ScopeID.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("scope_id"), "Invalid scope_id", fmt.Sprintf("scope_id %q is not a GUID: %v", model.ScopeID.ValueString(), err))
		return
	}
	args := identity.ReadIdentitiesByScopeArgs{
		ScopeId:         &scopeID,
		QueryMembership: identityMembershipQuery(model.QueryMembership),
	}
	if !model.Properties.IsNull() && !model.Properties.IsUnknown() {
		properties := model.Properties.ValueString()
		args.Properties = &properties
	}

	identities, err := d.client.IdentityClient.ReadIdentitiesByScope(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Read error", identityMembershipError("reading the identities of scope "+scopeID.String(), err))
		return
	}

	set, diags := identityScopeIdentitiesFlatten(ctx, identities)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(scopeID.String())
	model.Identities = set
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// identityScopeIdentitiesFlatten converts the identities of a scope to the
// `identities` set, ordered by id so the result does not depend on the order
// the service answered in.
func identityScopeIdentitiesFlatten(ctx context.Context, identities *[]identity.Identity) (types.Set, diag.Diagnostics) {
	objType := types.ObjectType{AttrTypes: identityScopeIdentityAttrTypes}
	var diags diag.Diagnostics
	if identities == nil {
		return types.SetValueMust(objType, []attr.Value{}), diags
	}
	sorted := make([]identity.Identity, len(*identities))
	copy(sorted, *identities)
	sort.SliceStable(sorted, func(i, j int) bool {
		return identityScopeIdentitiesIDString(sorted[i].Id) < identityScopeIdentitiesIDString(sorted[j].Id)
	})

	elems := make([]attr.Value, 0, len(sorted))
	for _, item := range sorted {
		props, propDiags := types.MapValueFrom(ctx, types.StringType, identityScopeIdentitiesProperties(item.Properties))
		diags.Append(propDiags...)
		obj, objDiags := types.ObjectValue(identityScopeIdentityAttrTypes, map[string]attr.Value{
			"id":                  types.StringValue(identityScopeIdentitiesIDString(item.Id)),
			"descriptor":          identityPtrStringValue(item.Descriptor),
			"subject_descriptor":  identityPtrStringValue(item.SubjectDescriptor),
			"display_name":        identityPtrStringValue(item.ProviderDisplayName),
			"custom_display_name": identityPtrStringValue(item.CustomDisplayName),
			"is_active":           identityPtrBoolValue(item.IsActive),
			"is_container":        identityPtrBoolValue(item.IsContainer),
			"properties":          props,
		})
		diags.Append(objDiags...)
		elems = append(elems, obj)
	}
	if diags.HasError() {
		return types.SetNull(objType), diags
	}
	set, setDiags := types.SetValue(objType, elems)
	diags.Append(setDiags...)
	return set, diags
}

func identityScopeIdentitiesIDString(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

func identityPtrStringValue(s *string) types.String {
	if s == nil {
		return types.StringValue("")
	}
	return types.StringValue(*s)
}

func identityPtrBoolValue(b *bool) types.Bool {
	if b == nil {
		return types.BoolValue(false)
	}
	return types.BoolValue(*b)
}

// identityScopeIdentitiesProperties flattens the identity property bag, whose
// entries are {"$type": ..., "$value": ...} objects, to name -> value strings.
// An entry that is not in that shape is skipped.
func identityScopeIdentitiesProperties(raw interface{}) map[string]string {
	out := map[string]string{}
	bag, ok := raw.(map[string]interface{})
	if !ok {
		return out
	}
	for name, entry := range bag {
		wrapped, ok := entry.(map[string]interface{})
		if !ok {
			continue
		}
		value, ok := wrapped["$value"]
		if !ok || value == nil {
			continue
		}
		if s, isString := value.(string); isString {
			out[name] = s
			continue
		}
		out[name] = fmt.Sprint(value)
	}
	return out
}
