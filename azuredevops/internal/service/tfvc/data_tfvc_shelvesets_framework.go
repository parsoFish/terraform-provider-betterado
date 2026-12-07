package tfvc

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// tfvcShelvesetsMaxChanges is the most changes_per_shelveset may ask for.
const tfvcShelvesetsMaxChanges = 5000

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &tfvcShelvesetsDataSource{}
	_ datasource.DataSourceWithConfigure = &tfvcShelvesetsDataSource{}
)

// NewTfvcShelvesetsDataSource returns the betterado_tfvc_shelvesets data source.
func NewTfvcShelvesetsDataSource() datasource.DataSource {
	return &tfvcShelvesetsDataSource{}
}

type tfvcShelvesetsDataSource struct {
	client *client.AggregatedClient
}

type tfvcShelvesetsModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	Owner               types.String `tfsdk:"owner"`
	MaxResults          types.Int64  `tfsdk:"max_results"`
	MaxCommentLength    types.Int64  `tfsdk:"max_comment_length"`
	ChangesPerShelveset types.Int64  `tfsdk:"changes_per_shelveset"`
	IncludeWorkItems    types.Bool   `tfsdk:"include_work_items"`
	Shelvesets          types.List   `tfsdk:"shelvesets"`
}

var (
	tfvcShelvesetChangeAttrTypes = map[string]attr.Type{
		"change_type":     types.StringType,
		"path":            types.StringType,
		"pending_version": types.Int64Type,
	}
	tfvcShelvesetWorkItemAttrTypes = map[string]attr.Type{
		"id":             types.Int64Type,
		"title":          types.StringType,
		"state":          types.StringType,
		"work_item_type": types.StringType,
		"assigned_to":    types.StringType,
	}
	tfvcShelvesetAttrTypes = map[string]attr.Type{
		"shelveset_id":      types.StringType,
		"name":              types.StringType,
		"owner":             types.ObjectType{AttrTypes: tfvcIdentityAttrTypes},
		"comment":           types.StringType,
		"comment_truncated": types.BoolType,
		"created_date":      types.StringType,
		"changes":           types.ListType{ElemType: types.ObjectType{AttrTypes: tfvcShelvesetChangeAttrTypes}},
		"work_items":        types.ListType{ElemType: types.ObjectType{AttrTypes: tfvcShelvesetWorkItemAttrTypes}},
	}
)

func (d *tfvcShelvesetsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tfvc_shelvesets"
}

