package work

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TeamBacklogConfigurationDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TeamBacklogConfigurationDataSource)(nil)
)

var teamBacklogConfigurationUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// TeamBacklogConfigurationDataSource implements the
// betterado_team_backlog_configuration data source: the effective backlog
// configuration of a team, derived from its process and team settings.
// Read-only; the API has no write route for it.
type TeamBacklogConfigurationDataSource struct {
	client *client.AggregatedClient
}

// NewTeamBacklogConfigurationDataSource returns a new datasource.DataSource.
func NewTeamBacklogConfigurationDataSource() datasource.DataSource {
	return &TeamBacklogConfigurationDataSource{}
}

func (d *TeamBacklogConfigurationDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_team_backlog_configuration"
}

// teamBacklogConfigurationLevelAttributes is the shape of one backlog level.
func teamBacklogConfigurationLevelAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":                    schema.StringAttribute{Computed: true, Description: "The ID of the backlog level, the category reference name of the process, for example `Microsoft.RequirementCategory`."},
		"name":                  schema.StringAttribute{Computed: true, Description: "The name of the backlog level, for example `Stories`."},
		"rank":                  schema.Int64Attribute{Computed: true, Description: "The rank of the backlog level (the task backlog is 1; higher is further up the hierarchy)."},
		"type":                  schema.StringAttribute{Computed: true, Description: "The type of the backlog level: `portfolio`, `requirement` or `task`."},
		"color":                 schema.StringAttribute{Computed: true, Description: "The colour of the backlog level, as an ARGB hex string."},
		"is_hidden":             schema.BoolAttribute{Computed: true, Description: "Whether the backlog level is hidden for the team."},
		"work_item_count_limit": schema.Int64Attribute{Computed: true, Description: "The maximum number of work items the backlog shows."},
		"default_work_item_type": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The work item type a new item of this backlog level defaults to.",
			Attributes: map[string]schema.Attribute{
				"name": schema.StringAttribute{Computed: true, Description: "The name of the work item type."},
			},
		},
		"work_item_types": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The work item types that take part in this backlog level.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"name": schema.StringAttribute{Computed: true, Description: "The name of the work item type."},
				},
			},
		},
		"add_panel_fields": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The fields shown in the backlog's add panel.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"reference_name": schema.StringAttribute{Computed: true, Description: "The reference name of the field, for example `System.Title`."},
					"name":           schema.StringAttribute{Computed: true, Description: "The friendly name of the field."},
				},
			},
		},
		"column_fields": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The default columns of the backlog, in order.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"field_reference_name": schema.StringAttribute{Computed: true, Description: "The reference name of the column's field."},
					"field_name":           schema.StringAttribute{Computed: true, Description: "The friendly name of the column's field."},
					"width":                schema.Int64Attribute{Computed: true, Description: "The width of the column."},
				},
			},
		},
	}
}

func (d *TeamBacklogConfigurationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	uuidValidator := []validator.String{stringvalidator.RegexMatches(teamBacklogConfigurationUUIDPattern, "must be a valid UUID")}
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the effective backlog configuration of an Azure DevOps team: its backlog levels, the work item states mapped to state categories, and how bugs are treated. The configuration is derived from the team's process and team settings and is read-only.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators:  uuidValidator,
			},
			"team_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID (GUID) of the team.",
				Validators:  uuidValidator,
			},
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source: `<project_id>/<team_id>`.",
			},
			"backlog_fields": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The mapping of backlog field types to work item fields.",
				Attributes: map[string]schema.Attribute{
					"type_fields": schema.MapAttribute{
						Computed:    true,
						ElementType: types.StringType,
						Description: "A map from a field type (for example `Order`, `Effort`, `Activity`) to the reference name of the work item field that serves it.",
					},
				},
			},
			"bugs_behavior": schema.StringAttribute{
				Computed:    true,
				Description: "How the team treats bugs on its backlog: `off`, `asRequirements` or `asTasks`.",
			},
			"hidden_backlogs": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The IDs of the backlog levels hidden for the team.",
			},
			"is_bugs_behavior_configured": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the process configures the bugs behavior.",
			},
			"portfolio_backlogs": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The portfolio backlog levels (for example Epics and Features).",
				NestedObject: schema.NestedAttributeObject{
					Attributes: teamBacklogConfigurationLevelAttributes(),
				},
			},
			"requirement_backlog": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The requirement backlog level (for example Stories).",
				Attributes:  teamBacklogConfigurationLevelAttributes(),
			},
			"task_backlog": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The task backlog level.",
				Attributes:  teamBacklogConfigurationLevelAttributes(),
			},
			"work_item_type_mapped_states": schema.ListNestedAttribute{
				Computed:    true,
				Description: "For each work item type, the mapping of its states to state categories.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"work_item_type_name": schema.StringAttribute{Computed: true, Description: "The name of the work item type."},
						"states": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "A map from a state name to its state category (`Proposed`, `InProgress`, `Resolved`, `Completed`).",
						},
					},
				},
			},
		},
	}
}

func (d *TeamBacklogConfigurationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *TeamBacklogConfigurationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg teamBacklogConfigurationModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	conf, err := d.client.WorkClient.GetBacklogConfigurations(d.client.Ctx, adowork.GetBacklogConfigurationsArgs{
		Project: converter.String(cfg.ProjectID.ValueString()),
		Team:    converter.String(cfg.TeamID.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"reading team backlog configuration",
			fmt.Sprintf("Get backlog configuration of team %q: %v", cfg.TeamID.ValueString(), err),
		)
		return
	}
	if conf == nil {
		resp.Diagnostics.AddError(
			"reading team backlog configuration",
			fmt.Sprintf("backlog configuration of team %q: the service returned no configuration", cfg.TeamID.ValueString()),
		)
		return
	}

	state, diags := flattenTeamBacklogConfiguration(ctx, cfg, conf)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
