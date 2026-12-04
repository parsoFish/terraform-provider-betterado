package workitemtracking

// data_workitem_type_fields_framework.go — terraform-plugin-framework
// implementation of the betterado_workitem_type_fields data source (the field
// instances of a work item type with their rules: required, help text,
// default, allowed values and dependent fields).

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*WorkItemTypeFieldsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*WorkItemTypeFieldsDataSource)(nil)
)

// WorkItemTypeFieldsDataSource is the data source for betterado_workitem_type_fields.
type WorkItemTypeFieldsDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemTypeFieldsDataSource returns the work item type fields data source.
func NewWorkItemTypeFieldsDataSource() datasource.DataSource {
	return &WorkItemTypeFieldsDataSource{}
}

type workItemTypeFieldsDSModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	WorkItemType       types.String `tfsdk:"work_item_type"`
	FieldReferenceName types.String `tfsdk:"field_reference_name"`
	Fields             types.List   `tfsdk:"fields"`
}

type workItemTypeFieldDSItem struct {
	Name            types.String `tfsdk:"name"`
	ReferenceName   types.String `tfsdk:"reference_name"`
	AlwaysRequired  types.Bool   `tfsdk:"always_required"`
	HelpText        types.String `tfsdk:"help_text"`
	DefaultValue    types.String `tfsdk:"default_value"`
	AllowedValues   types.List   `tfsdk:"allowed_values"`
	DependentFields types.List   `tfsdk:"dependent_fields"`
}

var workItemTypeFieldDSItemTypes = map[string]attr.Type{
	"name":             types.StringType,
	"reference_name":   types.StringType,
	"always_required":  types.BoolType,
	"help_text":        types.StringType,
	"default_value":    types.StringType,
	"allowed_values":   types.ListType{ElemType: types.StringType},
	"dependent_fields": types.ListType{ElemType: types.StringType},
}

func (d *WorkItemTypeFieldsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_type_fields"
}

func (d *WorkItemTypeFieldsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the fields of a work item type in a project with their rules: whether the field is always required, its help text, default value, allowed values and dependent fields.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source, `<project_id>/<work_item_type>` or, with `field_reference_name`, `<project_id>/<work_item_type>/<field_reference_name>`.",
			},
			"project_id":     witTypeDSProjectAttribute(),
			"work_item_type": witTypeDSRequiredText("The name of the work item type, for example `Bug`."),
			"field_reference_name": schema.StringAttribute{
				Optional:    true,
				Description: "Restricts the result to the one field with this reference name, for example `System.State`. Unset returns every field of the work item type.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(nonWhitespaceRegexp, "value must not be empty or whitespace"),
				},
			},
			"fields": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The fields of the work item type, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":            schema.StringAttribute{Computed: true, Description: "The friendly name of the field."},
						"reference_name":  schema.StringAttribute{Computed: true, Description: "The reference name of the field."},
						"always_required": schema.BoolAttribute{Computed: true, Description: "Whether a value for the field is always required."},
						"help_text":       schema.StringAttribute{Computed: true, Description: "The help text of the field."},
						"default_value": schema.StringAttribute{
							Computed:    true,
							Description: "The default value of the field; empty when it has none. Non-string values are rendered as JSON.",
						},
						"allowed_values": schema.ListAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The values the field allows; empty when the field is not restricted. Non-string values are rendered as JSON.",
						},
						"dependent_fields": schema.ListAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The reference names of the fields that depend on this one.",
						},
					},
				},
			},
		},
	}
}

func (d *WorkItemTypeFieldsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = witTypeDSConfigure(req, resp)
}

// workItemTypeFieldDSFlatten converts one field instance to its model item.
func workItemTypeFieldDSFlatten(ctx context.Context, f workitemtracking.WorkItemTypeFieldWithReferences) (workItemTypeFieldDSItem, diag.Diagnostics) {
	var diags diag.Diagnostics

	defaultText, err := witTypeDSAnyText(f.DefaultValue)
	if err != nil {
		diags.AddError("Read error", fmt.Sprintf("default value of field %s: %s", witTypeDSString(f.ReferenceName).ValueString(), err))
	}

	allowed := []string{}
	if f.AllowedValues != nil {
		for _, v := range *f.AllowedValues {
			text, err := witTypeDSAnyText(v)
			if err != nil {
				diags.AddError("Read error", fmt.Sprintf("allowed value of field %s: %s", witTypeDSString(f.ReferenceName).ValueString(), err))
				continue
			}
			allowed = append(allowed, text)
		}
	}
	allowedList, d := witTypeDSStringList(ctx, &allowed)
	diags.Append(d...)

	dependent := []string{}
	if f.DependentFields != nil {
		for _, ref := range *f.DependentFields {
			if ref.ReferenceName != nil {
				dependent = append(dependent, *ref.ReferenceName)
			}
		}
	}
	dependentList, d := witTypeDSStringList(ctx, &dependent)
	diags.Append(d...)

	return workItemTypeFieldDSItem{
		Name:            witTypeDSString(f.Name),
		ReferenceName:   witTypeDSString(f.ReferenceName),
		AlwaysRequired:  witTypeDSBool(f.AlwaysRequired),
		HelpText:        witTypeDSString(f.HelpText),
		DefaultValue:    types.StringValue(defaultText),
		AllowedValues:   allowedList,
		DependentFields: dependentList,
	}, diags
}

func (d *WorkItemTypeFieldsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitem_type_fields data source Read: provider client not configured")
		return
	}

	var model workItemTypeFieldsDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	witName := model.WorkItemType.ValueString()
	expand := workitemtracking.WorkItemTypeFieldsExpandLevelValues.All

	var found []workitemtracking.WorkItemTypeFieldWithReferences
	id := project + "/" + witName
	if !model.FieldReferenceName.IsNull() && !model.FieldReferenceName.IsUnknown() {
		fieldRef := model.FieldReferenceName.ValueString()
		field, err := d.client.WorkItemTrackingClient.GetWorkItemTypeFieldWithReferences(ctx, workitemtracking.GetWorkItemTypeFieldWithReferencesArgs{
			Project: &project,
			Type:    &witName,
			Field:   &fieldRef,
			Expand:  &expand,
		})
		if err != nil {
			witTypeDSReadError(&resp.Diagnostics, "betterado_workitem_type_fields", fmt.Sprintf("field %q of work item type %q in project %s", fieldRef, witName, project), err)
			return
		}
		if field == nil {
			resp.Diagnostics.AddError("Read error", fmt.Sprintf("betterado_workitem_type_fields: the service returned no field %q for work item type %q", fieldRef, witName))
			return
		}
		found = []workitemtracking.WorkItemTypeFieldWithReferences{*field}
		id += "/" + fieldRef
	} else {
		fields, err := d.client.WorkItemTrackingClient.GetWorkItemTypeFieldsWithReferences(ctx, workitemtracking.GetWorkItemTypeFieldsWithReferencesArgs{
			Project: &project,
			Type:    &witName,
			Expand:  &expand,
		})
		if err != nil {
			witTypeDSReadError(&resp.Diagnostics, "betterado_workitem_type_fields", fmt.Sprintf("fields of work item type %q in project %s", witName, project), err)
			return
		}
		if fields != nil {
			found = *fields
		}
	}

	items := make([]workItemTypeFieldDSItem, 0, len(found))
	for _, f := range found {
		item, diags := workItemTypeFieldDSFlatten(ctx, f)
		resp.Diagnostics.Append(diags...)
		items = append(items, item)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	list, diags := witTypeDSObjectList(ctx, workItemTypeFieldDSItemTypes, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(id)
	model.Fields = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
