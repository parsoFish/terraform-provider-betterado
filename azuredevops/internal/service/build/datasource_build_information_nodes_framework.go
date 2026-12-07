package build

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/buildrunextras"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildInformationNodesDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildInformationNodesDataSource{}
)

// BuildInformationNodesDataSource is the framework data source for betterado_build_information_nodes.
// It reads the information nodes of one build (GET .../builds/{buildId}/Details), the records the
// summary page of a run is made from.
type BuildInformationNodesDataSource struct {
	client *client.AggregatedClient
}

// NewBuildInformationNodesDataSource returns a new framework datasource.DataSource for betterado_build_information_nodes.
func NewBuildInformationNodesDataSource() datasource.DataSource {
	return &BuildInformationNodesDataSource{}
}

type buildInformationNodesModel struct {
	ID        types.String                   `tfsdk:"id"`
	ProjectID types.String                   `tfsdk:"project_id"`
	BuildID   types.Int64                    `tfsdk:"build_id"`
	Nodes     []buildInformationNodesNodeRow `tfsdk:"nodes"`
}

type buildInformationNodesNodeRow struct {
	NodeID           types.Int64  `tfsdk:"node_id"`
	ParentID         types.Int64  `tfsdk:"parent_id"`
	Type             types.String `tfsdk:"type"`
	Fields           types.Map    `tfsdk:"fields"`
	LastModifiedBy   types.String `tfsdk:"last_modified_by"`
	LastModifiedDate types.String `tfsdk:"last_modified_date"`
}

func (d *BuildInformationNodesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_information_nodes"
}

func (d *BuildInformationNodesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the information nodes of a build (pipeline run): the structured records, such as summary sections, " +
			"that tasks and the service attach to the run.",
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
			"nodes": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The information nodes of the build, empty when it has none.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"node_id":            schema.Int64Attribute{Computed: true, Description: "The ID of the node."},
						"parent_id":          schema.Int64Attribute{Computed: true, Description: "The ID of the parent node; null for a root node."},
						"type":               schema.StringAttribute{Computed: true, Description: "The type of the node, for example `CustomSummaryInformation`."},
						"fields":             schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The fields of the node."},
						"last_modified_by":   schema.StringAttribute{Computed: true, Description: "The process or person that last modified the node."},
						"last_modified_date": schema.StringAttribute{Computed: true, Description: "When the node was last modified (RFC 3339)."},
					},
				},
			},
		},
	}
}

func (d *BuildInformationNodesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := build05Client(req.ProviderData, "betterado_build_information_nodes")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *BuildInformationNodesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.BuildRunExtrasClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_information_nodes Read: provider client not configured")
		return
	}
	var model buildInformationNodesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	buildID := int(model.BuildID.ValueInt64())
	list, err := d.client.BuildRunExtrasClient.GetInformationNodes(ctx, buildrunextras.GetInformationNodesArgs{
		Project: converter.String(project),
		BuildID: converter.Int(buildID),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Build not found", fmt.Sprintf("Build %d in project %q was not found: %s", buildID, project, err))
			return
		}
		resp.Diagnostics.AddError("Error reading build information nodes", err.Error())
		return
	}

	var nodes []build.InformationNode
	if list != nil {
		nodes = *list
	}
	rows, diags := buildInformationNodesFlatten(nodes)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%d", project, buildID))
	model.Nodes = rows
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// buildInformationNodesFlatten maps the nodes to schema rows; it never returns a nil slice.
func buildInformationNodesFlatten(nodes []build.InformationNode) ([]buildInformationNodesNodeRow, diag.Diagnostics) {
	var diags diag.Diagnostics
	rows := make([]buildInformationNodesNodeRow, 0, len(nodes))
	for _, n := range nodes {
		fields, d := build05StringMap(n.Fields)
		diags.Append(d...)
		rows = append(rows, buildInformationNodesNodeRow{
			NodeID:           build05Int64(n.NodeId),
			ParentID:         build05Int64(n.ParentId),
			Type:             types.StringPointerValue(n.Type),
			Fields:           fields,
			LastModifiedBy:   types.StringPointerValue(n.LastModifiedBy),
			LastModifiedDate: build05Time(n.LastModifiedDate),
		})
	}
	return rows, diags
}
