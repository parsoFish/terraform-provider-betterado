package tfvc

import (
	"context"
	"fmt"
	"strconv"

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

// tfvcLabelsMaxItems is the most items_per_label may ask for.
const tfvcLabelsMaxItems = 5000

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &tfvcLabelsDataSource{}
	_ datasource.DataSourceWithConfigure = &tfvcLabelsDataSource{}
)

// NewTfvcLabelsDataSource returns the betterado_tfvc_labels data source.
func NewTfvcLabelsDataSource() datasource.DataSource {
	return &tfvcLabelsDataSource{}
}

type tfvcLabelsDataSource struct {
	client *client.AggregatedClient
}

type tfvcLabelsModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	Name            types.String `tfsdk:"name"`
	Owner           types.String `tfsdk:"owner"`
	LabelScope      types.String `tfsdk:"label_scope"`
	ItemLabelFilter types.String `tfsdk:"item_label_filter"`
	MaxResults      types.Int64  `tfsdk:"max_results"`
	ItemsPerLabel   types.Int64  `tfsdk:"items_per_label"`
	Labels          types.List   `tfsdk:"labels"`
}

var tfvcLabelAttrTypes = map[string]attr.Type{
	"label_id":      types.Int64Type,
	"name":          types.StringType,
	"description":   types.StringType,
	"label_scope":   types.StringType,
	"modified_date": types.StringType,
	"owner":         types.ObjectType{AttrTypes: tfvcIdentityAttrTypes},
	"items":         types.ListType{ElemType: types.ObjectType{AttrTypes: tfvcItemChildAttrTypes}},
}

func (d *tfvcLabelsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tfvc_labels"
}

func (d *tfvcLabelsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the labels of a Team Foundation Version Control (TFVC) repository and, on request, the items each label names. " +
			"The service offers labels for reading only.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "`<project_id>/labels`, or `labels` for the whole organisation."},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID or name of the project. Without it the labels of the whole organisation are read.",
				Validators:  tfvcNonEmpty(),
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Description: "Only the labels with this name; `*` matches any characters.",
				Validators:  tfvcNonEmpty(),
			},
			"owner": schema.StringAttribute{
				Optional:    true,
				Description: "Only the labels of this owner (a name or an ID).",
				Validators:  tfvcNonEmpty(),
			},
			"label_scope": schema.StringAttribute{
				Optional:    true,
				Description: "Only the labels of this scope, a server path such as `$/Project`.",
				Validators:  tfvcServerPathValidators(),
			},
			"item_label_filter": schema.StringAttribute{
				Optional:    true,
				Description: "Only the labels that contain this item (a server path).",
				Validators:  tfvcServerPathValidators(),
			},
			"max_results": schema.Int64Attribute{
				Optional:    true,
				Description: fmt.Sprintf("The most labels to read. Defaults to %d.", tfvcDefaultMax),
				Validators:  []validator.Int64{int64validator.Between(1, tfvcMaxResults)},
			},
			"items_per_label": schema.Int64Attribute{
				Optional: true,
				Description: "Read up to this many items of each label. It costs one request per label. Without it `items` is empty, " +
					"and a label with more items lists only this many.",
				Validators: []validator.Int64{int64validator.Between(1, tfvcLabelsMaxItems)},
			},
			"labels": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The labels that match.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"label_id":      schema.Int64Attribute{Computed: true, Description: "The ID of the label."},
						"name":          schema.StringAttribute{Computed: true, Description: "The name of the label."},
						"description":   schema.StringAttribute{Computed: true, Description: "The description of the label."},
						"label_scope":   schema.StringAttribute{Computed: true, Description: "The scope of the label, a server path."},
						"modified_date": schema.StringAttribute{Computed: true, Description: "When the label last changed (RFC 3339)."},
						"owner": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The identity that owns the label.",
							Attributes: map[string]schema.Attribute{
								"id":           schema.StringAttribute{Computed: true, Description: "The ID of the identity."},
								"display_name": schema.StringAttribute{Computed: true, Description: "The display name of the identity."},
								"unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in name) of the identity."},
							},
						},
						"items": schema.ListNestedAttribute{
							Computed:     true,
							Description:  "The items the label names; empty unless `items_per_label` is set.",
							NestedObject: tfvcItemChildNested(),
						},
					},
				},
			},
		},
	}
}

