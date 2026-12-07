package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseruntimereads"
)

var (
	_ datasource.DataSource              = &releaseIssuesDataSource{}
	_ datasource.DataSourceWithConfigure = &releaseIssuesDataSource{}
)

// releaseIssuesDataSource is the data source betterado_release_issues: the issues the release
// triggers recorded for one build.
type releaseIssuesDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseIssuesDataSource returns a new framework data source for betterado_release_issues.
func NewReleaseIssuesDataSource() datasource.DataSource {
	return &releaseIssuesDataSource{}
}

type releaseIssueModel struct {
	IssueType types.String `tfsdk:"issue_type"`
	Message   types.String `tfsdk:"message"`
	Data      types.Map    `tfsdk:"data"`
}

type releaseIssuesDataModel struct {
	ID        types.String        `tfsdk:"id"`
	ProjectID types.String        `tfsdk:"project_id"`
	BuildID   types.Int64         `tfsdk:"build_id"`
	Issues    []releaseIssueModel `tfsdk:"issues"`
}

func (d *releaseIssuesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_issues"
}

func (d *releaseIssuesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the issues the release triggers recorded for a build, for example why a continuous " +
			"deployment trigger did not create a release. The list is empty for a build without issues.",
		Attributes: map[string]schema.Attribute{
			"id":         releaseRuntimeIDAttribute(),
			"project_id": releaseRuntimeProjectIDAttribute(),
			"build_id":   releaseRuntimeRequiredIDAttribute("The numeric ID of the build."),
			"issues": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The issues recorded for the build, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"issue_type": releaseRuntimeComputedString("The type of the issue, for example error, warning or info."),
						"message":    releaseRuntimeComputedString("The message of the issue."),
						"data": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The data the service attached to the issue.",
						},
					},
				},
			},
		},
	}
}

func (d *releaseIssuesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseRuntimeConfigure(req.ProviderData, &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *releaseIssuesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.ReleaseRuntimeReadsClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_issues data source Read: provider client not configured")
		return
	}

	var model releaseIssuesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	buildID := int(model.BuildID.ValueInt64())
	issues, err := d.client.ReleaseRuntimeReadsClient.GetBuildIssues(ctx, releaseruntimereads.GetBuildIssuesArgs{
		Project: &projectID,
		BuildId: &buildID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the release issues of build %d (project: %s): %+v", buildID, projectID, err))
		return
	}

	items := make([]releaseIssueModel, 0)
	if issues != nil {
		for _, issue := range *issues {
			elements := map[string]attr.Value{}
			if issue.Data != nil {
				for k, v := range *issue.Data {
					elements[k] = types.StringValue(v)
				}
			}
			data, diags := types.MapValue(types.StringType, elements)
			resp.Diagnostics.Append(diags...)
			items = append(items, releaseIssueModel{
				IssueType: types.StringValue(converter.ToString(issue.IssueType, "")),
				Message:   types.StringValue(converter.ToString(issue.Message, "")),
				Data:      data,
			})
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	model.Issues = items
	model.ID = types.StringValue(fmt.Sprintf("release-issues-%s-%d", projectID, buildID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
