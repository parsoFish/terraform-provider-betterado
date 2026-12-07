package build

// datasource_builds_framework.go — terraform-plugin-framework data source
// data.betterado_builds: lists builds with filters (GET {project}/_apis/build/builds).

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// buildsMaxPages bounds the pages one read follows, so a misbehaving service cannot loop it for ever.
const buildsMaxPages = 1000

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*BuildsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BuildsDataSource)(nil)
)

// BuildsDataSource is the framework data source for data.betterado_builds.
type BuildsDataSource struct {
	client *client.AggregatedClient
}

// NewBuildsDataSource returns the framework data source for betterado_builds.
func NewBuildsDataSource() datasource.DataSource {
	return &BuildsDataSource{}
}

// buildsDataModel is the state model for betterado_builds.
type buildsDataModel struct {
	ID                     types.String     `tfsdk:"id"`
	ProjectID              types.String     `tfsdk:"project_id"`
	DefinitionIDs          types.Set        `tfsdk:"definition_ids"`
	QueueIDs               types.Set        `tfsdk:"queue_ids"`
	BuildIDs               types.Set        `tfsdk:"build_ids"`
	BuildNumber            types.String     `tfsdk:"build_number"`
	MinTime                types.String     `tfsdk:"min_time"`
	MaxTime                types.String     `tfsdk:"max_time"`
	RequestedFor           types.String     `tfsdk:"requested_for"`
	ReasonFilter           types.String     `tfsdk:"reason_filter"`
	StatusFilter           types.String     `tfsdk:"status_filter"`
	ResultFilter           types.String     `tfsdk:"result_filter"`
	DeletedFilter          types.String     `tfsdk:"deleted_filter"`
	QueryOrder             types.String     `tfsdk:"query_order"`
	BranchName             types.String     `tfsdk:"branch_name"`
	RepositoryID           types.String     `tfsdk:"repository_id"`
	RepositoryType         types.String     `tfsdk:"repository_type"`
	TagFilters             types.Set        `tfsdk:"tag_filters"`
	Top                    types.Int64      `tfsdk:"top"`
	MaxBuildsPerDefinition types.Int64      `tfsdk:"max_builds_per_definition"`
	Builds                 []buildsDataItem `tfsdk:"builds"`
}

func (d *BuildsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_builds"
}

func (d *BuildsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = buildsDataSourceSchema()
}

func (d *BuildsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *BuildsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}

	var config buildsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args, diags := buildsExpandArgs(ctx, config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	builds, err := buildsListAll(ctx, d.client.BuildClient, args, int(config.Top.ValueInt64()))
	if err != nil {
		resp.Diagnostics.AddError("Error listing builds", fmt.Sprintf("Listing builds of project %q failed: %v", config.ProjectID.ValueString(), err))
		return
	}

	items := make([]buildsDataItem, 0, len(builds))
	for i := range builds {
		items = append(items, flattenBuildsDataItem(&builds[i]))
	}

	state := config
	state.ID = types.StringValue(config.ProjectID.ValueString())
	state.Builds = items
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// buildsListAll reads every page of builds for args. With limit > 0 it asks for only the builds
// still missing and never returns more than limit. A continuation token that does not change
// between pages is an error: the service would otherwise serve the same page for ever.
func buildsListAll(ctx context.Context, bc build.Client, args build.GetBuildsArgs, limit int) ([]build.Build, error) {
	var all []build.Build
	token := ""
	for page := 0; page < buildsMaxPages; page++ {
		pageArgs := args
		if token != "" {
			pageArgs.ContinuationToken = converter.String(token)
		}
		if limit > 0 {
			pageArgs.Top = converter.Int(limit - len(all))
		}
		res, err := bc.GetBuilds(ctx, pageArgs)
		if err != nil {
			return nil, err
		}
		if res == nil {
			break
		}
		all = append(all, res.Value...)
		if limit > 0 && len(all) >= limit {
			return all[:limit], nil
		}
		if res.ContinuationToken == "" {
			return all, nil
		}
		if res.ContinuationToken == token {
			return nil, fmt.Errorf("the service returned the continuation token %q twice", token)
		}
		token = res.ContinuationToken
	}
	if token != "" {
		return nil, fmt.Errorf("more than %d pages of builds; narrow the filters or set top", buildsMaxPages)
	}
	return all, nil
}

// buildsExpandArgs maps the configured filters to the GetBuilds arguments.
func buildsExpandArgs(ctx context.Context, c buildsDataModel) (build.GetBuildsArgs, diag.Diagnostics) {
	var diags diag.Diagnostics
	args := build.GetBuildsArgs{Project: converter.String(c.ProjectID.ValueString())}

	args.Definitions = buildsIntSet(ctx, c.DefinitionIDs, &diags)
	args.Queues = buildsIntSet(ctx, c.QueueIDs, &diags)
	args.BuildIds = buildsIntSet(ctx, c.BuildIDs, &diags)

	if !c.TagFilters.IsNull() {
		var tags []string
		diags.Append(c.TagFilters.ElementsAs(ctx, &tags, false)...)
		sort.Strings(tags)
		args.TagFilters = &tags
	}
	args.BuildNumber = buildsOptString(c.BuildNumber)
	args.RequestedFor = buildsOptString(c.RequestedFor)
	args.BranchName = buildsOptString(c.BranchName)
	args.RepositoryId = buildsOptString(c.RepositoryID)
	args.RepositoryType = buildsOptString(c.RepositoryType)

	args.MinTime = buildsOptTime("min_time", c.MinTime, &diags)
	args.MaxTime = buildsOptTime("max_time", c.MaxTime, &diags)

	if !c.ReasonFilter.IsNull() {
		v := build.BuildReason(c.ReasonFilter.ValueString())
		args.ReasonFilter = &v
	}
	if !c.StatusFilter.IsNull() {
		v := build.BuildStatus(c.StatusFilter.ValueString())
		args.StatusFilter = &v
	}
	if !c.ResultFilter.IsNull() {
		v := build.BuildResult(c.ResultFilter.ValueString())
		args.ResultFilter = &v
	}
	if !c.DeletedFilter.IsNull() {
		v := build.QueryDeletedOption(c.DeletedFilter.ValueString())
		args.DeletedFilter = &v
	}
	if !c.QueryOrder.IsNull() {
		v := build.BuildQueryOrder(c.QueryOrder.ValueString())
		args.QueryOrder = &v
	}
	if !c.MaxBuildsPerDefinition.IsNull() {
		args.MaxBuildsPerDefinition = converter.Int(int(c.MaxBuildsPerDefinition.ValueInt64()))
	}
	return args, diags
}

func buildsOptString(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return converter.String(v.ValueString())
}

// buildsIntSet returns the set's values in ascending order, so the request does not depend on set order.
func buildsIntSet(ctx context.Context, s types.Set, diags *diag.Diagnostics) *[]int {
	if s.IsNull() || s.IsUnknown() {
		return nil
	}
	var values []int64
	diags.Append(s.ElementsAs(ctx, &values, false)...)
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	out := make([]int, len(values))
	for i, v := range values {
		out[i] = int(v)
	}
	return &out
}

func buildsOptTime(attr string, v types.String, diags *diag.Diagnostics) *azuredevops.Time {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	t, err := time.Parse(time.RFC3339, v.ValueString())
	if err != nil {
		diags.AddError("Invalid "+attr, fmt.Sprintf("%s must be an RFC 3339 timestamp, got %q: %v", attr, v.ValueString(), err))
		return nil
	}
	return &azuredevops.Time{Time: t}
}
