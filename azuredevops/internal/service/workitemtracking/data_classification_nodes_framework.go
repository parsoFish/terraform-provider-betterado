package workitemtracking

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ClassificationNodesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ClassificationNodesDataSource)(nil)
)

// ClassificationNodesDataSource is the framework implementation of the betterado_classification_nodes data source.
type ClassificationNodesDataSource struct {
	client *client.AggregatedClient
}

// NewClassificationNodesDataSource returns a new datasource.DataSource for betterado_classification_nodes.
func NewClassificationNodesDataSource() datasource.DataSource {
	return &ClassificationNodesDataSource{}
}

// classificationNodesDataModel is the model of the betterado_classification_nodes data source.
type classificationNodesDataModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Ids         types.Set    `tfsdk:"ids"`
	Depth       types.Int64  `tfsdk:"depth"`
	ErrorPolicy types.String `tfsdk:"error_policy"`
	Nodes       types.List   `tfsdk:"nodes"`
}

// classificationNodesNodeAttrTypes is the attribute type map of one element of `nodes`.
var classificationNodesNodeAttrTypes = map[string]attr.Type{
	"id":             types.Int64Type,
	"identifier":     types.StringType,
	"name":           types.StringType,
	"structure_type": types.StringType,
	"path":           types.StringType,
	"has_children":   types.BoolType,
}

func (d *ClassificationNodesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_classification_nodes"
}

func (d *ClassificationNodesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads classification nodes (areas and iterations) of an Azure DevOps project: the project's two root nodes, " +
			"or the nodes with the given integer IDs. Use `betterado_area` and `betterado_iteration` to read one node by path.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source: the project ID.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"ids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.Int64Type,
				Description: "The integer IDs of the nodes to read. When unset, the project's root nodes (its area and its iteration root) are read.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueInt64sAre(int64validator.AtLeast(1)),
				},
			},
			"depth": schema.Int64Attribute{
				Optional:    true,
				Description: "How many levels of descendants to include below each node read. When unset, the service returns the nodes' first level of children for the roots and none for nodes read by ID.",
				Validators: []validator.Int64{
					int64validator.AtLeast(0),
				},
			},
			"error_policy": schema.StringAttribute{
				Optional:    true,
				Description: "What to do with an ID that is not a node of the project: `fail` (the default) or `omit`. Only with `ids`.",
				Validators: []validator.String{
					stringvalidator.OneOf(
						string(workitemtracking.ClassificationNodesErrorPolicyValues.Fail),
						string(workitemtracking.ClassificationNodesErrorPolicyValues.Omit),
					),
					stringvalidator.AlsoRequires(path.MatchRoot("ids")),
				},
			},
			"nodes": schema.ListNestedAttribute{
				Computed: true,
				Description: "The nodes read, each followed by its descendants down to `depth`, depth first. " +
					"The tree is conveyed by `path`.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":             schema.Int64Attribute{Computed: true, Description: "The integer ID of the node."},
						"identifier":     schema.StringAttribute{Computed: true, Description: "The GUID of the node."},
						"name":           schema.StringAttribute{Computed: true, Description: "The name of the node."},
						"structure_type": schema.StringAttribute{Computed: true, Description: "`area` or `iteration`."},
						"path":           schema.StringAttribute{Computed: true, Description: "The path of the node below its root, with forward slashes and a leading slash; `/` for a root node."},
						"has_children":   schema.BoolAttribute{Computed: true, Description: "Whether the node has child nodes."},
					},
				},
			},
		},
	}
}

