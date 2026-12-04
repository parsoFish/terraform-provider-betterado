package workitemtracking

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*WorkItemArtifactLinkTypesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*WorkItemArtifactLinkTypesDataSource)(nil)
)

// workItemArtifactLinkTypesID is the ID of the data source: the list is organisation-wide, so there is nothing to key it by.
const workItemArtifactLinkTypesID = "artifact-link-types"

// WorkItemArtifactLinkTypesDataSource is the framework implementation of the betterado_workitem_artifact_link_types data source.
type WorkItemArtifactLinkTypesDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemArtifactLinkTypesDataSource returns a new datasource.DataSource for betterado_workitem_artifact_link_types.
func NewWorkItemArtifactLinkTypesDataSource() datasource.DataSource {
	return &WorkItemArtifactLinkTypesDataSource{}
}

// workItemArtifactLinkTypesModel is the model of the betterado_workitem_artifact_link_types data source.
type workItemArtifactLinkTypesModel struct {
	ID        types.String `tfsdk:"id"`
	LinkTypes types.List   `tfsdk:"link_types"`
}

// workItemArtifactLinkTypeAttrTypes is the attribute type map of one element of `link_types`.
var workItemArtifactLinkTypeAttrTypes = map[string]attr.Type{
	"link_type":     types.StringType,
	"artifact_type": types.StringType,
	"tool_type":     types.StringType,
}

func (d *WorkItemArtifactLinkTypesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_artifact_link_types"
}

func (d *WorkItemArtifactLinkTypesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the outbound artifact link types of Azure DevOps work item tracking: the kinds of artifact (a commit, a build, a pull request, a wiki page) a work item can link to.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source.",
			},
			"link_types": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The artifact link types, in the order the service lists them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"link_type":     schema.StringAttribute{Computed: true, Description: "The outbound link type, for example `Fixed in Commit`."},
						"artifact_type": schema.StringAttribute{Computed: true, Description: "The type of the artifact the link targets, for example `Commit`."},
						"tool_type":     schema.StringAttribute{Computed: true, Description: "The tool that owns the artifact, for example `Git`."},
					},
				},
			},
		},
	}
}

func (d *WorkItemArtifactLinkTypesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := witMiscClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *WorkItemArtifactLinkTypesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitem_artifact_link_types data source Read: provider client not configured")
		return
	}
	linkTypes, err := d.client.WorkItemTrackingClient.GetWorkArtifactLinkTypes(ctx, workitemtracking.GetWorkArtifactLinkTypesArgs{})
	if err != nil {
		resp.Diagnostics.AddError("Error reading work item artifact link types", fmt.Sprintf("GetWorkArtifactLinkTypes: %v", err))
		return
	}

	items := []attr.Value{}
	if linkTypes != nil {
		for _, lt := range *linkTypes {
			obj, diags := types.ObjectValue(workItemArtifactLinkTypeAttrTypes, map[string]attr.Value{
				"link_type":     types.StringPointerValue(lt.LinkType),
				"artifact_type": types.StringPointerValue(lt.ArtifactType),
				"tool_type":     types.StringPointerValue(lt.ToolType),
			})
			resp.Diagnostics.Append(diags...)
			items = append(items, obj)
		}
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: workItemArtifactLinkTypeAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &workItemArtifactLinkTypesModel{
		ID:        types.StringValue(workItemArtifactLinkTypesID),
		LinkTypes: list,
	})...)
}
