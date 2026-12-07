package identity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource                     = &identitiesDataSource{}
	_ datasource.DataSourceWithConfigure        = &identitiesDataSource{}
	_ datasource.DataSourceWithConfigValidators = &identitiesDataSource{}
)

// identitiesQueryMembershipValues are the membership expansions the Identity
// batch API accepts (identity.QueryMembershipValues).
var identitiesQueryMembershipValues = []string{
	string(identity.QueryMembershipValues.None),
	string(identity.QueryMembershipValues.Direct),
	string(identity.QueryMembershipValues.Expanded),
	string(identity.QueryMembershipValues.ExpandedUp),
	string(identity.QueryMembershipValues.ExpandedDown),
}

// identitiesDataSource is the framework data source for betterado_identities:
// a generic identity lookup by key (POST _apis/IdentityBatch).
type identitiesDataSource struct {
	client *client.AggregatedClient
}

// NewIdentitiesDataSource returns a new framework data source for betterado_identities.
func NewIdentitiesDataSource() datasource.DataSource {
	return &identitiesDataSource{}
}

type identitiesDataSourceModel struct {
	ID                          types.String `tfsdk:"id"`
	Descriptors                 types.Set    `tfsdk:"descriptors"`
	IdentityIDs                 types.Set    `tfsdk:"identity_ids"`
	SubjectDescriptors          types.Set    `tfsdk:"subject_descriptors"`
	SocialDescriptors           types.Set    `tfsdk:"social_descriptors"`
	PropertyNames               types.Set    `tfsdk:"property_names"`
	QueryMembership             types.String `tfsdk:"query_membership"`
	IncludeRestrictedVisibility types.Bool   `tfsdk:"include_restricted_visibility"`
	Identities                  types.List   `tfsdk:"identities"`
}

type identitiesItemModel struct {
	ID                  types.String `tfsdk:"id"`
	Descriptor          types.String `tfsdk:"descriptor"`
	SubjectDescriptor   types.String `tfsdk:"subject_descriptor"`
	SocialDescriptor    types.String `tfsdk:"social_descriptor"`
	ProviderDisplayName types.String `tfsdk:"provider_display_name"`
	CustomDisplayName   types.String `tfsdk:"custom_display_name"`
	IsActive            types.Bool   `tfsdk:"is_active"`
	IsContainer         types.Bool   `tfsdk:"is_container"`
	MasterID            types.String `tfsdk:"master_id"`
	MetaTypeID          types.Int64  `tfsdk:"meta_type_id"`
	ResourceVersion     types.Int64  `tfsdk:"resource_version"`
	UniqueUserID        types.Int64  `tfsdk:"unique_user_id"`
	MemberIDs           types.Set    `tfsdk:"member_ids"`
	MemberOf            types.Set    `tfsdk:"member_of"`
	Members             types.Set    `tfsdk:"members"`
	Properties          types.Map    `tfsdk:"properties"`
}

func identitiesItemAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"id":                    types.StringType,
		"descriptor":            types.StringType,
		"subject_descriptor":    types.StringType,
		"social_descriptor":     types.StringType,
		"provider_display_name": types.StringType,
		"custom_display_name":   types.StringType,
		"is_active":             types.BoolType,
		"is_container":          types.BoolType,
		"master_id":             types.StringType,
		"meta_type_id":          types.Int64Type,
		"resource_version":      types.Int64Type,
		"unique_user_id":        types.Int64Type,
		"member_ids":            types.SetType{ElemType: types.StringType},
		"member_of":             types.SetType{ElemType: types.StringType},
		"members":               types.SetType{ElemType: types.StringType},
		"properties":            types.MapType{ElemType: types.StringType},
	}
}

func (d *identitiesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_identities"
}

func identitiesKeySetAttribute(description string, elemValidators ...validator.String) schema.SetAttribute {
	a := schema.SetAttribute{
		Optional:    true,
		ElementType: types.StringType,
		Description: description,
	}
	validators := []validator.Set{setvalidator.SizeAtLeast(1)}
	if len(elemValidators) > 0 {
		validators = append(validators, setvalidator.ValueStringsAre(elemValidators...))
	}
	a.Validators = validators
	return a
}

