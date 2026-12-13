package workitemtrackingprocess

// data_behaviors_framework.go — terraform-plugin-framework implementation of the
// betterado_workitemtrackingprocess_behaviors data source (all behaviors of a
// process, system behaviors included). Two routes are merged: the process
// behavior list (reference name, customization, inherits, url) and the
// processAdmin list (abstract, overridden, custom, icon, fields).

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocesstemplate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ datasource.DataSource              = &behaviorsDataSource{}
	_ datasource.DataSourceWithConfigure = &behaviorsDataSource{}
)

type behaviorsDataSource struct {
	client *client.AggregatedClient
}

// NewBehaviorsDataSource returns the process behaviors data source.
func NewBehaviorsDataSource() datasource.DataSource {
	return &behaviorsDataSource{}
}

type behaviorsDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	ProcessID types.String `tfsdk:"process_id"`
	Behaviors types.List   `tfsdk:"behaviors"`
}

var behaviorFieldDSAttrTypes = map[string]attr.Type{
	"behavior_field_id": types.StringType,
	"field_id":          types.StringType,
	"name":              types.StringType,
}

var behaviorDSAttrTypes = map[string]attr.Type{
	"reference_name": types.StringType,
	"name":           types.StringType,
	"description":    types.StringType,
	"color":          types.StringType,
	"rank":           types.Int64Type,
	"customization":  types.StringType,
	"inherits":       types.StringType,
	"url":            types.StringType,
	"abstract":       types.BoolType,
	"overridden":     types.BoolType,
	"custom":         types.BoolType,
	"icon":           types.StringType,
	"fields":         types.ListType{ElemType: types.ObjectType{AttrTypes: behaviorFieldDSAttrTypes}},
}

func (d *behaviorsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_behaviors"
}

