package build

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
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
	_ datasource.DataSource                     = &BuildDataSource{}
	_ datasource.DataSourceWithConfigure        = &BuildDataSource{}
	_ datasource.DataSourceWithConfigValidators = &BuildDataSource{}
)

// BuildDataSource is the framework data source for betterado_build. It reads one run (a build) by
// its ID, or the latest run of a pipeline definition.
type BuildDataSource struct {
	client *client.AggregatedClient
}

// NewBuildDataSource returns a new framework datasource.DataSource for betterado_build.
func NewBuildDataSource() datasource.DataSource {
	return &BuildDataSource{}
}

type buildDataSourceModel struct {
	ID                 types.String        `tfsdk:"id"`
	ProjectID          types.String        `tfsdk:"project_id"`
	BuildID            types.Int64         `tfsdk:"build_id"`
	Definition         types.String        `tfsdk:"definition"`
	BranchName         types.String        `tfsdk:"branch_name"`
	BuildNumber        types.String        `tfsdk:"build_number"`
	Status             types.String        `tfsdk:"status"`
	Result             types.String        `tfsdk:"result"`
	Reason             types.String        `tfsdk:"reason"`
	Priority           types.String        `tfsdk:"priority"`
	SourceBranch       types.String        `tfsdk:"source_branch"`
	SourceVersion      types.String        `tfsdk:"source_version"`
	QueueTime          types.String        `tfsdk:"queue_time"`
	StartTime          types.String        `tfsdk:"start_time"`
	FinishTime         types.String        `tfsdk:"finish_time"`
	LastChangedDate    types.String        `tfsdk:"last_changed_date"`
	KeepForever        types.Bool          `tfsdk:"keep_forever"`
	RetainedByRelease  types.Bool          `tfsdk:"retained_by_release"`
	Deleted            types.Bool          `tfsdk:"deleted"`
	Tags               types.List          `tfsdk:"tags"`
	URL                types.String        `tfsdk:"url"`
	WebURL             types.String        `tfsdk:"web_url"`
	URI                types.String        `tfsdk:"uri"`
	DefinitionID       types.Int64         `tfsdk:"definition_id"`
	DefinitionName     types.String        `tfsdk:"definition_name"`
	DefinitionPath     types.String        `tfsdk:"definition_path"`
	DefinitionRevision types.Int64         `tfsdk:"definition_revision"`
	RepositoryID       types.String        `tfsdk:"repository_id"`
	RepositoryType     types.String        `tfsdk:"repository_type"`
	RepositoryName     types.String        `tfsdk:"repository_name"`
	RepositoryURL      types.String        `tfsdk:"repository_url"`
	RequestedFor       *buildIdentityModel `tfsdk:"requested_for"`
	RequestedBy        *buildIdentityModel `tfsdk:"requested_by"`
	LastChangedBy      *buildIdentityModel `tfsdk:"last_changed_by"`
}

// buildIdentityModel is the tfsdk model of an identity of a run.
type buildIdentityModel struct {
	ID          types.String `tfsdk:"id"`
	DisplayName types.String `tfsdk:"display_name"`
	UniqueName  types.String `tfsdk:"unique_name"`
}

func (d *BuildDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build"
}

func buildDataSourceIdentityAttribute(description string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:    true,
		Description: description,
		Attributes: map[string]schema.Attribute{
			"id":           schema.StringAttribute{Computed: true, Description: "The ID of the identity."},
			"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity."},
			"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in address) of the identity."},
		},
	}
}

func (d *BuildDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	computedBool := func(description string) schema.BoolAttribute {
		return schema.BoolAttribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Reads one run (a build): by `build_id`, or the latest run of the pipeline definition named by `definition`. " +
			"The run's pipeline-level view is `betterado_pipeline_run`; this data source adds the build number, source version, " +
			"queue, start and finish times, repository, tags and who requested it.",
		Attributes: map[string]schema.Attribute{
			"id": computedString("`<project_id>/<build_id>`."),
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the run belongs to.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"build_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the run to read. Set either this or `definition`. When `definition` is set this is the ID of the latest run found.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"definition": schema.StringAttribute{
				Optional:    true,
				Description: "The definition whose latest run is read: its ID, or its name with an optional leading folder path (`\\folder\\name`).",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"branch_name": schema.StringAttribute{
				Optional:    true,
				Description: "With `definition`: the branch the latest run is looked up for. Without it the definition's default branch is used.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"build_number":        computedString("The build number (the run's name)."),
			"status":              computedString("The status of the run: `notStarted`, `inProgress`, `cancelling`, `postponed` or `completed`."),
			"result":              computedString("The result of a completed run: `succeeded`, `partiallySucceeded`, `failed` or `canceled`."),
			"reason":              computedString("The reason the run was created, for example `manual`, `individualCI` or `schedule`."),
			"priority":            computedString("The priority of the run in the queue."),
			"source_branch":       computedString("The branch the run built."),
			"source_version":      computedString("The commit the run built."),
			"queue_time":          computedString("When the run was queued (RFC 3339)."),
			"start_time":          computedString("When the run started (RFC 3339)."),
			"finish_time":         computedString("When the run finished (RFC 3339)."),
			"last_changed_date":   computedString("When the run was last changed (RFC 3339)."),
			"keep_forever":        computedBool("Whether the run is kept forever (deprecated by the service in favour of retention leases)."),
			"retained_by_release": computedBool("Whether a release retains the run."),
			"deleted":             computedBool("Whether the run has been deleted."),
			"tags": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The tags of the run.",
			},
			"url":                 computedString("The REST URL of the run."),
			"web_url":             computedString("The link to the run in the web portal."),
			"uri":                 computedString("The URI of the run."),
			"definition_id":       schema.Int64Attribute{Computed: true, Description: "The ID of the definition the run belongs to."},
			"definition_name":     computedString("The name of the definition the run belongs to."),
			"definition_path":     computedString("The folder path of the definition the run belongs to."),
			"definition_revision": schema.Int64Attribute{Computed: true, Description: "The revision of the definition the run used."},
			"repository_id":       computedString("The ID of the repository the run built."),
			"repository_type":     computedString("The type of the repository the run built, for example `TfsGit` or `GitHub`."),
			"repository_name":     computedString("The name of the repository the run built."),
			"repository_url":      computedString("The URL of the repository the run built."),
			"requested_for":       buildDataSourceIdentityAttribute("The identity the run was queued on behalf of."),
			"requested_by":        buildDataSourceIdentityAttribute("The identity that queued the run."),
			"last_changed_by":     buildDataSourceIdentityAttribute("The identity that last changed the run."),
		},
	}
}

func (d *BuildDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("build_id"), path.MatchRoot("definition")),
		datasourcevalidator.Conflicting(path.MatchRoot("build_id"), path.MatchRoot("branch_name")),
	}
}

