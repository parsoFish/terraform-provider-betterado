package build

import (
	"context"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildDefinitionsDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildDefinitionsDataSource{}
)

// BuildDefinitionsDataSource is the framework data source for betterado_build_definitions. It lists
// the build (pipeline) definitions of a project, narrowed by the filters GetDefinitions offers.
type BuildDefinitionsDataSource struct {
	client *client.AggregatedClient
}

// NewBuildDefinitionsDataSource returns a new framework datasource.DataSource for betterado_build_definitions.
func NewBuildDefinitionsDataSource() datasource.DataSource {
	return &BuildDefinitionsDataSource{}
}

type buildDefinitionsModel struct {
	ID                 types.String                    `tfsdk:"id"`
	ProjectID          types.String                    `tfsdk:"project_id"`
	Name               types.String                    `tfsdk:"name"`
	Path               types.String                    `tfsdk:"path"`
	RepositoryID       types.String                    `tfsdk:"repository_id"`
	RepositoryType     types.String                    `tfsdk:"repository_type"`
	QueryOrder         types.String                    `tfsdk:"query_order"`
	Top                types.Int64                     `tfsdk:"top"`
	Tags               types.Set                       `tfsdk:"tags"`
	ProcessType        types.Int64                     `tfsdk:"process_type"`
	TaskID             types.String                    `tfsdk:"task_id"`
	YamlFilename       types.String                    `tfsdk:"yaml_filename"`
	IncludeLatestBuild types.Bool                      `tfsdk:"include_latest_builds"`
	Definitions        []buildDefinitionsDefinitionRow `tfsdk:"definitions"`
}

type buildDefinitionsDefinitionRow struct {
	ID                        types.Int64  `tfsdk:"id"`
	Name                      types.String `tfsdk:"name"`
	Path                      types.String `tfsdk:"path"`
	Revision                  types.Int64  `tfsdk:"revision"`
	Type                      types.String `tfsdk:"type"`
	QueueStatus               types.String `tfsdk:"queue_status"`
	Quality                   types.String `tfsdk:"quality"`
	URI                       types.String `tfsdk:"uri"`
	CreatedDate               types.String `tfsdk:"created_date"`
	AuthoredByID              types.String `tfsdk:"authored_by_id"`
	AuthoredByDisplayName     types.String `tfsdk:"authored_by_display_name"`
	QueueID                   types.Int64  `tfsdk:"queue_id"`
	QueueName                 types.String `tfsdk:"queue_name"`
	LatestBuildID             types.Int64  `tfsdk:"latest_build_id"`
	LatestBuildNumber         types.String `tfsdk:"latest_build_number"`
	LatestCompletedBuildID    types.Int64  `tfsdk:"latest_completed_build_id"`
	LatestCompletedBuildNo    types.String `tfsdk:"latest_completed_build_number"`
	LatestCompletedBuildState types.String `tfsdk:"latest_completed_build_result"`
}

// buildDefinitionsGUIDPattern matches the textual form of a GUID.
var buildDefinitionsGUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// buildDefinitionsProcessTypes are the process types the service filters by: 1 is a designer
// (classic) definition, 2 a YAML definition.
var buildDefinitionsProcessTypes = []int64{1, 2}

func (d *BuildDefinitionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_definitions"
}

