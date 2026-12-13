package identity

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/boolvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource                     = &identityDataSource{}
	_ datasource.DataSourceWithConfigure        = &identityDataSource{}
	_ datasource.DataSourceWithConfigValidators = &identityDataSource{}
)

// identityDataSource is the terraform-plugin-framework data source for
// betterado_identity: one identity record read by its key.
type identityDataSource struct {
	client *client.AggregatedClient
}

// NewIdentityDataSource returns a new framework data source for betterado_identity.
func NewIdentityDataSource() datasource.DataSource {
	return &identityDataSource{}
}

// identityDataSourceModel is the tfsdk model for the data source.
type identityDataSourceModel struct {
	ID                  types.String `tfsdk:"id"`
	Descriptor          types.String `tfsdk:"descriptor"`
	SubjectDescriptor   types.String `tfsdk:"subject_descriptor"`
	SocialDescriptor    types.String `tfsdk:"social_descriptor"`
	IsMasterID          types.Bool   `tfsdk:"is_master_id"`
	QueryMembership     types.String `tfsdk:"query_membership"`
	PropertiesFilter    types.String `tfsdk:"properties_filter"`
	ProviderDisplayName types.String `tfsdk:"provider_display_name"`
	CustomDisplayName   types.String `tfsdk:"custom_display_name"`
	IsActive            types.Bool   `tfsdk:"is_active"`
	IsContainer         types.Bool   `tfsdk:"is_container"`
	MasterID            types.String `tfsdk:"master_id"`
	MemberIDs           types.List   `tfsdk:"member_ids"`
	MemberOf            types.List   `tfsdk:"member_of"`
	Members             types.List   `tfsdk:"members"`
	MetaTypeID          types.Int64  `tfsdk:"meta_type_id"`
	Properties          types.Map    `tfsdk:"properties"`
	ResourceVersion     types.Int64  `tfsdk:"resource_version"`
	UniqueUserID        types.Int64  `tfsdk:"unique_user_id"`
}

func (d *identityDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_identity"
}

func (d *identityDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computed := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Reads one Azure DevOps identity record by its identity id, descriptor, subject descriptor or social descriptor. Exactly one key is given.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The identity id (storage key). Set it to look the identity up by id; otherwise it is the id of the identity found.",
				Validators:  []validator.String{validate.UUIDString()},
			},
			"descriptor": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The legacy identity descriptor. Set it to look the identity up by descriptor; otherwise it is the descriptor of the identity found.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"subject_descriptor": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The Graph subject descriptor. Set it to look the identity up by subject descriptor; otherwise it is the subject descriptor of the identity found.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"social_descriptor": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The social descriptor. Set it to look the identity up by social descriptor; otherwise it is the social descriptor of the identity found.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"is_master_id": schema.BoolAttribute{
				Optional: true,
				Description: "Only with `id`. When set, the identity is resolved through the legacy descriptor-by-id lookup, and `true` " +
					"says `id` is the identity's master id. Needs the permission to make requests on behalf of others.",
				Validators: []validator.Bool{boolvalidator.AlsoRequires(path.MatchRoot("id"))},
			},
			"query_membership": schema.StringAttribute{
				Optional:    true,
				Description: "How much membership to return in `members`, `member_ids` and `member_of`. One of `None`, `Direct`, `Expanded`, `ExpandedUp`, `ExpandedDown`.",
				Validators:  []validator.String{stringvalidator.OneOf(identityRecordQueryMembershipValues...)},
			},
			"properties_filter": schema.StringAttribute{
				Optional:    true,
				Description: "Comma-separated names of the properties to return in `properties`, or `*` for all of them.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"provider_display_name": computed("The display name given by the source identity provider."),
			"custom_display_name":   computed("The custom display name set on the identity, if any."),
			"master_id":             computed("The master id of the identity."),
			"is_active":             schema.BoolAttribute{Computed: true, Description: "True if the identity has a membership in any Azure DevOps group in the organisation."},
			"is_container":          schema.BoolAttribute{Computed: true, Description: "True if the identity is a group."},
			"member_ids":            schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The ids of the members of the identity (groups only), as far as `query_membership` asks."},
			"member_of":             schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The descriptors of the groups the identity is a member of, as far as `query_membership` asks."},
			"members":               schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The descriptors of the members of the identity (groups only), as far as `query_membership` asks."},
			"meta_type_id":          schema.Int64Attribute{Computed: true, Description: "The meta type id of the identity."},
			"properties":            schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The identity's properties, name to value. Non-string values are rendered as JSON."},
			"resource_version":      schema.Int64Attribute{Computed: true, Description: "The resource version of the identity."},
			"unique_user_id":        schema.Int64Attribute{Computed: true, Description: "The unique user id of the identity."},
		},
	}
}

func (d *identityDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("id"),
			path.MatchRoot("descriptor"),
			path.MatchRoot("subject_descriptor"),
			path.MatchRoot("social_descriptor"),
		),
	}
}