func identitiesComputedStringSet(description string) schema.SetAttribute {
	return schema.SetAttribute{Computed: true, ElementType: types.StringType, Description: description}
}

func (d *identitiesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	nonEmpty := stringvalidator.LengthAtLeast(1)
	resp.Schema = schema.Schema{
		Description: "Looks up Azure DevOps identities by key (descriptor, identity id, subject descriptor or social descriptor) with the Identity batch API. " +
			"At least one of `descriptors`, `identity_ids`, `subject_descriptors` and `social_descriptors` is required.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A stable identifier derived from the lookup request.",
			},
			"descriptors":         identitiesKeySetAttribute("Identity descriptors to look up.", nonEmpty),
			"identity_ids":        identitiesKeySetAttribute("Identity ids (UUIDs) to look up.", identitiesUUIDValidator{}),
			"subject_descriptors": identitiesKeySetAttribute("Subject descriptors (Graph descriptors) to look up.", nonEmpty),
			"social_descriptors":  identitiesKeySetAttribute("Social descriptors to look up.", nonEmpty),
			"property_names": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Names of identity properties to return in each identity's `properties`. Use `*` for all.",
				Validators:  []validator.Set{setvalidator.SizeAtLeast(1), setvalidator.ValueStringsAre(nonEmpty)},
			},
			"query_membership": schema.StringAttribute{
				Optional:    true,
				Description: "How much membership data to return: " + strings.Join(identitiesQueryMembershipValues, ", ") + ". The service default applies when unset.",
				Validators:  []validator.String{stringvalidator.OneOf(identitiesQueryMembershipValues...)},
			},
			"include_restricted_visibility": schema.BoolAttribute{
				Optional:    true,
				Description: "Whether to include identities that are hidden from the caller by restricted visibility. The service default applies when unset.",
			},
			"identities": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The identities found, ordered by id. A key that matches no identity contributes nothing.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                    schema.StringAttribute{Computed: true, Description: "The identity id (VSID)."},
						"descriptor":            schema.StringAttribute{Computed: true, Description: "The identity descriptor."},
						"subject_descriptor":    schema.StringAttribute{Computed: true, Description: "The subject (Graph) descriptor."},
						"social_descriptor":     schema.StringAttribute{Computed: true, Description: "The social descriptor."},
						"provider_display_name": schema.StringAttribute{Computed: true, Description: "The display name from the source identity provider."},
						"custom_display_name":   schema.StringAttribute{Computed: true, Description: "The custom display name, if one is set."},
						"is_active":             schema.BoolAttribute{Computed: true, Description: "True if the identity has a membership in any group of the organization."},
						"is_container":          schema.BoolAttribute{Computed: true, Description: "True if the identity is a group."},
						"master_id":             schema.StringAttribute{Computed: true, Description: "The master id of the identity."},
						"meta_type_id":          schema.Int64Attribute{Computed: true, Description: "The meta type id of the identity."},
						"resource_version":      schema.Int64Attribute{Computed: true, Description: "The resource version of the identity."},
						"unique_user_id":        schema.Int64Attribute{Computed: true, Description: "The unique user id of the identity."},
						"member_ids":            identitiesComputedStringSet("Ids of the members of the identity (groups only)."),
						"member_of":             identitiesComputedStringSet("Descriptors of the groups the identity is a member of; filled by `query_membership`."),
						"members":               identitiesComputedStringSet("Descriptors of the members of the identity (groups only); filled by `query_membership`."),
						"properties": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The requested identity properties (`property_names`), property name to value.",
						},
					},
				},
			},
		},
	}
}

func (d *identitiesDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.AtLeastOneOf(
			path.MatchRoot("descriptors"),
			path.MatchRoot("identity_ids"),
			path.MatchRoot("subject_descriptors"),
			path.MatchRoot("social_descriptors"),
		),
	}
}