func (d *BuildDefinitionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the build (pipeline) definitions of a project. Every filter is optional; the filters combine. " +
			"Use `betterado_build_definition` to read one definition in full.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project ID as given.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "Only definitions whose name matches this pattern; `*` matches any run of characters.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"path": schema.StringAttribute{
				Optional:    true,
				Description: `Only definitions in this folder, for example "\\MyFolder" (a backslash is written twice in HCL).`,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"repository_id": schema.StringAttribute{
				Optional:    true,
				Description: "Only definitions that use this repository.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"repository_type": schema.StringAttribute{
				Optional:    true,
				Description: "Only definitions with a repository of this type, for example `TfsGit` or `GitHub`.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"query_order": schema.StringAttribute{
				Optional:    true,
				Description: "The order of the definitions: `none`, `lastModifiedAscending`, `lastModifiedDescending`, `definitionNameAscending` or `definitionNameDescending`.",
				Validators: []validator.String{stringvalidator.OneOf(
					string(build.DefinitionQueryOrderValues.None),
					string(build.DefinitionQueryOrderValues.LastModifiedAscending),
					string(build.DefinitionQueryOrderValues.LastModifiedDescending),
					string(build.DefinitionQueryOrderValues.DefinitionNameAscending),
					string(build.DefinitionQueryOrderValues.DefinitionNameDescending),
				)},
			},
			"top": schema.Int64Attribute{
				Optional:    true,
				Description: "The maximum number of definitions to return. Without it every matching definition is returned.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"tags": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Only definitions that carry all of these tags.",
			},
			"process_type": schema.Int64Attribute{
				Optional:    true,
				Description: "Only definitions of this process type: `1` for a designer (classic) definition, `2` for a YAML definition.",
				Validators:  []validator.Int64{int64validator.OneOf(buildDefinitionsProcessTypes...)},
			},
			"task_id": schema.StringAttribute{
				Optional:    true,
				Description: "Only definitions that use the task with this ID (a GUID).",
				Validators:  []validator.String{stringvalidator.RegexMatches(buildDefinitionsGUIDPattern, "must be a GUID")},
			},
			"yaml_filename": schema.StringAttribute{
				Optional:    true,
				Description: "Only YAML definitions whose pipeline file has this name.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"include_latest_builds": schema.BoolAttribute{
				Optional:    true,
				Description: "Whether to fill the `latest_*` attributes of each definition. They are null for a definition that has no build. Defaults to `false`.",
			},
			"definitions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The definitions found, empty when none match.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                            schema.Int64Attribute{Computed: true, Description: "The ID of the definition."},
						"name":                          schema.StringAttribute{Computed: true, Description: "The name of the definition."},
						"path":                          schema.StringAttribute{Computed: true, Description: "The folder of the definition."},
						"revision":                      schema.Int64Attribute{Computed: true, Description: "The revision number of the definition."},
						"type":                          schema.StringAttribute{Computed: true, Description: "The type of the definition, `build` or `xaml`."},
						"queue_status":                  schema.StringAttribute{Computed: true, Description: "Whether builds can be queued: `enabled`, `paused` or `disabled`."},
						"quality":                       schema.StringAttribute{Computed: true, Description: "The quality of the definition document: `definition` or `draft`."},
						"uri":                           schema.StringAttribute{Computed: true, Description: "The URI of the definition."},
						"created_date":                  schema.StringAttribute{Computed: true, Description: "When this revision of the definition was created (RFC 3339)."},
						"authored_by_id":                schema.StringAttribute{Computed: true, Description: "The ID of the identity that authored the definition."},
						"authored_by_display_name":      schema.StringAttribute{Computed: true, Description: "The display name of the identity that authored the definition."},
						"queue_id":                      schema.Int64Attribute{Computed: true, Description: "The ID of the default agent queue."},
						"queue_name":                    schema.StringAttribute{Computed: true, Description: "The name of the default agent queue."},
						"latest_build_id":               schema.Int64Attribute{Computed: true, Description: "The ID of the latest build. Set only with `include_latest_builds`."},
						"latest_build_number":           schema.StringAttribute{Computed: true, Description: "The number of the latest build. Set only with `include_latest_builds`."},
						"latest_completed_build_id":     schema.Int64Attribute{Computed: true, Description: "The ID of the latest completed build. Set only with `include_latest_builds`."},
						"latest_completed_build_number": schema.StringAttribute{Computed: true, Description: "The number of the latest completed build. Set only with `include_latest_builds`."},
						"latest_completed_build_result": schema.StringAttribute{Computed: true, Description: "The result of the latest completed build. Set only with `include_latest_builds`."},
					},
				},
			},
		},
	}
}

