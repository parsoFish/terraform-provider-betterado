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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*FieldDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*FieldDataSource)(nil)
)

// FieldDataSource is the terraform-plugin-framework data source for betterado_workitemtracking_field.
type FieldDataSource struct {
	client *client.AggregatedClient
}

// NewFieldDataSource returns a new framework data source for betterado_workitemtracking_field.
func NewFieldDataSource() datasource.DataSource {
	return &FieldDataSource{}
}

// fieldDataModel is the tfsdk model for the betterado_workitemtracking_field data source.
type fieldDataModel struct {
	ID                  types.String `tfsdk:"id"`
	ReferenceName       types.String `tfsdk:"reference_name"`
	ProjectID           types.String `tfsdk:"project_id"`
	Name                types.String `tfsdk:"name"`
	Type                types.String `tfsdk:"type"`
	Description         types.String `tfsdk:"description"`
	Usage               types.String `tfsdk:"usage"`
	ReadOnly            types.Bool   `tfsdk:"read_only"`
	CanSortBy           types.Bool   `tfsdk:"can_sort_by"`
	IsQueryable         types.Bool   `tfsdk:"is_queryable"`
	IsIdentity          types.Bool   `tfsdk:"is_identity"`
	IsPicklist          types.Bool   `tfsdk:"is_picklist"`
	IsPicklistSuggested types.Bool   `tfsdk:"is_picklist_suggested"`
	PicklistID          types.String `tfsdk:"picklist_id"`
	IsLocked            types.Bool   `tfsdk:"is_locked"`
	IsDeleted           types.Bool   `tfsdk:"is_deleted"`
	URL                 types.String `tfsdk:"url"`
	SupportedOperations types.List   `tfsdk:"supported_operations"`
}

func (d *FieldDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtracking_field"
}

func (d *FieldDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a work item field, including built-in `System.*` and `Microsoft.VSTS.*` fields, by reference name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The reference name of the field.",
			},
			"reference_name": schema.StringAttribute{
				Required:    true,
				Description: "The reference name of the field (e.g., `System.Title` or `Custom.MyField`).",
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
				},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of a project to scope the lookup to.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"name":                  schema.StringAttribute{Computed: true, Description: "The friendly name of the field."},
			"type":                  schema.StringAttribute{Computed: true, Description: "The type of the field."},
			"description":           schema.StringAttribute{Computed: true, Description: "The description of the field."},
			"usage":                 schema.StringAttribute{Computed: true, Description: "The usage of the field."},
			"read_only":             schema.BoolAttribute{Computed: true, Description: "Indicates whether the field is read-only."},
			"can_sort_by":           schema.BoolAttribute{Computed: true, Description: "Indicates whether the field can be sorted in server queries."},
			"is_queryable":          schema.BoolAttribute{Computed: true, Description: "Indicates whether the field can be queried in the server."},
			"is_identity":           schema.BoolAttribute{Computed: true, Description: "Indicates whether this field is an identity field."},
			"is_picklist":           schema.BoolAttribute{Computed: true, Description: "Indicates whether this field is a picklist."},
			"is_picklist_suggested": schema.BoolAttribute{Computed: true, Description: "Indicates whether this field is a suggested picklist."},
			"picklist_id":           schema.StringAttribute{Computed: true, Description: "The identifier of the picklist associated with this field, if any."},
			"is_locked":             schema.BoolAttribute{Computed: true, Description: "Indicates whether this field is locked for editing."},
			"is_deleted":            schema.BoolAttribute{Computed: true, Description: "Indicates whether the field is soft-deleted on the server."},
			"url":                   schema.StringAttribute{Computed: true, Description: "The URL of the field resource."},
			"supported_operations": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The supported operations on this field.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":           schema.StringAttribute{Computed: true, Description: "The friendly name of the operation."},
						"reference_name": schema.StringAttribute{Computed: true, Description: "The reference name of the operation."},
					},
				},
			},
		},
	}
}

func (d *FieldDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

func (d *FieldDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtracking_field data source Read: provider client not configured")
		return
	}

	var config fieldDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	referenceName := config.ReferenceName.ValueString()
	field, err := d.client.WorkItemTrackingClient.GetWorkItemField(d.client.Ctx, workitemtracking.GetWorkItemFieldArgs{
		FieldNameOrRefName: &referenceName,
		Project:            fieldProjectArg(config.ProjectID),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Field not found", fmt.Sprintf("no work item field with reference name %q", referenceName))
			return
		}
		resp.Diagnostics.AddError("Error reading field", fmt.Sprintf("reading field %s: %+v", referenceName, err))
		return
	}
	if field == nil {
		resp.Diagnostics.AddError("Error reading field", fmt.Sprintf("read field %s is nil", referenceName))
		return
	}

	var m fieldModel
	resp.Diagnostics.Append(fieldApply(&m, field, true)...)
	if resp.Diagnostics.HasError() {
		return
	}

	out := fieldDataModel{
		ID: m.ID, ReferenceName: m.ReferenceName, ProjectID: config.ProjectID,
		Name: m.Name, Type: m.Type, Description: m.Description, Usage: m.Usage,
		ReadOnly: m.ReadOnly, CanSortBy: m.CanSortBy, IsQueryable: m.IsQueryable,
		IsIdentity: m.IsIdentity, IsPicklist: m.IsPicklist, IsPicklistSuggested: m.IsPicklistSuggested,
		PicklistID: m.PicklistID, IsLocked: m.IsLocked, IsDeleted: m.IsDeleted, URL: m.URL,
		SupportedOperations: m.SupportedOperations,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &out)...)
}
