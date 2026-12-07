package build

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = &BuildWorkItemsDataSource{}
	_ datasource.DataSourceWithConfigure        = &BuildWorkItemsDataSource{}
	_ datasource.DataSourceWithConfigValidators = &BuildWorkItemsDataSource{}
)

// BuildWorkItemsDataSource is the framework data source for betterado_build_work_items. It reads
// the references to the work items linked to a run, or to the runs between two runs.
type BuildWorkItemsDataSource struct {
	client *client.AggregatedClient
}

// NewBuildWorkItemsDataSource returns a new framework datasource.DataSource for betterado_build_work_items.
func NewBuildWorkItemsDataSource() datasource.DataSource {
	return &BuildWorkItemsDataSource{}
}

type buildWorkItemsDataSourceModel struct {
	ID          types.String        `tfsdk:"id"`
	ProjectID   types.String        `tfsdk:"project_id"`
	BuildID     types.Int64         `tfsdk:"build_id"`
	FromBuildID types.Int64         `tfsdk:"from_build_id"`
	ToBuildID   types.Int64         `tfsdk:"to_build_id"`
	Top         types.Int64         `tfsdk:"top"`
	WorkItems   []buildWorkItemsRow `tfsdk:"work_items"`
}

type buildWorkItemsRow struct {
	ID  types.String `tfsdk:"id"`
	URL types.String `tfsdk:"url"`
}

func (d *BuildWorkItemsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_work_items"
}

func (d *BuildWorkItemsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the references to the work items linked to a run (a build), or to the runs between two runs. " +
			"Set `build_id`, or set both `from_build_id` and `to_build_id`. Only work items in the project of the run are returned.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<build_id>`, or `<project_id>/<from_build_id>..<to_build_id>` for a range.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the runs belong to.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"build_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The ID of the run whose work items are read. Conflicts with `from_build_id` and `to_build_id`.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"from_build_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The ID of the first run of a range. Requires `to_build_id`.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"to_build_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The ID of the last run of a range. Requires `from_build_id`.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"top": schema.Int64Attribute{
				Optional:    true,
				Description: "The maximum number of work items to return. Without it every work item is returned.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"work_items": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The work item references, empty when there are none.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":  schema.StringAttribute{Computed: true, Description: "The ID of the work item."},
						"url": schema.StringAttribute{Computed: true, Description: "The REST URL of the work item."},
					},
				},
			},
		},
	}
}

func (d *BuildWorkItemsDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.AtLeastOneOf(path.MatchRoot("build_id"), path.MatchRoot("from_build_id")),
		datasourcevalidator.Conflicting(path.MatchRoot("build_id"), path.MatchRoot("from_build_id")),
		datasourcevalidator.Conflicting(path.MatchRoot("build_id"), path.MatchRoot("to_build_id")),
		datasourcevalidator.RequiredTogether(path.MatchRoot("from_build_id"), path.MatchRoot("to_build_id")),
	}
}

func (d *BuildWorkItemsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("betterado_build_work_items: expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *BuildWorkItemsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_work_items Read: provider client not configured")
		return
	}
	var model buildWorkItemsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	var top *int
	if !model.Top.IsNull() {
		top = converter.Int(int(model.Top.ValueInt64()))
	}

	var refs *[]webapi.ResourceRef
	var err error
	if !model.BuildID.IsNull() {
		model.ID = types.StringValue(fmt.Sprintf("%s/%d", project, model.BuildID.ValueInt64()))
		refs, err = d.client.BuildClient.GetBuildWorkItemsRefs(ctx, build.GetBuildWorkItemsRefsArgs{
			Project: converter.String(project),
			BuildId: converter.Int(int(model.BuildID.ValueInt64())),
			Top:     top,
		})
	} else {
		model.ID = types.StringValue(fmt.Sprintf("%s/%d..%d", project, model.FromBuildID.ValueInt64(), model.ToBuildID.ValueInt64()))
		refs, err = d.client.BuildClient.GetWorkItemsBetweenBuilds(ctx, build.GetWorkItemsBetweenBuildsArgs{
			Project:     converter.String(project),
			FromBuildId: converter.Int(int(model.FromBuildID.ValueInt64())),
			ToBuildId:   converter.Int(int(model.ToBuildID.ValueInt64())),
			Top:         top,
		})
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading build work items", err.Error())
		return
	}

	model.WorkItems = buildWorkItemsFlatten(refs)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// buildWorkItemsFlatten maps the API references to schema rows. The result is never nil so an
// empty list reads as an empty list.
func buildWorkItemsFlatten(refs *[]webapi.ResourceRef) []buildWorkItemsRow {
	rows := []buildWorkItemsRow{}
	if refs == nil {
		return rows
	}
	for _, ref := range *refs {
		rows = append(rows, buildWorkItemsRow{ID: types.StringPointerValue(ref.Id), URL: types.StringPointerValue(ref.Url)})
	}
	return rows
}