func (d *BuildDefinitionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := build05Client(req.ProviderData, "betterado_build_definitions")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *BuildDefinitionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_definitions Read: provider client not configured")
		return
	}
	var model buildDefinitionsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args, diags := buildDefinitionsArgs(ctx, model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	result, err := d.client.BuildClient.GetDefinitions(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading build definitions", err.Error())
		return
	}
	var refs []build.BuildDefinitionReference
	if result != nil {
		refs = result.Value
	}

	model.ID = model.ProjectID
	model.Definitions = buildDefinitionsFlatten(refs)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// buildDefinitionsArgs turns the configured filters into the arguments of GetDefinitions.
func buildDefinitionsArgs(ctx context.Context, model buildDefinitionsModel) (build.GetDefinitionsArgs, diag.Diagnostics) {
	var diags diag.Diagnostics
	args := build.GetDefinitionsArgs{Project: converter.String(model.ProjectID.ValueString())}
	if v := model.Name.ValueString(); v != "" {
		args.Name = converter.String(v)
	}
	if v := model.Path.ValueString(); v != "" {
		args.Path = converter.String(v)
	}
	if v := model.RepositoryID.ValueString(); v != "" {
		args.RepositoryId = converter.String(v)
	}
	if v := model.RepositoryType.ValueString(); v != "" {
		args.RepositoryType = converter.String(v)
	}
	if v := model.QueryOrder.ValueString(); v != "" {
		order := build.DefinitionQueryOrder(v)
		args.QueryOrder = &order
	}
	if !model.Top.IsNull() && !model.Top.IsUnknown() {
		args.Top = converter.Int(int(model.Top.ValueInt64()))
	}
	if !model.Tags.IsNull() && !model.Tags.IsUnknown() {
		var tags []string
		diags.Append(model.Tags.ElementsAs(ctx, &tags, false)...)
		if len(tags) > 0 {
			args.TagFilters = &tags
		}
	}
	if !model.ProcessType.IsNull() && !model.ProcessType.IsUnknown() {
		args.ProcessType = converter.Int(int(model.ProcessType.ValueInt64()))
	}
	if v := model.TaskID.ValueString(); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			diags.AddAttributeError(path.Root("task_id"), "Invalid task ID", fmt.Sprintf("%q is not a GUID: %s", v, err))
		} else {
			args.TaskIdFilter = &id
		}
	}
	if v := model.YamlFilename.ValueString(); v != "" {
		args.YamlFilename = converter.String(v)
		// The service applies the file name filter to full definitions only.
		args.IncludeAllProperties = converter.Bool(true)
	}
	if model.IncludeLatestBuild.ValueBool() {
		args.IncludeLatestBuilds = converter.Bool(true)
	}
	return args, diags
}

// buildDefinitionsFlatten maps the definition references to schema rows; it never returns a nil slice.
func buildDefinitionsFlatten(refs []build.BuildDefinitionReference) []buildDefinitionsDefinitionRow {
	rows := make([]buildDefinitionsDefinitionRow, 0, len(refs))
	for _, ref := range refs {
		row := buildDefinitionsDefinitionRow{
			ID:                        build05Int64(ref.Id),
			Name:                      types.StringPointerValue(ref.Name),
			Path:                      types.StringPointerValue(ref.Path),
			Revision:                  build05Int64(ref.Revision),
			Type:                      types.StringNull(),
			QueueStatus:               types.StringNull(),
			Quality:                   types.StringNull(),
			URI:                       types.StringPointerValue(ref.Uri),
			CreatedDate:               build05Time(ref.CreatedDate),
			AuthoredByID:              build05IdentityID(ref.AuthoredBy),
			AuthoredByDisplayName:     build05IdentityName(ref.AuthoredBy),
			QueueID:                   types.Int64Null(),
			QueueName:                 types.StringNull(),
			LatestBuildID:             types.Int64Null(),
			LatestBuildNumber:         types.StringNull(),
			LatestCompletedBuildID:    types.Int64Null(),
			LatestCompletedBuildNo:    types.StringNull(),
			LatestCompletedBuildState: types.StringNull(),
		}
		if ref.Type != nil {
			row.Type = types.StringValue(string(*ref.Type))
		}
		if ref.QueueStatus != nil {
			row.QueueStatus = types.StringValue(string(*ref.QueueStatus))
		}
		if ref.Quality != nil {
			row.Quality = types.StringValue(string(*ref.Quality))
		}
		if ref.Queue != nil {
			row.QueueID = build05Int64(ref.Queue.Id)
			row.QueueName = types.StringPointerValue(ref.Queue.Name)
		}
		if b := ref.LatestBuild; b != nil {
			row.LatestBuildID = build05Int64(b.Id)
			row.LatestBuildNumber = types.StringPointerValue(b.BuildNumber)
		}
		if b := ref.LatestCompletedBuild; b != nil {
			row.LatestCompletedBuildID = build05Int64(b.Id)
			row.LatestCompletedBuildNo = types.StringPointerValue(b.BuildNumber)
			if b.Result != nil {
				row.LatestCompletedBuildState = types.StringValue(string(*b.Result))
			}
		}
		rows = append(rows, row)
	}
	return rows
}