func (d *BuildDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("betterado_build: expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *BuildDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build Read: provider client not configured")
		return
	}
	var model buildDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := model.ProjectID.ValueString()

	var found *build.Build
	var err error
	if !model.BuildID.IsNull() {
		found, err = d.client.BuildClient.GetBuild(ctx, build.GetBuildArgs{
			Project: converter.String(project),
			BuildId: converter.Int(int(model.BuildID.ValueInt64())),
		})
	} else {
		args := build.GetLatestBuildArgs{Project: converter.String(project), Definition: converter.String(model.Definition.ValueString())}
		if !model.BranchName.IsNull() {
			args.BranchName = converter.String(model.BranchName.ValueString())
		}
		found, err = d.client.BuildClient.GetLatestBuild(ctx, args)
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading the build", err.Error())
		return
	}
	if found == nil || found.Id == nil {
		resp.Diagnostics.AddError("Error reading the build", "the API returned no build")
		return
	}

	resp.Diagnostics.Append(buildDataSourceFlatten(ctx, found, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// buildDataSourceFlatten maps an API build onto the model.
func buildDataSourceFlatten(ctx context.Context, b *build.Build, model *buildDataSourceModel) diag.Diagnostics {
	model.BuildID = types.Int64Value(int64(*b.Id))
	model.ID = types.StringValue(model.ProjectID.ValueString() + "/" + strconv.Itoa(*b.Id))
	model.BuildNumber = types.StringPointerValue(b.BuildNumber)
	model.Status = build04StringOf(b.Status)
	model.Result = build04StringOf(b.Result)
	model.Reason = build04StringOf(b.Reason)
	model.Priority = build04StringOf(b.Priority)
	model.SourceBranch = types.StringPointerValue(b.SourceBranch)
	model.SourceVersion = types.StringPointerValue(b.SourceVersion)
	model.QueueTime = build04Time(b.QueueTime)
	model.StartTime = build04Time(b.StartTime)
	model.FinishTime = build04Time(b.FinishTime)
	model.LastChangedDate = build04Time(b.LastChangedDate)
	model.KeepForever = types.BoolPointerValue(b.KeepForever)
	model.RetainedByRelease = types.BoolPointerValue(b.RetainedByRelease)
	model.Deleted = types.BoolPointerValue(b.Deleted)
	model.URL = types.StringPointerValue(b.Url)
	model.WebURL = build04LinkHref(b.Links, "web")
	model.URI = types.StringPointerValue(b.Uri)

	tags := []string{}
	if b.Tags != nil {
		tags = *b.Tags
	}
	tagList, diags := types.ListValueFrom(ctx, types.StringType, tags)
	model.Tags = tagList

	model.DefinitionID, model.DefinitionName, model.DefinitionPath, model.DefinitionRevision =
		types.Int64Null(), types.StringNull(), types.StringNull(), types.Int64Null()
	if def := b.Definition; def != nil {
		model.DefinitionID = build04Int64(def.Id)
		model.DefinitionName = types.StringPointerValue(def.Name)
		model.DefinitionPath = types.StringPointerValue(def.Path)
		model.DefinitionRevision = build04Int64(def.Revision)
	}
	model.RepositoryID, model.RepositoryType, model.RepositoryName, model.RepositoryURL =
		types.StringNull(), types.StringNull(), types.StringNull(), types.StringNull()
	if repo := b.Repository; repo != nil {
		model.RepositoryID = types.StringPointerValue(repo.Id)
		model.RepositoryType = types.StringPointerValue(repo.Type)
		model.RepositoryName = types.StringPointerValue(repo.Name)
		model.RepositoryURL = types.StringPointerValue(repo.Url)
	}
	model.RequestedFor = buildDataSourceIdentity(b.RequestedFor)
	model.RequestedBy = buildDataSourceIdentity(b.RequestedBy)
	model.LastChangedBy = buildDataSourceIdentity(b.LastChangedBy)
	return diags
}

func buildDataSourceIdentity(ref *webapi.IdentityRef) *buildIdentityModel {
	if ref == nil {
		return nil
	}
	return &buildIdentityModel{
		ID:          types.StringPointerValue(ref.Id),
		DisplayName: types.StringPointerValue(ref.DisplayName),
		UniqueName:  types.StringPointerValue(ref.UniqueName),
	}
}