func (d *tfvcShelvesetsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the shelvesets of a Team Foundation Version Control (TFVC) organisation: sets of pending changes " +
			"a user parked on the server. Shelvesets belong to the organisation, not to a project, and the service offers them for reading only.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "Always `shelvesets`."},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "Only the shelvesets with this name.",
				Validators:  tfvcNonEmpty(),
			},
			"owner": schema.StringAttribute{
				Optional:    true,
				Description: "Only the shelvesets of this owner (a name or an ID).",
				Validators:  tfvcNonEmpty(),
			},
			"max_results": schema.Int64Attribute{
				Optional:    true,
				Description: fmt.Sprintf("The most shelvesets to read. Defaults to %d.", tfvcDefaultMax),
				Validators:  []validator.Int64{int64validator.Between(1, tfvcMaxResults)},
			},
			"max_comment_length": schema.Int64Attribute{
				Optional:    true,
				Description: "Cut each comment to this many characters; `comment_truncated` says when it was cut.",
				Validators:  []validator.Int64{int64validator.Between(1, tfvcChangesetsMaxComment)},
			},
			"changes_per_shelveset": schema.Int64Attribute{
				Optional: true,
				Description: "Read up to this many changes of each shelveset. It costs one request per shelveset. Without it `changes` is empty, " +
					"and a shelveset with more changes lists only this many.",
				Validators: []validator.Int64{int64validator.Between(1, tfvcShelvesetsMaxChanges)},
			},
			"include_work_items": schema.BoolAttribute{
				Optional:    true,
				Description: "Read the work items each shelveset is associated with. It costs one request per shelveset. Without it `work_items` is empty.",
			},
			"shelvesets": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The shelvesets that match.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"shelveset_id":      schema.StringAttribute{Computed: true, Description: "The ID of the shelveset (`<name>;<owner id>`)."},
						"name":              schema.StringAttribute{Computed: true, Description: "The name of the shelveset."},
						"comment":           schema.StringAttribute{Computed: true, Description: "The comment of the shelveset."},
						"comment_truncated": schema.BoolAttribute{Computed: true, Description: "Whether `comment` was cut short."},
						"created_date":      schema.StringAttribute{Computed: true, Description: "When the shelveset was created (RFC 3339)."},
						"owner": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The identity that owns the shelveset.",
							Attributes: map[string]schema.Attribute{
								"id":           schema.StringAttribute{Computed: true, Description: "The ID of the identity."},
								"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity."},
								"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in name) of the identity."},
							},
						},
						"changes": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The changes the shelveset holds; empty unless `changes_per_shelveset` is set.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"change_type":     schema.StringAttribute{Computed: true, Description: "The kind of change, such as `add`, `edit` or `delete`."},
									"path":            schema.StringAttribute{Computed: true, Description: "The server path of the item the change is made to."},
									"pending_version": schema.Int64Attribute{Computed: true, Description: "The changeset the change was pended against."},
								},
							},
						},
						"work_items": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The work items associated with the shelveset; empty unless `include_work_items` is set.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"id":             schema.Int64Attribute{Computed: true, Description: "The ID of the work item."},
									"title":          schema.StringAttribute{Computed: true, Description: "The title of the work item."},
									"state":          schema.StringAttribute{Computed: true, Description: "The state of the work item."},
									"work_item_type": schema.StringAttribute{Computed: true, Description: "The type of the work item."},
									"assigned_to":    schema.StringAttribute{Computed: true, Description: "Who the work item is assigned to."},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *tfvcShelvesetsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = tfvcConfigure(req.ProviderData, &resp.Diagnostics)
}

// shelvesets reads the shelvesets the configuration asks for.
func (d *tfvcShelvesetsDataSource) shelvesets(ctx context.Context, config tfvcShelvesetsModel) ([]git.TfvcShelvesetRef, error) {
	request := &git.TfvcShelvesetRequestData{
		Name:             tfvcOptionalString(config.Name),
		Owner:            tfvcOptionalString(config.Owner),
		MaxCommentLength: tfvcOptionalInt(config.MaxCommentLength),
	}
	limit := tfvcMaxLimit(config.MaxResults)
	shelvesets := make([]git.TfvcShelvesetRef, 0)
	for len(shelvesets) < limit {
		top := min(tfvcPageSize, limit-len(shelvesets))
		found, err := d.client.TfvcClient.GetShelvesets(ctx, tfvc.GetShelvesetsArgs{
			RequestData: request,
			Skip:        converter.Int(len(shelvesets)),
			Top:         converter.Int(top),
		})
		if err != nil {
			return nil, err
		}
		if found == nil {
			break
		}
		shelvesets = append(shelvesets, *found...)
		if len(*found) < top {
			break
		}
	}
	return shelvesets, nil
}

// tfvcChangePath is the server path of the item of a change; the service sends the item as a JSON object.
func tfvcChangePath(change git.TfvcChange) *string {
	item, ok := change.Item.(map[string]interface{})
	if !ok {
		return nil
	}
	p, ok := item["path"].(string)
	if !ok {
		return nil
	}
	return &p
}

