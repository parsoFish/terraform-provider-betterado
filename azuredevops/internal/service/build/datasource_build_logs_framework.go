package build

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildLogsDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildLogsDataSource{}
)

// BuildLogsDataSource is the framework data source for betterado_build_logs. It lists the logs of
// one build (GetBuildLogs): their IDs, types, line counts and times. It never downloads log content.
type BuildLogsDataSource struct {
	client *client.AggregatedClient
}

// NewBuildLogsDataSource returns a new framework datasource.DataSource for betterado_build_logs.
func NewBuildLogsDataSource() datasource.DataSource {
	return &BuildLogsDataSource{}
}

type buildLogsModel struct {
	ID        types.String      `tfsdk:"id"`
	ProjectID types.String      `tfsdk:"project_id"`
	BuildID   types.Int64       `tfsdk:"build_id"`
	Logs      []buildLogsLogRow `tfsdk:"logs"`
}

type buildLogsLogRow struct {
	ID            types.Int64  `tfsdk:"id"`
	Type          types.String `tfsdk:"type"`
	LineCount     types.Int64  `tfsdk:"line_count"`
	CreatedOn     types.String `tfsdk:"created_on"`
	LastChangedOn types.String `tfsdk:"last_changed_on"`
}

func (d *BuildLogsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_logs"
}

func (d *BuildLogsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the logs a build (pipeline run) produced: their IDs, types, line counts and times. " +
			"The log content is not downloaded.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<build_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the build ran in.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"build_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the build (run).",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"logs": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The logs of the build, empty when it has none.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":              schema.Int64Attribute{Computed: true, Description: "The ID of the log."},
						"type":            schema.StringAttribute{Computed: true, Description: "The type of the log location, for example `Container`."},
						"line_count":      schema.Int64Attribute{Computed: true, Description: "The number of lines in the log."},
						"created_on":      schema.StringAttribute{Computed: true, Description: "When the log was created (RFC 3339)."},
						"last_changed_on": schema.StringAttribute{Computed: true, Description: "When the log was last changed (RFC 3339)."},
					},
				},
			},
		},
	}
}

func (d *BuildLogsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := build05Client(req.ProviderData, "betterado_build_logs")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *BuildLogsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_logs Read: provider client not configured")
		return
	}
	var model buildLogsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	buildID := int(model.BuildID.ValueInt64())
	list, err := d.client.BuildClient.GetBuildLogs(ctx, build.GetBuildLogsArgs{
		Project: converter.String(project),
		BuildId: converter.Int(buildID),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Build not found", fmt.Sprintf("Build %d in project %q was not found: %s", buildID, project, err))
			return
		}
		resp.Diagnostics.AddError("Error reading build logs", err.Error())
		return
	}

	rows := []buildLogsLogRow{}
	if list != nil {
		for _, l := range *list {
			row := buildLogsLogRow{
				ID:            build05Int64(l.Id),
				Type:          types.StringPointerValue(l.Type),
				LineCount:     types.Int64Null(),
				CreatedOn:     build05Time(l.CreatedOn),
				LastChangedOn: build05Time(l.LastChangedOn),
			}
			if l.LineCount != nil {
				row.LineCount = types.Int64Value(int64(*l.LineCount))
			}
			rows = append(rows, row)
		}
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%d", project, buildID))
	model.Logs = rows
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