func (d *identitiesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *identitiesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_identities data source Read: provider client not configured")
		return
	}

	var model identitiesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	batch, err := expandIdentitiesBatchInfo(ctx, &model)
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}

	found, err := d.client.IdentityClient.ReadIdentityBatch(d.client.Ctx, identity.ReadIdentityBatchArgs{BatchInfo: batch})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("Failed to read identities: %v", err))
		return
	}

	items, diags := flattenIdentitiesItems(ctx, found)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: identitiesItemAttrTypes()}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(identitiesRequestID(batch))
	model.Identities = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// identitiesStringSlice returns the sorted elements of a set, or nil when the
// set is null or unknown, so an unset key is omitted from the request body.
func identitiesStringSlice(ctx context.Context, s types.Set) (*[]string, error) {
	if s.IsNull() || s.IsUnknown() {
		return nil, nil
	}
	var out []string
	if diags := s.ElementsAs(ctx, &out, false); diags.HasError() {
		return nil, fmt.Errorf("reading set: %s", diags.Errors()[0].Detail())
	}
	sort.Strings(out)
	return &out, nil
}

// expandIdentitiesBatchInfo builds the IdentityBatchInfo request body from the
// data source configuration.
func expandIdentitiesBatchInfo(ctx context.Context, m *identitiesDataSourceModel) (*identity.IdentityBatchInfo, error) {
	batch := &identity.IdentityBatchInfo{}
	var err error
	if batch.Descriptors, err = identitiesStringSlice(ctx, m.Descriptors); err != nil {
		return nil, fmt.Errorf("descriptors: %w", err)
	}
	if batch.SubjectDescriptors, err = identitiesStringSlice(ctx, m.SubjectDescriptors); err != nil {
		return nil, fmt.Errorf("subject_descriptors: %w", err)
	}
	if batch.SocialDescriptors, err = identitiesStringSlice(ctx, m.SocialDescriptors); err != nil {
		return nil, fmt.Errorf("social_descriptors: %w", err)
	}
	if batch.PropertyNames, err = identitiesStringSlice(ctx, m.PropertyNames); err != nil {
		return nil, fmt.Errorf("property_names: %w", err)
	}

	rawIDs, err := identitiesStringSlice(ctx, m.IdentityIDs)
	if err != nil {
		return nil, fmt.Errorf("identity_ids: %w", err)
	}
	if rawIDs != nil {
		ids := make([]uuid.UUID, 0, len(*rawIDs))
		for _, raw := range *rawIDs {
			id, parseErr := uuid.Parse(raw)
			if parseErr != nil {
				return nil, fmt.Errorf("identity_ids: %q is not a valid UUID: %w", raw, parseErr)
			}
			ids = append(ids, id)
		}
		batch.IdentityIds = &ids
	}

	if !m.QueryMembership.IsNull() && !m.QueryMembership.IsUnknown() {
		qm := identity.QueryMembership(m.QueryMembership.ValueString())
		batch.QueryMembership = &qm
	}
	if !m.IncludeRestrictedVisibility.IsNull() && !m.IncludeRestrictedVisibility.IsUnknown() {
		v := m.IncludeRestrictedVisibility.ValueBool()
		batch.IncludeRestrictedVisibility = &v
	}
	return batch, nil
}

// identitiesRequestID derives a stable data source id from the request body.
func identitiesRequestID(batch *identity.IdentityBatchInfo) string {
	body, err := json.Marshal(batch)
	if err != nil {
		// IdentityBatchInfo holds only strings, uuids, bools; marshal cannot fail.
		body = []byte(fmt.Sprintf("%v", batch))
	}
	sum := sha256.Sum256(body)
	return "identities-" + hex.EncodeToString(sum[:8])
}

// identitiesUUIDValidator rejects an element that is not a UUID.
type identitiesUUIDValidator struct{}

func (identitiesUUIDValidator) Description(_ context.Context) string { return "value must be a UUID" }

func (v identitiesUUIDValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (identitiesUUIDValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := uuid.Parse(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid UUID",
			fmt.Sprintf("%q is not a valid UUID: %s", req.ConfigValue.ValueString(), err))
	}
}