func (d *behaviorsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the behaviors of a process, including the system behaviors.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source, the process ID.",
			},
			"process_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the process.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"behaviors": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The behaviors of the process, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"reference_name": schema.StringAttribute{
							Computed:    true,
							Description: "The reference name (ID) of the behavior, for example `System.RequirementBacklogBehavior`.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "Name of the behavior.",
						},
						"description": schema.StringAttribute{
							Computed:    true,
							Description: "Description of the behavior.",
						},
						"color": schema.StringAttribute{
							Computed:    true,
							Description: "Color of the behavior as a hexadecimal code without a leading `#`; null when the behavior has none.",
						},
						"rank": schema.Int64Attribute{
							Computed:    true,
							Description: "Rank of the behavior.",
						},
						"customization": schema.StringAttribute{
							Computed:    true,
							Description: "Whether the behavior is a `system`, `inherited` or `custom` behavior of the process.",
						},
						"inherits": schema.StringAttribute{
							Computed:    true,
							Description: "Reference name of the parent behavior; null when the behavior has no parent.",
						},
						"url": schema.StringAttribute{
							Computed:    true,
							Description: "URL of the behavior.",
						},
						"abstract": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the behavior is abstract, that is it cannot be associated with a work item type.",
						},
						"overridden": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the behavior overrides a behavior from the system process.",
						},
						"custom": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the behavior is custom, created in this process.",
						},
						"icon": schema.StringAttribute{
							Computed:    true,
							Description: "The icon of the behavior; null when the behavior has none.",
						},
						"fields": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The fields the behavior maps.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"behavior_field_id": schema.StringAttribute{
										Computed:    true,
										Description: "The behavior field identifier, for example `Order` or `Effort`.",
									},
									"field_id": schema.StringAttribute{
										Computed:    true,
										Description: "The reference name of the work item field mapped to the behavior field.",
									},
									"name": schema.StringAttribute{
										Computed:    true,
										Description: "Name of the field.",
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *behaviorsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *behaviorsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_behaviors data source Read: provider client not configured")
		return
	}

	var model behaviorsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	processID, err := parseDataSourceUUID("process_id", model.ProcessID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid process id", err.Error())
		return
	}

	behaviors, err := d.client.WorkItemTrackingProcessClient.GetProcessBehaviors(ctx, workitemtrackingprocess.GetProcessBehaviorsArgs{
		ProcessId: &processID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("process %s not found", processID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading behaviors of process %s: %s", processID, err))
		return
	}

	admin, err := d.client.WitProcessTemplateClient.GetBehaviors(ctx, workitemtrackingprocesstemplate.GetBehaviorsArgs{
		ProcessId: &processID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("process %s not found", processID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading admin behaviors of process %s: %s", processID, err))
		return
	}

	list, diags := flattenBehaviorsForDataSource(behaviors, admin)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(processID.String())
	model.Behaviors = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenBehaviorsForDataSource merges the process behavior list with the
// processAdmin list by behavior reference name. The process list fixes the
// order; a behavior only the admin list returns is appended, with the process
// attributes null.
func flattenBehaviorsForDataSource(behaviors *[]workitemtrackingprocess.ProcessBehavior, admin *[]workitemtrackingprocesstemplate.AdminBehavior) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	adminByID := map[string]workitemtrackingprocesstemplate.AdminBehavior{}
	if admin != nil {
		for _, a := range *admin {
			if a.Id != nil {
				adminByID[*a.Id] = a
			}
		}
	}

	objs := []attr.Value{}
	seen := map[string]bool{}
	if behaviors != nil {
		for _, b := range *behaviors {
			var adminPtr *workitemtrackingprocesstemplate.AdminBehavior
			if b.ReferenceName != nil {
				seen[*b.ReferenceName] = true
				if a, ok := adminByID[*b.ReferenceName]; ok {
					adminPtr = &a
				}
			}
			obj, d := behaviorDSObject(&b, adminPtr)
			diags.Append(d...)
			objs = append(objs, obj)
		}
	}
	if admin != nil {
		for _, a := range *admin {
			if a.Id != nil && seen[*a.Id] {
				continue
			}
			obj, d := behaviorDSObject(nil, &a)
			diags.Append(d...)
			objs = append(objs, obj)
		}
	}

	list, d := types.ListValue(types.ObjectType{AttrTypes: behaviorDSAttrTypes}, objs)
	diags.Append(d...)
	return list, diags
}

func behaviorDSObject(b *workitemtrackingprocess.ProcessBehavior, a *workitemtrackingprocesstemplate.AdminBehavior) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	vals := map[string]attr.Value{
		"reference_name": types.StringNull(),
		"name":           types.StringNull(),
		"description":    types.StringNull(),
		"color":          types.StringNull(),
		"rank":           types.Int64Null(),
		"customization":  types.StringNull(),
		"inherits":       types.StringNull(),
		"url":            types.StringNull(),
		"abstract":       types.BoolNull(),
		"overridden":     types.BoolNull(),
		"custom":         types.BoolNull(),
		"icon":           types.StringNull(),
		"fields":         types.ListNull(types.ObjectType{AttrTypes: behaviorFieldDSAttrTypes}),
	}

	// The admin shape is the fallback for what both shapes carry.
	if a != nil {
		vals["reference_name"] = optionalString(a.Id)
		vals["name"] = optionalString(a.Name)
		vals["description"] = optionalString(a.Description)
		vals["color"] = optionalString(a.Color)
		vals["inherits"] = optionalString(a.Inherits)
		vals["abstract"] = optionalBool(a.Abstract)
		vals["overridden"] = optionalBool(a.Overriden) //nolint:misspell // the SDK field is spelled this way (the API key is "overriden")
		vals["custom"] = optionalBool(a.Custom)
		vals["icon"] = optionalString(a.Icon)
		if a.Rank != nil {
			vals["rank"] = types.Int64Value(int64(*a.Rank))
		}
		fields, d := flattenBehaviorFieldsForDataSource(a.Fields)
		diags.Append(d...)
		vals["fields"] = fields
	}
	if b != nil {
		vals["reference_name"] = optionalString(b.ReferenceName)
		vals["name"] = optionalString(b.Name)
		vals["description"] = optionalString(b.Description)
		vals["color"] = optionalString(b.Color)
		vals["url"] = optionalString(b.Url)
		if b.Rank != nil {
			vals["rank"] = types.Int64Value(int64(*b.Rank))
		}
		if b.Customization != nil {
			vals["customization"] = types.StringValue(string(*b.Customization))
		}
		if b.Inherits != nil {
			vals["inherits"] = optionalString(b.Inherits.BehaviorRefName)
		}
	}

	obj, d := types.ObjectValue(behaviorDSAttrTypes, vals)
	diags.Append(d...)
	return obj, diags
}

func flattenBehaviorFieldsForDataSource(fields *[]workitemtrackingprocesstemplate.AdminBehaviorField) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	objs := []attr.Value{}
	if fields != nil {
		for _, f := range *fields {
			obj, d := types.ObjectValue(behaviorFieldDSAttrTypes, map[string]attr.Value{
				"behavior_field_id": optionalString(f.BehaviorFieldId),
				"field_id":          optionalString(f.Id),
				"name":              optionalString(f.Name),
			})
			diags.Append(d...)
			objs = append(objs, obj)
		}
	}
	list, d := types.ListValue(types.ObjectType{AttrTypes: behaviorFieldDSAttrTypes}, objs)
	diags.Append(d...)
	return list, diags
}
