package graph

import (
	"context"
	"crypto/sha1" //nolint:gosec // an identifier hash, not a security primitive
	"encoding/base64"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/graphmembers"
)

var (
	_ datasource.DataSource                     = &graphMembersDataSource{}
	_ datasource.DataSourceWithConfigure        = &graphMembersDataSource{}
	_ datasource.DataSourceWithConfigValidators = &graphMembersDataSource{}
)

// graphMembersMaxPages bounds the continuation loop so a service that keeps
// returning a token cannot hold a read forever.
const graphMembersMaxPages = 1000

// graphMembersDataSource is the data source for betterado_graph_members: the
// Graph "Members" routes (list, get by descriptor) and "MemberLookup" (batch).
type graphMembersDataSource struct {
	client *client.AggregatedClient
}

// NewGraphMembersDataSource returns the betterado_graph_members data source.
func NewGraphMembersDataSource() datasource.DataSource {
	return &graphMembersDataSource{}
}

type graphMembersDataSourceModel struct {
	ID              types.String `tfsdk:"id"`
	Descriptor      types.String `tfsdk:"descriptor"`
	Descriptors     types.Set    `tfsdk:"descriptors"`
	SubjectTypes    types.Set    `tfsdk:"subject_types"`
	ScopeDescriptor types.String `tfsdk:"scope_descriptor"`
	Members         types.Set    `tfsdk:"members"`
}

// graphMembersItemAttrTypes is the object type of one entry of members.
var graphMembersItemAttrTypes = map[string]attr.Type{
	"descriptor":           types.StringType,
	"display_name":         types.StringType,
	"origin":               types.StringType,
	"origin_id":            types.StringType,
	"subject_kind":         types.StringType,
	"domain":               types.StringType,
	"mail_address":         types.StringType,
	"principal_name":       types.StringType,
	"legacy_descriptor":    types.StringType,
	"directory_alias":      types.StringType,
	"is_deleted_in_origin": types.BoolType,
	"meta_type":            types.StringType,
}

type graphMembersItemModel struct {
	Descriptor        types.String `tfsdk:"descriptor"`
	DisplayName       types.String `tfsdk:"display_name"`
	Origin            types.String `tfsdk:"origin"`
	OriginID          types.String `tfsdk:"origin_id"`
	SubjectKind       types.String `tfsdk:"subject_kind"`
	Domain            types.String `tfsdk:"domain"`
	MailAddress       types.String `tfsdk:"mail_address"`
	PrincipalName     types.String `tfsdk:"principal_name"`
	LegacyDescriptor  types.String `tfsdk:"legacy_descriptor"`
	DirectoryAlias    types.String `tfsdk:"directory_alias"`
	IsDeletedInOrigin types.Bool   `tfsdk:"is_deleted_in_origin"`
	MetaType          types.String `tfsdk:"meta_type"`
}

func (d *graphMembersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_graph_members"
}

