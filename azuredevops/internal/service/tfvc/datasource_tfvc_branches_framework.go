package tfvc

// datasource_tfvc_branches_framework.go — terraform-plugin-framework
// implementation of the betterado_tfvc_branches data source: the TFVC branch
// objects of an organisation or project.

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*BranchesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BranchesDataSource)(nil)
)

// BranchesDataSource is the data source for betterado_tfvc_branches.
type BranchesDataSource struct {
	client *client.AggregatedClient
}

// NewBranchesDataSource returns the TFVC branches data source.
func NewBranchesDataSource() datasource.DataSource { return &BranchesDataSource{} }

type tfvcBranchesDSModel struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	ScopePath      types.String `tfsdk:"scope_path"`
	IncludeParent  types.Bool   `tfsdk:"include_parent"`
	IncludeChild   types.Bool   `tfsdk:"include_children"`
	IncludeDeleted types.Bool   `tfsdk:"include_deleted"`
	Branches       types.List   `tfsdk:"branches"`
}

// tfvcBranchItemTypes is the attribute type of one listed branch.
var tfvcBranchItemTypes = map[string]attr.Type{
	"path":                 types.StringType,
	"description":          types.StringType,
	"is_deleted":           types.BoolType,
	"created_date":         types.StringType,
	"owner":                types.ObjectType{AttrTypes: tfvcIdentityTypes},
	"mappings":             types.ListType{ElemType: types.ObjectType{AttrTypes: tfvcMappingTypes}},
	"parent_path":          types.StringType,
	"related_branch_paths": types.ListType{ElemType: types.StringType},
	"child_paths":          types.ListType{ElemType: types.StringType},
}

func (d *BranchesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tfvc_branches"
}

func tfvcDSComputedString(desc string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: desc}
}

func tfvcIdentityDSAttribute(desc string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:    true,
		Description: desc,
		Attributes: map[string]schema.Attribute{
			"display_name": tfvcDSComputedString("The display name of the identity."),
			"id":           tfvcDSComputedString("The identifier of the identity."),
			"unique_name":  tfvcDSComputedString("The unique name of the identity."),
		},
	}
}

func (d *BranchesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the Team Foundation Version Control (TFVC) branch objects of an organisation or a project. A Git project has none, and a TFVC project needs the `Tfvc` version control type.",
		Attributes: map[string]schema.Attribute{
			"id": tfvcDSComputedString("The identifier of the data source: the project and scope path looked up."),
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The project ID or name to list the branches of. Omit for the whole organisation.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"scope_path": schema.StringAttribute{
				Optional:    true,
				Description: "List the branch hierarchies below this server path, for example `$/MyProject`. The listing then carries references only: no mappings, parent or children, and `include_parent` and `include_children` do not apply.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.ConflictsWith(path.MatchRoot("include_parent"), path.MatchRoot("include_children")),
				},
			},
			"include_parent": schema.BoolAttribute{
				Optional:    true,
				Description: "Return the parent branch of each branch. Default `false`.",
			},
			"include_children": schema.BoolAttribute{
				Optional:    true,
				Description: "Return the child branches of each root branch. Default `false`.",
			},
			"include_deleted": schema.BoolAttribute{
				Optional:    true,
				Description: "Return deleted branches as well. Default `false`.",
			},
			"branches": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The branches found, sorted by path.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"path":         tfvcDSComputedString("The server path of the branch."),
						"description":  tfvcDSComputedString("The description of the branch."),
						"is_deleted":   schema.BoolAttribute{Computed: true, Description: "Whether the branch is deleted."},
						"created_date": tfvcDSComputedString("When the branch was created, RFC 3339."),
						"owner":        tfvcIdentityDSAttribute("The owner of the branch."),
						"mappings": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The branch mappings.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"server_item": tfvcDSComputedString("The server item of the mapping."),
									"depth":       tfvcDSComputedString("The depth of the mapping."),
									"type":        tfvcDSComputedString("The type of the mapping."),
								},
							},
						},
						"parent_path":          tfvcDSComputedString("The path of the parent branch, when the service returned one."),
						"related_branch_paths": schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The paths of the related branches."},
						"child_paths":          schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The paths of the child branches, when `include_children` is set."},
					},
				},
			},
		},
	}
}

