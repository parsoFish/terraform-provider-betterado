package core

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TeamsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TeamsDataSource)(nil)
)

// TeamsDataSource is the terraform-plugin-framework implementation of
// the betterado_teams data source.
type TeamsDataSource struct {
	client *client.AggregatedClient
}

// NewTeamsDataSource returns a new datasource.DataSource.
func NewTeamsDataSource() datasource.DataSource {
	return &TeamsDataSource{}
}

// teamsDataSourceModel is the Terraform state model for the betterado_teams data source.
type teamsDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Top       types.Int64  `tfsdk:"top"`
	Skip      types.Int64  `tfsdk:"skip"`
	Mine      types.Bool   `tfsdk:"mine"`
	Teams     types.List   `tfsdk:"teams"`
}

// teamItemAttrTypes defines the object attribute types for a single team entry.
var teamItemAttrTypes = map[string]attr.Type{
	"id":                  types.StringType,
	"project_id":          types.StringType,
	"name":                types.StringType,
	"description":         types.StringType,
	"descriptor":          types.StringType,
	"project_name":        types.StringType,
	"identity_url":        types.StringType,
	"identity_descriptor": types.StringType,
	"administrators":      types.SetType{ElemType: types.StringType},
	"members":             types.SetType{ElemType: types.StringType},
}

// teamItemObject is the Go struct that maps to the team list element object.
type teamItemObject struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	Name           types.String `tfsdk:"name"`
	Description    types.String `tfsdk:"description"`
	Descriptor     types.String `tfsdk:"descriptor"`
	Administrators types.Set    `tfsdk:"administrators"`
	Members        types.Set    `tfsdk:"members"`

	ProjectName        types.String `tfsdk:"project_name"`
	IdentityURL        types.String `tfsdk:"identity_url"`
	IdentityDescriptor types.String `tfsdk:"identity_descriptor"`
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (d *TeamsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_teams"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (d *TeamsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about Azure DevOps teams.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "UUID of the project; if omitted the teams of every project in the organisation are listed in a single call.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`),
						"must be a valid UUID",
					),
				},
			},
			"top": schema.Int64Attribute{
				Optional:    true,
				Description: "Maximum number of teams to return. When omitted every team is returned.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"skip": schema.Int64Attribute{
				Optional:    true,
				Description: "Number of teams to skip before the first one returned.",
				Validators:  []validator.Int64{int64validator.AtLeast(0)},
			},
			"mine": schema.BoolAttribute{
				Optional:    true,
				Description: "When true only the teams the caller is a member of are returned; otherwise every team the caller can read.",
			},
			"teams": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":          schema.StringAttribute{Computed: true},
						"project_id":  schema.StringAttribute{Computed: true},
						"name":        schema.StringAttribute{Computed: true},
						"description": schema.StringAttribute{Computed: true},
						"descriptor": schema.StringAttribute{
							Computed:    true,
							Description: "The graph subject descriptor of the team.",
						},
						"project_name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the project that owns the team.",
						},
						"identity_url": schema.StringAttribute{
							Computed:    true,
							Description: "The REST URL of the team's identity object.",
						},
						"identity_descriptor": schema.StringAttribute{
							Computed:    true,
							Description: "The legacy identity descriptor of the team (Microsoft.TeamFoundation.Identity;S-1-9-...), as used by the identity and security APIs. The `descriptor` attribute is the graph subject descriptor.",
						},
						"administrators": schema.SetAttribute{
							Computed:    true,
							ElementType: types.StringType,
						},
						"members": schema.SetAttribute{
							Computed:    true,
							ElementType: types.StringType,
						},
					},
				},
			},
		},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (d *TeamsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// ── Read ──────────────────────────────────────────────────────────────────────

func (d *TeamsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model teamsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	listReq := teamsListRequest{Mine: model.Mine.ValueBool(), Skip: int(model.Skip.ValueInt64())}
	if !model.ProjectID.IsNull() && !model.ProjectID.IsUnknown() {
		listReq.ProjectID = model.ProjectID.ValueString()
	}
	if !model.Top.IsNull() && !model.Top.IsUnknown() {
		listReq.Top = converter.Int(int(model.Top.ValueInt64()))
	}

	teamList, err := listTeamsForDataSource(d.client, listReq)
	if err != nil {
		resp.Diagnostics.AddError("listing teams", err.Error())
		return
	}

	teamObjType := types.ObjectType{AttrTypes: teamItemAttrTypes}
	teamObjs := make([]attr.Value, 0, len(teamList))
	for i := range teamList {
		team := &teamList[i]
		if team.Id == nil {
			resp.Diagnostics.AddError("listing teams", "the service returned a team without an id")
			return
		}

		membersSet, err := getTeamMembers(d.client, team)
		if err != nil {
			resp.Diagnostics.AddError("reading team members", err.Error())
			return
		}
		adminsSet, err := getTeamAdministrators(nil, d.client, team)
		if err != nil {
			resp.Diagnostics.AddError("reading team administrators", err.Error())
			return
		}
		descriptor, err := d.client.GraphClient.GetDescriptor(d.client.Ctx, graph.GetDescriptorArgs{StorageKey: team.Id})
		if err != nil {
			resp.Diagnostics.AddError("reading team descriptor", fmt.Sprintf("team %s: %v", team.Id, err))
			return
		}
		if descriptor == nil || descriptor.Value == nil {
			resp.Diagnostics.AddError("reading team descriptor", fmt.Sprintf("team %s: the service returned no descriptor", team.Id))
			return
		}

		obj, diags := flattenTeamsDataSourceItem(ctx, team, *descriptor.Value, teamsDataSourceStrings(membersSet.List()), teamsDataSourceStrings(adminsSet.List()))
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		teamObjs = append(teamObjs, obj)
	}

	teamsVal, diags := types.ListValueFrom(ctx, teamObjType, teamObjs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.Teams = teamsVal
	model.ID = types.StringValue("teams")

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