func (d *graphMembersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	nonEmptyElements := []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))}
	computedString := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Reads graph members (the users, service identities and other non-group subjects of the " +
			"organization) through the Graph Members routes. Set `descriptor` to read one member, `descriptors` to " +
			"resolve a batch, or neither to list the members, optionally narrowed by `subject_types` and " +
			"`scope_descriptor`. An unfiltered list covers the whole organization and can be large.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The descriptor for a single-member read, otherwise a hash of the returned descriptors.",
			},
			"descriptor": schema.StringAttribute{
				Optional:    true,
				Description: "The descriptor of one member to read. Conflicts with `descriptors`, `subject_types` and `scope_descriptor`.",
				Validators:  nonEmpty,
			},
			"descriptors": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Descriptors to resolve in one batch (MemberLookup). A descriptor the service cannot resolve is omitted from `members`. Conflicts with `descriptor`, `subject_types` and `scope_descriptor`.",
				Validators:  append(nonEmptyElements, setvalidator.SizeAtLeast(1)),
			},
			"subject_types": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Subject subtypes to list (for example `aad`, `msa`, `svc`, `imp`). Conflicts with `descriptor` and `descriptors`.",
				Validators:  nonEmptyElements,
			},
			"scope_descriptor": schema.StringAttribute{
				Optional:    true,
				Description: "Descriptor of a project or collection scope whose members are listed. Conflicts with `descriptor` and `descriptors`.",
				Validators:  nonEmpty,
			},
			"members": schema.SetNestedAttribute{
				Computed:    true,
				Description: "The members read.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"descriptor":        computedString("The descriptor of the member."),
						"display_name":      computedString("The display name of the member."),
						"origin":            computedString("The source provider of the member (`aad`, `msa`, `vsts`, ...)."),
						"origin_id":         computedString("The identifier of the member in its origin."),
						"subject_kind":      computedString("The kind of subject (`user`, ...)."),
						"domain":            computedString("The container of origin of the member (the tenant for `aad`)."),
						"mail_address":      computedString("The mail address of record of the member."),
						"principal_name":    computedString("The principal name of the member from its source provider."),
						"legacy_descriptor": computedString("The descriptor of the member in the legacy identity service."),
						"directory_alias": computedString("The short directory name of an AAD or GitHub member (the mail nickname). " +
							"Null when the service does not return it."),
						"is_deleted_in_origin": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the member has been deleted in its identity provider. Null when the service does not return it.",
						},
						"meta_type": computedString("The meta type of the member in its origin (`member`, `guest`, ...). " +
							"Null when the service does not return it."),
					},
				},
			},
		},
	}
}

// ConfigValidators makes the single read, the batch lookup and the filtered
// list mutually exclusive.
func (d *graphMembersDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.Conflicting(path.MatchRoot("descriptor"), path.MatchRoot("descriptors")),
		datasourcevalidator.Conflicting(path.MatchRoot("descriptor"), path.MatchRoot("subject_types")),
		datasourcevalidator.Conflicting(path.MatchRoot("descriptor"), path.MatchRoot("scope_descriptor")),
		datasourcevalidator.Conflicting(path.MatchRoot("descriptors"), path.MatchRoot("subject_types")),
		datasourcevalidator.Conflicting(path.MatchRoot("descriptors"), path.MatchRoot("scope_descriptor")),
	}
}