func (d *tfvcLabelsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = tfvcConfigure(req.ProviderData, &resp.Diagnostics)
}

// labels reads the labels the configuration asks for.
func (d *tfvcLabelsDataSource) labels(ctx context.Context, config tfvcLabelsModel) ([]git.TfvcLabelRef, error) {
	request := &git.TfvcLabelRequestData{
		Name:            tfvcOptionalString(config.Name),
		Owner:           tfvcOptionalString(config.Owner),
		LabelScope:      tfvcOptionalString(config.LabelScope),
		ItemLabelFilter: tfvcOptionalString(config.ItemLabelFilter),
	}
	limit := tfvcMaxLimit(config.MaxResults)
	labels := make([]git.TfvcLabelRef, 0)
	for len(labels) < limit {
		top := min(tfvcPageSize, limit-len(labels))
		found, err := d.client.TfvcClient.GetLabels(ctx, tfvc.GetLabelsArgs{
			Project:     tfvcProject(config.ProjectID),
			RequestData: request,
			Skip:        converter.Int(len(labels)),
			Top:         converter.Int(top),
		})
		if err != nil {
			return nil, err
		}
		if found == nil {
			break
		}
		labels = append(labels, *found...)
		if len(*found) < top {
			break
		}
	}
	return labels, nil
}

// items reads the items one label names.
func (d *tfvcLabelsDataSource) items(ctx context.Context, config tfvcLabelsModel, label git.TfvcLabelRef, diags *diag.Diagnostics) types.List {
	elem := types.ObjectType{AttrTypes: tfvcItemChildAttrTypes}
	empty, _ := types.ListValue(elem, []attr.Value{})
	if config.ItemsPerLabel.IsNull() || label.Id == nil {
		return empty
	}
	found, err := d.client.TfvcClient.GetLabelItems(ctx, tfvc.GetLabelItemsArgs{
		LabelId: converter.String(strconv.Itoa(*label.Id)),
		Top:     tfvcOptionalInt(config.ItemsPerLabel),
	})
	if err != nil {
		diags.AddError("Error reading TFVC label items", fmt.Sprintf("Reading the items of label %d: %v", *label.Id, err))
		return empty
	}
	items := make([]attr.Value, 0)
	if found != nil {
		for _, item := range *found {
			items = append(items, tfvcItemChildObject(item, diags))
		}
	}
	list, d2 := types.ListValue(elem, items)
	diags.Append(d2...)
	return list
}

func (d *tfvcLabelsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config tfvcLabelsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := d.labels(ctx, config)
	if err != nil {
		resp.Diagnostics.AddError("Error reading TFVC labels", fmt.Sprintf("Reading the labels: %v", err))
		return
	}

	labels := make([]attr.Value, 0, len(found))
	for _, label := range found {
		obj, diags := types.ObjectValue(tfvcLabelAttrTypes, map[string]attr.Value{
			"label_id":      tfvcInt64(label.Id),
			"name":          tfvcString(label.Name),
			"description":   tfvcString(label.Description),
			"label_scope":   tfvcString(label.LabelScope),
			"modified_date": tfvcTime(label.ModifiedDate),
			"owner":         tfvcIdentityRef(label.Owner, &resp.Diagnostics),
			"items":         d.items(ctx, config, label, &resp.Diagnostics),
		})
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		labels = append(labels, obj)
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: tfvcLabelAttrTypes}, labels)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.Labels = list
	config.ID = types.StringValue(tfvcListID(config.ProjectID, "labels"))
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
