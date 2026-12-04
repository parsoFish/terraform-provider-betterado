package core

import (
	"context"
	"fmt"
	"regexp"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// teamMembersDataSourcePageSize is how many members one request asks for.
const teamMembersDataSourcePageSize = 100

// teamMembersDataSourceMaxPages bounds the paging loop, so a service that
// ignores $skip and keeps answering cannot make the read spin.
const teamMembersDataSourceMaxPages = 1000

var teamMembersDataSourceUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TeamMembersDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TeamMembersDataSource)(nil)
)

// TeamMembersDataSource is the terraform-plugin-framework implementation of
// the betterado_team_members data source: the members of a team with their
// identity details.
type TeamMembersDataSource struct {
	client *client.AggregatedClient
}

// NewTeamMembersDataSource returns a new datasource.DataSource.
func NewTeamMembersDataSource() datasource.DataSource {
	return &TeamMembersDataSource{}
}

// teamMembersDataSourceModel is the state model of the data source.
type teamMembersDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	TeamID    types.String `tfsdk:"team_id"`
	Members   types.List   `tfsdk:"members"`
}

// teamMembersDataSourceMember is one entry of `members`.
type teamMembersDataSourceMember struct {
	ID          types.String `tfsdk:"id"`
	DisplayName types.String `tfsdk:"display_name"`
	UniqueName  types.String `tfsdk:"unique_name"`
	Descriptor  types.String `tfsdk:"descriptor"`
	IsTeamAdmin types.Bool   `tfsdk:"is_team_admin"`
}

func (d *TeamMembersDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_team_members"
}

func (d *TeamMembersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := []validator.String{
		stringvalidator.RegexMatches(teamMembersDataSourceUUID, "must be a valid UUID"),
	}
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the members of an Azure DevOps team, with their identity details.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<team_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators:  uuidValidator,
			},
			"team_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the team.",
				Validators:  uuidValidator,
			},
			"members": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The members of the team, ordered by display name.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "The id of the member's identity.",
						},
						"display_name": schema.StringAttribute{
							Computed:    true,
							Description: "The display name of the member.",
						},
						"unique_name": schema.StringAttribute{
							Computed:    true,
							Description: "The unique name of the member (the sign-in address of a user).",
						},
						"descriptor": schema.StringAttribute{
							Computed:    true,
							Description: "The subject descriptor of the member, as accepted by the `members` attribute of the `betterado_team_members` resource.",
						},
						"is_team_admin": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the member is an administrator of the team.",
						},
					},
				},
			},
		},
	}
}

func (d *TeamMembersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *TeamMembersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model teamMembersDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	teamID := model.TeamID.ValueString()
	listed, err := listTeamMembersWithIdentities(ctx, d.client, projectID, teamID)
	if err != nil {
		resp.Diagnostics.AddError("reading team members", fmt.Sprintf("List members of team %q in project %q: %v", teamID, projectID, err))
		return
	}

	members, diags := types.ListValueFrom(ctx, teamMembersDataSourceMemberType(), flattenTeamMembersWithIdentities(listed))
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(projectID + "/" + teamID)
	model.Members = members
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func teamMembersDataSourceMemberType() types.ObjectType {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"id":            types.StringType,
		"display_name":  types.StringType,
		"unique_name":   types.StringType,
		"descriptor":    types.StringType,
		"is_team_admin": types.BoolType,
	}}
}

// listTeamMembersWithIdentities returns every member of the team, paging
// through the service's list until it is exhausted. A member is counted once:
// a page that adds nobody new ends the loop.
func listTeamMembersWithIdentities(ctx context.Context, clients *client.AggregatedClient, projectID, teamID string) ([]webapi.TeamMember, error) {
	var all []webapi.TeamMember
	seen := map[string]bool{}
	for page := 0; page < teamMembersDataSourceMaxPages; page++ {
		got, err := clients.CoreClient.GetTeamMembersWithExtendedProperties(ctx, adocore.GetTeamMembersWithExtendedPropertiesArgs{
			ProjectId: converter.String(projectID),
			TeamId:    converter.String(teamID),
			Top:       converter.Int(teamMembersDataSourcePageSize),
			Skip:      converter.Int(page * teamMembersDataSourcePageSize),
		})
		if err != nil {
			return nil, err
		}
		if got == nil || len(*got) == 0 {
			break
		}
		added := 0
		for _, m := range *got {
			key := teamMemberKey(m)
			if key != "" && seen[key] {
				continue
			}
			seen[key] = true
			all = append(all, m)
			added++
		}
		if added == 0 || len(*got) < teamMembersDataSourcePageSize {
			break
		}
	}
	return all, nil
}

// teamMemberKey identifies a member across pages: its identity id, else its
// descriptor.
func teamMemberKey(m webapi.TeamMember) string {
	if m.Identity == nil {
		return ""
	}
	if m.Identity.Id != nil && *m.Identity.Id != "" {
		return *m.Identity.Id
	}
	if m.Identity.Descriptor != nil {
		return *m.Identity.Descriptor
	}
	return ""
}

// flattenTeamMembersWithIdentities maps the service's members to the state
// shape, ordered by display name then id so that the order does not depend on
// the service's.
func flattenTeamMembersWithIdentities(listed []webapi.TeamMember) []teamMembersDataSourceMember {
	out := make([]teamMembersDataSourceMember, 0, len(listed))
	for _, m := range listed {
		entry := teamMembersDataSourceMember{
			ID:          types.StringValue(""),
			DisplayName: types.StringValue(""),
			UniqueName:  types.StringValue(""),
			Descriptor:  types.StringValue(""),
			IsTeamAdmin: types.BoolValue(m.IsTeamAdmin != nil && *m.IsTeamAdmin),
		}
		if ident := m.Identity; ident != nil {
			entry.ID = types.StringValue(converter.ToString(ident.Id, ""))
			entry.DisplayName = types.StringValue(converter.ToString(ident.DisplayName, ""))
			entry.UniqueName = types.StringValue(converter.ToString(ident.UniqueName, ""))
			entry.Descriptor = types.StringValue(converter.ToString(ident.Descriptor, ""))
		}
		out = append(out, entry)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].DisplayName.ValueString() != out[j].DisplayName.ValueString() {
			return out[i].DisplayName.ValueString() < out[j].DisplayName.ValueString()
		}
		return out[i].ID.ValueString() < out[j].ID.ValueString()
	})
	return out
}