func (d *graphMembersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *graphMembersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.GraphMembersClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_graph_members data source Read: provider client not configured")
		return
	}
	var model graphMembersDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		members []graphmembers.Member
		id      string
		err     error
	)
	switch {
	case !model.Descriptor.IsNull() && !model.Descriptor.IsUnknown():
		descriptor := model.Descriptor.ValueString()
		members, err = d.readOne(ctx, descriptor)
		id = descriptor
	case !model.Descriptors.IsNull() && !model.Descriptors.IsUnknown():
		var descriptors []string
		resp.Diagnostics.Append(model.Descriptors.ElementsAs(ctx, &descriptors, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		members, err = d.lookup(ctx, descriptors)
	default:
		var subjectTypes []string
		if !model.SubjectTypes.IsNull() && !model.SubjectTypes.IsUnknown() {
			resp.Diagnostics.Append(model.SubjectTypes.ElementsAs(ctx, &subjectTypes, false)...)
			if resp.Diagnostics.HasError() {
				return
			}
		}
		members, err = d.list(ctx, subjectTypes, model.ScopeDescriptor.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}

	sort.Slice(members, func(i, j int) bool {
		return graphMembersDescriptor(members[i]) < graphMembersDescriptor(members[j])
	})
	if id == "" {
		id = graphMembersID(members)
	}
	items := make([]graphMembersItemModel, 0, len(members))
	for _, m := range members {
		items = append(items, flattenGraphMember(m))
	}
	set, diags := types.SetValueFrom(ctx, types.ObjectType{AttrTypes: graphMembersItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(id)
	model.Members = set
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// readOne reads a single member. A missing member is an error: the caller named it.
func (d *graphMembersDataSource) readOne(ctx context.Context, descriptor string) ([]graphmembers.Member, error) {
	member, err := d.client.GraphMembersClient.GetMember(ctx, &graphmembers.GetMemberArgs{MemberDescriptor: &descriptor})
	if err != nil {
		if utils.ResponseWasStatusCode(err, http.StatusNotFound) {
			return nil, fmt.Errorf("graph member %q not found: %w", descriptor, err)
		}
		return nil, fmt.Errorf("reading graph member %q: %w", descriptor, err)
	}
	if member == nil {
		return nil, fmt.Errorf("reading graph member %q: the service returned no member", descriptor)
	}
	return []graphmembers.Member{*member}, nil
}

// lookup resolves a batch of descriptors; unresolved descriptors are omitted.
func (d *graphMembersDataSource) lookup(ctx context.Context, descriptors []string) ([]graphmembers.Member, error) {
	found, err := d.client.GraphMembersClient.LookupMembers(ctx, &graphmembers.LookupMembersArgs{Descriptors: &descriptors})
	if err != nil {
		return nil, fmt.Errorf("looking up graph members: %w", err)
	}
	if found == nil {
		return nil, nil
	}
	members := make([]graphmembers.Member, 0, len(*found))
	for _, m := range *found {
		members = append(members, m)
	}
	return members, nil
}

// list pages through every member of the scope.
func (d *graphMembersDataSource) list(ctx context.Context, subjectTypes []string, scope string) ([]graphmembers.Member, error) {
	args := &graphmembers.ListMembersArgs{}
	if len(subjectTypes) > 0 {
		args.SubjectTypes = &subjectTypes
	}
	if scope != "" {
		args.ScopeDescriptor = &scope
	}
	var members []graphmembers.Member
	seenTokens := map[string]bool{}
	for page := 0; page < graphMembersMaxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("listing graph members: %w", err)
		}
		paged, err := d.client.GraphMembersClient.ListMembers(ctx, args)
		if err != nil {
			return nil, fmt.Errorf("listing graph members: %w", err)
		}
		if paged == nil {
			return members, nil
		}
		if paged.Members != nil {
			members = append(members, *paged.Members...)
		}
		token := paged.ContinuationToken
		if token == "" {
			return members, nil
		}
		if seenTokens[token] {
			return nil, fmt.Errorf("listing graph members: the service repeated continuation token %q", token)
		}
		seenTokens[token] = true
		args = &graphmembers.ListMembersArgs{SubjectTypes: args.SubjectTypes, ScopeDescriptor: args.ScopeDescriptor, ContinuationToken: &token}
	}
	return nil, fmt.Errorf("listing graph members: more than %d pages, narrow the list with subject_types or scope_descriptor", graphMembersMaxPages)
}

func graphMembersDescriptor(m graphmembers.Member) string {
	if m.Descriptor == nil {
		return ""
	}
	return *m.Descriptor
}

func graphMembersID(members []graphmembers.Member) string {
	descriptors := make([]string, 0, len(members))
	for _, m := range members {
		descriptors = append(descriptors, graphMembersDescriptor(m))
	}
	h := sha1.New() //nolint:gosec // an identifier hash, not a security primitive
	_, _ = h.Write([]byte(strings.Join(descriptors, "-")))
	return "members#" + base64.URLEncoding.EncodeToString(h.Sum(nil))
}

func flattenGraphMember(m graphmembers.Member) graphMembersItemModel {
	return graphMembersItemModel{
		Descriptor:        types.StringPointerValue(m.Descriptor),
		DisplayName:       types.StringPointerValue(m.DisplayName),
		Origin:            types.StringPointerValue(m.Origin),
		OriginID:          types.StringPointerValue(m.OriginId),
		SubjectKind:       types.StringPointerValue(m.SubjectKind),
		Domain:            types.StringPointerValue(m.Domain),
		MailAddress:       types.StringPointerValue(m.MailAddress),
		PrincipalName:     types.StringPointerValue(m.PrincipalName),
		LegacyDescriptor:  types.StringPointerValue(m.LegacyDescriptor),
		DirectoryAlias:    types.StringPointerValue(m.DirectoryAlias),
		IsDeletedInOrigin: types.BoolPointerValue(m.IsDeletedInOrigin),
		MetaType:          types.StringPointerValue(m.MetaType),
	}
}
