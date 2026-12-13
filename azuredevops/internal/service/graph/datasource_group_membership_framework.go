package graph

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource                     = &groupMembershipDataSource{}
	_ datasource.DataSourceWithConfigValidators = &groupMembershipDataSource{}
)

// Traversal directions the memberships API accepts for the data source.
const (
	groupMembershipDirectionDown = "down"
	groupMembershipDirectionUp   = "up"
)

// groupMembershipDataSource is the terraform-plugin-framework data source for
// betterado_group_membership.
type groupMembershipDataSource struct {
	client *client.AggregatedClient
}

// NewGroupMembershipDataSource returns a new framework data source for betterado_group_membership.
func NewGroupMembershipDataSource() datasource.DataSource {
	return &groupMembershipDataSource{}
}

// groupMembershipDataSourceModel is the tfsdk model for the data source.
type groupMembershipDataSourceModel struct {
	ID                  types.String `tfsdk:"id"`
	GroupDescriptor     types.String `tfsdk:"group_descriptor"`
	SubjectDescriptors  types.Set    `tfsdk:"subject_descriptors"`
	Direction           types.String `tfsdk:"direction"`
	Members             types.List   `tfsdk:"members"`
	ContainerDescriptor types.List   `tfsdk:"container_descriptors"`
	Memberships         types.List   `tfsdk:"memberships"`
}

// groupMembershipEdgeAttrTypes is the element type of the memberships attribute.
var groupMembershipEdgeAttrTypes = map[string]attr.Type{
	"subject_descriptor":   types.StringType,
	"member_descriptor":    types.StringType,
	"container_descriptor": types.StringType,
}

// groupMembershipEdge is one membership edge returned for a queried subject.
type groupMembershipEdge struct {
	subject   string
	member    string
	container string
}

func (d *groupMembershipDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group_membership"
}

func (d *groupMembershipDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the direct memberships of one or more Azure DevOps subjects (groups or users) by descriptor: the members of a group (direction `down`) or the groups a subject belongs to (direction `up`).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The group descriptor when group_descriptor is set, otherwise a hash of the sorted subject_descriptors.",
			},
			"group_descriptor": schema.StringAttribute{
				Optional:    true,
				Description: "The descriptor of the subject whose memberships to read. Exactly one of group_descriptor and subject_descriptors must be set.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"subject_descriptors": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Descriptors of several subjects whose memberships are read together. Exactly one of group_descriptor and subject_descriptors must be set.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
			},
			"direction": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The traversal direction: `down` lists the members of each subject, `up` lists the groups each subject is a member of. Defaults to `down`. The service traverses a single level only.",
				Validators: []validator.String{
					stringvalidator.OneOf(groupMembershipDirectionDown, groupMembershipDirectionUp),
				},
			},
			"members": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The distinct member descriptors of the memberships found. With direction `up` these are the queried subjects themselves.",
			},
			"container_descriptors": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The distinct container (group) descriptors of the memberships found. With direction `up` these are the groups the subjects belong to.",
			},
			"memberships": schema.ListAttribute{
				Computed:    true,
				ElementType: types.ObjectType{AttrTypes: groupMembershipEdgeAttrTypes},
				Description: "Every membership found, with the queried subject it belongs to.",
			},
		},
	}
}

// ConfigValidators requires exactly one of group_descriptor and subject_descriptors.
func (d *groupMembershipDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("group_descriptor"),
			path.MatchRoot("subject_descriptors"),
		),
	}
}