func (d *identityDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *identityDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_identity data source Read: provider client not configured")
		return
	}

	var model identityDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The service serves identities (and their memberships) from replicas that catch up one at
	// a time, so a read straight after a write can miss it: read until two reads in a row agree.
	// A wait that runs out is not an error: the last read is what the service serves.
	rec, err := retry.UntilAgree(ctx, retry.Options{What: "the identity to read the same twice", Timeout: 30 * time.Second},
		func(context.Context) (*identity.Identity, error) { return d.lookup(ctx, model) },
		func(a, b *identity.Identity) bool { return reflect.DeepEqual(a, b) })
	if retry.IsTimeout(err) && !retry.ContextEnded(err) {
		err = nil
	}
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("Reading identity: %v", err))
		return
	}

	resp.Diagnostics.Append(identityDataSourceFlatten(ctx, rec, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// lookup reads the identity the configuration names.
func (d *identityDataSource) lookup(ctx context.Context, model identityDataSourceModel) (*identity.Identity, error) {
	var membership *identity.QueryMembership
	if !model.QueryMembership.IsNull() {
		q := identity.QueryMembership(model.QueryMembership.ValueString())
		membership = &q
	}
	var properties *string
	if !model.PropertiesFilter.IsNull() {
		p := model.PropertiesFilter.ValueString()
		properties = &p
	}

	switch {
	case !model.ID.IsNull() && !model.IsMasterID.IsNull():
		return d.lookupViaDescriptor(ctx, model, membership, properties)
	case !model.ID.IsNull():
		id := model.ID.ValueString()
		rec, err := d.client.IdentityClient.ReadIdentity(ctx, identity.ReadIdentityArgs{
			IdentityId:      &id,
			QueryMembership: membership,
			Properties:      properties,
		})
		if err != nil {
			return nil, err
		}
		if !identityRecordPresent(rec) {
			return nil, fmt.Errorf(identityRecordNotFoundFmt, "id "+id)
		}
		return rec, nil
	case !model.Descriptor.IsNull():
		return d.readByKey(ctx, identity.ReadIdentitiesArgs{Descriptors: stringPtr(model.Descriptor), QueryMembership: membership, Properties: properties},
			"descriptor "+model.Descriptor.ValueString())
	case !model.SubjectDescriptor.IsNull():
		return d.readByKey(ctx, identity.ReadIdentitiesArgs{SubjectDescriptors: stringPtr(model.SubjectDescriptor), QueryMembership: membership, Properties: properties},
			"subject descriptor "+model.SubjectDescriptor.ValueString())
	case !model.SocialDescriptor.IsNull():
		return d.readByKey(ctx, identity.ReadIdentitiesArgs{SocialDescriptors: stringPtr(model.SocialDescriptor), QueryMembership: membership, Properties: properties},
			"social descriptor "+model.SocialDescriptor.ValueString())
	default:
		return nil, fmt.Errorf("no identity key given")
	}
}

// lookupViaDescriptor resolves an id to its legacy descriptor (as a master id or not) and
// reads the identity by that descriptor.
func (d *identityDataSource) lookupViaDescriptor(ctx context.Context, model identityDataSourceModel, membership *identity.QueryMembership, properties *string) (*identity.Identity, error) {
	id, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		return nil, fmt.Errorf("id %q is not a UUID: %w", model.ID.ValueString(), err)
	}
	isMaster := model.IsMasterID.ValueBool()
	descriptor, err := d.client.IdentityClient.GetDescriptorById(ctx, identity.GetDescriptorByIdArgs{
		Id:         &id,
		IsMasterId: &isMaster,
	})
	if err != nil {
		return nil, fmt.Errorf("resolving the descriptor of id %s: %w", id, err)
	}
	if descriptor == nil || *descriptor == "" {
		return nil, fmt.Errorf(identityRecordNotFoundFmt, "id "+id.String())
	}
	return d.readByKey(ctx, identity.ReadIdentitiesArgs{Descriptors: descriptor, QueryMembership: membership, Properties: properties}, "id "+id.String())
}

func (d *identityDataSource) readByKey(ctx context.Context, args identity.ReadIdentitiesArgs, key string) (*identity.Identity, error) {
	records, err := d.client.IdentityClient.ReadIdentities(ctx, args)
	if err != nil {
		return nil, err
	}
	return identityRecordPickOne(records, key)
}

func stringPtr(v types.String) *string {
	s := v.ValueString()
	return &s
}

// identityDataSourceFlatten copies an identity record onto the model, leaving the
// configured lookup inputs (is_master_id, query_membership, properties_filter) as given.
func identityDataSourceFlatten(ctx context.Context, rec *identity.Identity, model *identityDataSourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	model.ID = identityRecordUUID(rec.Id)
	model.Descriptor = identityRecordString(rec.Descriptor)
	model.SubjectDescriptor = identityRecordString(rec.SubjectDescriptor)
	model.SocialDescriptor = identityRecordString(rec.SocialDescriptor)
	model.ProviderDisplayName = identityRecordString(rec.ProviderDisplayName)
	model.CustomDisplayName = identityRecordString(rec.CustomDisplayName)
	// The service leaves a false flag out of its answer.
	model.IsActive = identityRecordFlag(rec.IsActive)
	model.IsContainer = identityRecordFlag(rec.IsContainer)
	model.MasterID = identityRecordUUID(rec.MasterId)
	model.MetaTypeID = identityRecordInt(rec.MetaTypeId)
	model.ResourceVersion = identityRecordInt(rec.ResourceVersion)
	model.UniqueUserID = identityRecordInt(rec.UniqueUserId)

	var d diag.Diagnostics
	model.MemberIDs, d = identityRecordUUIDList(ctx, rec.MemberIds)
	diags.Append(d...)
	model.MemberOf, d = identityRecordStringList(ctx, rec.MemberOf)
	diags.Append(d...)
	model.Members, d = identityRecordStringList(ctx, rec.Members)
	diags.Append(d...)

	props, err := identityRecordPropertiesToMap(rec.Properties)
	if err != nil {
		diags.AddError("Read error", fmt.Sprintf("Reading identity properties: %v", err))
		return diags
	}
	model.Properties, d = types.MapValueFrom(ctx, types.StringType, props)
	diags.Append(d...)
	return diags
}