func (d *BranchesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	agg, diags := tfvcClientFrom(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = agg
}

func (d *BranchesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.TfvcClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_tfvc_branches data source Read: provider client not configured")
		return
	}
	var model tfvcBranchesDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var project *string
	if !model.ProjectID.IsNull() {
		v := model.ProjectID.ValueString()
		project = &v
	}
	includeDeleted := tfvcOptionalBool(model.IncludeDeleted)

	var views []tfvcBranchView
	if !model.ScopePath.IsNull() {
		scope := model.ScopePath.ValueString()
		refs, err := d.client.TfvcClient.GetBranchRefs(ctx, tfvc.GetBranchRefsArgs{ScopePath: &scope, Project: project, IncludeDeleted: includeDeleted})
		if err != nil {
			resp.Diagnostics.AddError("Error listing TFVC branches", err.Error())
			return
		}
		if refs != nil {
			for i := range *refs {
				view, diags := tfvcFlattenBranchRef(&(*refs)[i])
				resp.Diagnostics.Append(diags...)
				views = append(views, view)
			}
		}
	} else {
		branches, err := d.client.TfvcClient.GetBranches(ctx, tfvc.GetBranchesArgs{
			Project: project, IncludeParent: tfvcOptionalBool(model.IncludeParent),
			IncludeChildren: tfvcOptionalBool(model.IncludeChild), IncludeDeleted: includeDeleted,
		})
		if err != nil {
			resp.Diagnostics.AddError("Error listing TFVC branches", err.Error())
			return
		}
		if branches != nil {
			for i := range *branches {
				view, diags := tfvcFlattenBranch(&(*branches)[i])
				resp.Diagnostics.Append(diags...)
				views = append(views, view)
			}
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	list, diags := tfvcBranchViewsToList(views)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(tfvcBranchesDSID(model))
	model.Branches = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// tfvcOptionalBool returns a pointer to the value, nil when it is not configured.
func tfvcOptionalBool(b types.Bool) *bool {
	if b.IsNull() || b.IsUnknown() {
		return nil
	}
	v := b.ValueBool()
	return &v
}

// tfvcBranchesDSID names what the data source looked up.
func tfvcBranchesDSID(m tfvcBranchesDSModel) string {
	id := "all"
	if !m.ProjectID.IsNull() {
		id = m.ProjectID.ValueString()
	}
	if !m.ScopePath.IsNull() {
		id += ":" + m.ScopePath.ValueString()
	}
	return id
}

// tfvcBranchViewsToList sorts the views by path and builds the list value.
func tfvcBranchViewsToList(views []tfvcBranchView) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	sort.SliceStable(views, func(i, j int) bool { return views[i].Path.ValueString() < views[j].Path.ValueString() })
	values := make([]attr.Value, 0, len(views))
	for _, v := range views {
		obj, d := types.ObjectValue(tfvcBranchItemTypes, map[string]attr.Value{
			"path":                 v.Path,
			"description":          v.Description,
			"is_deleted":           v.IsDeleted,
			"created_date":         v.CreatedDate,
			"owner":                v.Owner,
			"mappings":             v.Mappings,
			"parent_path":          v.ParentPath,
			"related_branch_paths": v.RelatedBranches,
			"child_paths":          v.ChildPaths,
		})
		diags.Append(d...)
		values = append(values, obj)
	}
	list, d := types.ListValue(types.ObjectType{AttrTypes: tfvcBranchItemTypes}, values)
	diags.Append(d...)
	return list, diags
}