func (d *groupMembershipDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *groupMembershipDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_group_membership data source Read: provider client not configured")
		return
	}

	var model groupMembershipDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	direction := groupMembershipDirectionDown
	if !model.Direction.IsNull() && !model.Direction.IsUnknown() {
		direction = model.Direction.ValueString()
	}

	subjects, id, diags := groupMembershipSubjects(ctx, model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	edges := []groupMembershipEdge{}
	for _, subject := range subjects {
		memberships, err := groupMembershipList(ctx, d.client, subject, direction)
		if err != nil {
			resp.Diagnostics.AddError("Read error",
				fmt.Sprintf("reading group memberships (direction %s) for descriptor %q: %s", direction, subject, err))
			return
		}
		for _, m := range memberships {
			edges = append(edges, groupMembershipEdge{subject: subject, member: m.member, container: m.container})
		}
	}

	members, diags := types.ListValueFrom(ctx, types.StringType, groupMembershipDistinct(edges, func(e groupMembershipEdge) string { return e.member }))
	resp.Diagnostics.Append(diags...)
	containers, diags := types.ListValueFrom(ctx, types.StringType, groupMembershipDistinct(edges, func(e groupMembershipEdge) string { return e.container }))
	resp.Diagnostics.Append(diags...)
	edgeList, diags := groupMembershipEdgeList(edges)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(id)
	model.Direction = types.StringValue(direction)
	model.Members = members
	model.ContainerDescriptor = containers
	model.Memberships = edgeList

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// groupMembershipSubjects returns the subjects to query, in a stable order, and
// the data source id: the descriptor itself for one subject, otherwise a hash of
// the sorted descriptors.
func groupMembershipSubjects(ctx context.Context, model groupMembershipDataSourceModel) ([]string, string, diag.Diagnostics) {
	if !model.GroupDescriptor.IsNull() {
		d := model.GroupDescriptor.ValueString()
		return []string{d}, d, nil
	}
	var subjects []string
	diags := model.SubjectDescriptors.ElementsAs(ctx, &subjects, false)
	sort.Strings(subjects)
	sum := sha256.Sum256([]byte(strings.Join(subjects, ",")))
	return subjects, hex.EncodeToString(sum[:]), diags
}

// groupMembershipList reads the direct memberships of one subject in the given
// direction. The service supports a traversal depth of 1 only (any other depth
// is a 400, VS860019).
func groupMembershipList(ctx context.Context, clients *client.AggregatedClient, subject, direction string) ([]groupMembershipEdge, error) {
	dir := graph.GraphTraversalDirectionValues.Down
	if direction == groupMembershipDirectionUp {
		dir = graph.GraphTraversalDirectionValues.Up
	}
	memberships, err := clients.GraphClient.ListMemberships(ctx, graph.ListMembershipsArgs{
		SubjectDescriptor: &subject,
		Direction:         &dir,
		Depth:             converter.Int(1),
	})
	if err != nil {
		return nil, err
	}
	out := []groupMembershipEdge{}
	if memberships == nil {
		return out, nil
	}
	for _, m := range *memberships {
		out = append(out, groupMembershipEdge{
			member:    converter.ToString(m.MemberDescriptor, ""),
			container: converter.ToString(m.ContainerDescriptor, ""),
		})
	}
	return out, nil
}

// groupMembershipDistinct returns the non-empty values pick selects, without
// repeats, in first-seen order.
func groupMembershipDistinct(edges []groupMembershipEdge, pick func(groupMembershipEdge) string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, e := range edges {
		v := pick(e)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func groupMembershipEdgeList(edges []groupMembershipEdge) (types.List, diag.Diagnostics) {
	objType := types.ObjectType{AttrTypes: groupMembershipEdgeAttrTypes}
	vals := make([]attr.Value, 0, len(edges))
	var diags diag.Diagnostics
	for _, e := range edges {
		obj, d := types.ObjectValue(groupMembershipEdgeAttrTypes, map[string]attr.Value{
			"subject_descriptor":   types.StringValue(e.subject),
			"member_descriptor":    types.StringValue(e.member),
			"container_descriptor": types.StringValue(e.container),
		})
		diags.Append(d...)
		vals = append(vals, obj)
	}
	list, d := types.ListValue(objType, vals)
	diags.Append(d...)
	return list, diags
}