// changes reads the changes of one shelveset.
func (d *tfvcShelvesetsDataSource) changes(ctx context.Context, config tfvcShelvesetsModel, id string, diags *diag.Diagnostics) types.List {
	elem := types.ObjectType{AttrTypes: tfvcShelvesetChangeAttrTypes}
	empty, _ := types.ListValue(elem, []attr.Value{})
	if config.ChangesPerShelveset.IsNull() || id == "" {
		return empty
	}
	found, err := d.client.TfvcClient.GetShelvesetChanges(ctx, tfvc.GetShelvesetChangesArgs{
		ShelvesetId: &id,
		Top:         tfvcOptionalInt(config.ChangesPerShelveset),
	})
	if err != nil {
		diags.AddError("Error reading TFVC shelveset changes", fmt.Sprintf("Reading the changes of shelveset %s: %v", id, err))
		return empty
	}
	items := make([]attr.Value, 0)
	if found != nil {
		for _, change := range *found {
			var changeType *string
			if change.ChangeType != nil {
				s := string(*change.ChangeType)
				changeType = &s
			}
			obj, d2 := types.ObjectValue(tfvcShelvesetChangeAttrTypes, map[string]attr.Value{
				"change_type":     tfvcString(changeType),
				"path":            tfvcString(tfvcChangePath(change)),
				"pending_version": tfvcInt64(change.PendingVersion),
			})
			diags.Append(d2...)
			items = append(items, obj)
		}
	}
	list, d2 := types.ListValue(elem, items)
	diags.Append(d2...)
	return list
}

// workItems reads the work items of one shelveset.
func (d *tfvcShelvesetsDataSource) workItems(ctx context.Context, config tfvcShelvesetsModel, id string, diags *diag.Diagnostics) types.List {
	elem := types.ObjectType{AttrTypes: tfvcShelvesetWorkItemAttrTypes}
	empty, _ := types.ListValue(elem, []attr.Value{})
	if !config.IncludeWorkItems.ValueBool() || id == "" {
		return empty
	}
	found, err := d.client.TfvcClient.GetShelvesetWorkItems(ctx, tfvc.GetShelvesetWorkItemsArgs{ShelvesetId: &id})
	if err != nil {
		diags.AddError("Error reading TFVC shelveset work items", fmt.Sprintf("Reading the work items of shelveset %s: %v", id, err))
		return empty
	}
	items := make([]attr.Value, 0)
	if found != nil {
		for _, w := range *found {
			obj, d2 := types.ObjectValue(tfvcShelvesetWorkItemAttrTypes, map[string]attr.Value{
				"id":             tfvcInt64(w.Id),
				"title":          tfvcString(w.Title),
				"state":          tfvcString(w.State),
				"work_item_type": tfvcString(w.WorkItemType),
				"assigned_to":    tfvcString(w.AssignedTo),
			})
			diags.Append(d2...)
			items = append(items, obj)
		}
	}
	list, d2 := types.ListValue(elem, items)
	diags.Append(d2...)
	return list
}

func (d *tfvcShelvesetsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config tfvcShelvesetsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := d.shelvesets(ctx, config)
	if err != nil {
		resp.Diagnostics.AddError("Error reading TFVC shelvesets", fmt.Sprintf("Reading the shelvesets: %v", err))
		return
	}

	shelvesets := make([]attr.Value, 0, len(found))
	for _, s := range found {
		id := converter.ToString(s.Id, "")
		obj, diags := types.ObjectValue(tfvcShelvesetAttrTypes, map[string]attr.Value{
			"shelveset_id":      tfvcString(s.Id),
			"name":              tfvcString(s.Name),
			"owner":             tfvcIdentityRef(s.Owner, &resp.Diagnostics),
			"comment":           tfvcString(s.Comment),
			"comment_truncated": tfvcFlag(s.CommentTruncated),
			"created_date":      tfvcTime(s.CreatedDate),
			"changes":           d.changes(ctx, config, id, &resp.Diagnostics),
			"work_items":        d.workItems(ctx, config, id, &resp.Diagnostics),
		})
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		shelvesets = append(shelvesets, obj)
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: tfvcShelvesetAttrTypes}, shelvesets)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.Shelvesets = list
	config.ID = types.StringValue("shelvesets")
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