func (d *ClassificationNodesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := witMiscClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *ClassificationNodesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_classification_nodes data source Read: provider client not configured")
		return
	}
	var model classificationNodesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := model.ProjectID.ValueString()
	var depth *int
	if !model.Depth.IsNull() && !model.Depth.IsUnknown() {
		depth = converter.Int(int(model.Depth.ValueInt64()))
	}

	var nodes *[]workitemtracking.WorkItemClassificationNode
	var err error
	if model.Ids.IsNull() || model.Ids.IsUnknown() {
		nodes, err = d.client.WorkItemTrackingClient.GetRootNodes(ctx, workitemtracking.GetRootNodesArgs{Project: &project, Depth: depth})
		if err != nil {
			resp.Diagnostics.AddError("Error reading classification root nodes", fmt.Sprintf("GetRootNodes(%s): %v", project, err))
			return
		}
	} else {
		var ids []int64
		resp.Diagnostics.Append(model.Ids.ElementsAs(ctx, &ids, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		intIDs := make([]int, 0, len(ids))
		for _, id := range ids {
			intIDs = append(intIDs, int(id))
		}
		args := workitemtracking.GetClassificationNodesArgs{Project: &project, Ids: &intIDs, Depth: depth}
		if !model.ErrorPolicy.IsNull() && !model.ErrorPolicy.IsUnknown() {
			policy := workitemtracking.ClassificationNodesErrorPolicy(model.ErrorPolicy.ValueString())
			args.ErrorPolicy = &policy
		}
		nodes, err = d.client.WorkItemTrackingClient.GetClassificationNodes(ctx, args)
		if err != nil {
			resp.Diagnostics.AddError("Error reading classification nodes", fmt.Sprintf("GetClassificationNodes(%s, %v): %v", project, intIDs, err))
			return
		}
	}

	list, diags := classificationNodesFlatten(nodes)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(project)
	model.Nodes = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// classificationNodesFlatten lists every node of the trees, depth first.
func classificationNodesFlatten(roots *[]workitemtracking.WorkItemClassificationNode) (types.List, diag.Diagnostics) {
	objType := types.ObjectType{AttrTypes: classificationNodesNodeAttrTypes}
	var diags diag.Diagnostics
	items := []attr.Value{}
	var walk func(nodes *[]workitemtracking.WorkItemClassificationNode)
	walk = func(nodes *[]workitemtracking.WorkItemClassificationNode) {
		if nodes == nil {
			return
		}
		for i := range *nodes {
			n := &(*nodes)[i]
			// With errorPolicy=omit the service answers null for an id it does not know.
			if n.Id == nil && n.Identifier == nil {
				continue
			}
			obj, objDiags := classificationNodesObject(n)
			diags.Append(objDiags...)
			items = append(items, obj)
			walk(n.Children)
		}
	}
	walk(roots)
	list, listDiags := types.ListValue(objType, items)
	diags.Append(listDiags...)
	return list, diags
}

func classificationNodesObject(n *workitemtracking.WorkItemClassificationNode) (types.Object, diag.Diagnostics) {
	id := types.Int64Null()
	if n.Id != nil {
		id = types.Int64Value(int64(*n.Id))
	}
	identifier := types.StringNull()
	if n.Identifier != nil {
		identifier = types.StringValue(n.Identifier.String())
	}
	structure := types.StringNull()
	if n.StructureType != nil {
		structure = types.StringValue(string(*n.StructureType))
	}
	return types.ObjectValue(classificationNodesNodeAttrTypes, map[string]attr.Value{
		"id":             id,
		"identifier":     identifier,
		"name":           types.StringPointerValue(n.Name),
		"structure_type": structure,
		"path":           types.StringValue(classificationNodesRelativePath(n.Path)),
		"has_children":   types.BoolValue(converter.ToBool(n.HasChildren, false)),
	})
}

// classificationNodesRelativePath turns an API node path ("\Project\Area\Team\Sub")
// into the provider's path form: forward slashes, project and structure
// segments dropped, a leading slash ("/Team/Sub"; "/" for a root node).
func classificationNodesRelativePath(apiPath *string) string {
	if apiPath == nil {
		return "/"
	}
	segments := strings.Split(strings.Trim(strings.ReplaceAll(*apiPath, "\\", "/"), "/"), "/")
	if len(segments) <= 2 {
		return "/"
	}
	return "/" + strings.Join(segments[2:], "/")
}
