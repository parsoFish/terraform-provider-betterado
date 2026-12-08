package workitemtracking

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*WorkItemTrackingFieldsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*WorkItemTrackingFieldsDataSource)(nil)
)

// WorkItemTrackingFieldsDataSource implements betterado_workitemtracking_fields.
type WorkItemTrackingFieldsDataSource struct {
	client *client.AggregatedClient
}

// NewFieldsDataSource returns a new data source for betterado_workitemtracking_fields.
func NewFieldsDataSource() datasource.DataSource {
	return &WorkItemTrackingFieldsDataSource{}
}

type witFieldsModel struct {
	ID        types.String    `tfsdk:"id"`
	ProjectID types.String    `tfsdk:"project_id"`
	Expand    types.String    `tfsdk:"expand"`
	Fields    []witFieldsItem `tfsdk:"fields"`
}

type witFieldsItem struct {
	Name                types.String `tfsdk:"name"`
	ReferenceName       types.String `tfsdk:"reference_name"`
	Description         types.String `tfsdk:"description"`
	Type                types.String `tfsdk:"type"`
	Usage               types.String `tfsdk:"usage"`
	ReadOnly            types.Bool   `tfsdk:"read_only"`
	CanSortBy           types.Bool   `tfsdk:"can_sort_by"`
	IsDeleted           types.Bool   `tfsdk:"is_deleted"`
	IsIdentity          types.Bool   `tfsdk:"is_identity"`
	IsLocked            types.Bool   `tfsdk:"is_locked"`
	IsPicklist          types.Bool   `tfsdk:"is_picklist"`
	IsPicklistSuggested types.Bool   `tfsdk:"is_picklist_suggested"`
	IsQueryable         types.Bool   `tfsdk:"is_queryable"`
	PicklistID          types.String `tfsdk:"picklist_id"`
	URL                 types.String `tfsdk:"url"`
	SupportedOperations []string     `tfsdk:"supported_operations"`
}

func (d *WorkItemTrackingFieldsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtracking_fields"
}

func (d *WorkItemTrackingFieldsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	flag := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{Computed: true, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Lists the work item fields of the organization, or of one project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The project ID, or `organization` when no project is given.",
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the project. When omitted, the fields of the whole organization are listed.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"expand": schema.StringAttribute{
				Optional: true,
				Description: "What to add to the listing: `none`, `extensionFields` or `includeDeleted` " +
					"(deleted fields).",
				Validators: []validator.String{
					stringvalidator.OneOf(
						string(workitemtracking.GetFieldsExpandValues.None),
						string(workitemtracking.GetFieldsExpandValues.ExtensionFields),
						string(workitemtracking.GetFieldsExpandValues.IncludeDeleted),
					),
				},
			},
			"fields": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The work item fields.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":                  str("The friendly name of the field."),
						"reference_name":        str("The reference name of the field, such as `System.Title`."),
						"description":           str("The description of the field."),
						"type":                  str("The data type of the field."),
						"usage":                 str("How the field is used: `workItem`, `workItemLink`, `tree` or `workItemTypeExtension`."),
						"read_only":             flag("Whether the field is read only."),
						"can_sort_by":           flag("Whether the field can be sorted on in queries."),
						"is_deleted":            flag("Whether the field is deleted."),
						"is_identity":           flag("Whether the field holds an identity."),
						"is_locked":             flag("Whether the field is locked for editing."),
						"is_picklist":           flag("Whether the field takes its values from a picklist."),
						"is_picklist_suggested": flag("Whether the picklist of the field only suggests values."),
						"is_queryable":          flag("Whether the field can be used in queries."),
						"picklist_id":           str("The ID of the picklist of the field, empty when it has none."),
						"url":                   str("The REST URL of the field."),
						"supported_operations": schema.ListAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The reference names of the query operations the field supports.",
						},
					},
				},
			},
		},
	}
}

func (d *WorkItemTrackingFieldsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := witReadConfigure(req, resp); c != nil {
		d.client = c
	}
}

func (d *WorkItemTrackingFieldsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtracking_fields data source Read: provider client not configured")
		return
	}
	var model witFieldsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := workitemtracking.GetWorkItemFieldsArgs{}
	scope := "organization"
	if !model.ProjectID.IsNull() && model.ProjectID.ValueString() != "" {
		p := model.ProjectID.ValueString()
		args.Project = &p
		scope = p
	}
	if !model.Expand.IsNull() && model.Expand.ValueString() != "" {
		e := workitemtracking.GetFieldsExpand(model.Expand.ValueString())
		args.Expand = &e
	}

	fields, err := d.client.WorkItemTrackingClient.GetWorkItemFields(d.client.Ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing work item fields (%s) failed: %+v", scope, err))
		return
	}

	model.ID = types.StringValue(scope)
	model.Fields = witFieldsFlatten(fields)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// witFieldsFlatten converts the SDK fields into the data source items, keeping
// the order the service returned.
func witFieldsFlatten(fields *[]workitemtracking.WorkItemField2) []witFieldsItem {
	items := []witFieldsItem{}
	if fields == nil {
		return items
	}
	for _, f := range *fields {
		item := witFieldsItem{
			Name:                types.StringValue(witReadString(f.Name)),
			ReferenceName:       types.StringValue(witReadString(f.ReferenceName)),
			Description:         types.StringValue(witReadString(f.Description)),
			ReadOnly:            types.BoolValue(witReadBool(f.ReadOnly)),
			CanSortBy:           types.BoolValue(witReadBool(f.CanSortBy)),
			IsDeleted:           types.BoolValue(witReadBool(f.IsDeleted)),
			IsIdentity:          types.BoolValue(witReadBool(f.IsIdentity)),
			IsLocked:            types.BoolValue(witReadBool(f.IsLocked)),
			IsPicklist:          types.BoolValue(witReadBool(f.IsPicklist)),
			IsPicklistSuggested: types.BoolValue(witReadBool(f.IsPicklistSuggested)),
			IsQueryable:         types.BoolValue(witReadBool(f.IsQueryable)),
			URL:                 types.StringValue(witReadString(f.Url)),
			Type:                types.StringValue(""),
			Usage:               types.StringValue(""),
			PicklistID:          types.StringValue(""),
			SupportedOperations: []string{},
		}
		if f.Type != nil {
			item.Type = types.StringValue(string(*f.Type))
		}
		if f.Usage != nil {
			item.Usage = types.StringValue(string(*f.Usage))
		}
		if f.PicklistId != nil {
			item.PicklistID = types.StringValue(f.PicklistId.String())
		}
		if f.SupportedOperations != nil {
			for _, op := range *f.SupportedOperations {
				if op.ReferenceName != nil {
					item.SupportedOperations = append(item.SupportedOperations, *op.ReferenceName)
				}
			}
		}
		items = append(items, item)
	}
	return items
}
