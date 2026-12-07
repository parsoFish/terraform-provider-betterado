package work

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ProcessConfigurationDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ProcessConfigurationDataSource)(nil)
)

var processConfigurationUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ProcessConfigurationDataSource implements the betterado_work_process_configuration
// data source: the read-only process configuration of a project (its backlog
// categories and the fields the process uses for effort, order, remaining
// work and team). The API has no write route for it.
type ProcessConfigurationDataSource struct {
	client *client.AggregatedClient
}

// NewProcessConfigurationDataSource returns a new datasource.DataSource.
func NewProcessConfigurationDataSource() datasource.DataSource {
	return &ProcessConfigurationDataSource{}
}

type processConfigurationModel struct {
	ProjectID          types.String `tfsdk:"project_id"`
	ID                 types.String `tfsdk:"id"`
	BugWorkItems       types.Object `tfsdk:"bug_work_items"`
	PortfolioBacklogs  types.List   `tfsdk:"portfolio_backlogs"`
	RequirementBacklog types.Object `tfsdk:"requirement_backlog"`
	TaskBacklog        types.Object `tfsdk:"task_backlog"`
	TypeFields         types.Map    `tfsdk:"type_fields"`
}

type processConfigurationWorkItemTypeModel struct {
	Name types.String `tfsdk:"name"`
}

type processConfigurationCategoryModel struct {
	Name          types.String `tfsdk:"name"`
	ReferenceName types.String `tfsdk:"reference_name"`
	WorkItemTypes types.List   `tfsdk:"work_item_types"`
}

type processConfigurationFieldModel struct {
	ReferenceName types.String `tfsdk:"reference_name"`
	Name          types.String `tfsdk:"name"`
}

var (
	processConfigurationWorkItemTypeAttrTypes = map[string]attr.Type{"name": types.StringType}
	processConfigurationCategoryAttrTypes     = map[string]attr.Type{
		"name":            types.StringType,
		"reference_name":  types.StringType,
		"work_item_types": types.ListType{ElemType: types.ObjectType{AttrTypes: processConfigurationWorkItemTypeAttrTypes}},
	}
	processConfigurationFieldAttrTypes = map[string]attr.Type{
		"reference_name": types.StringType,
		"name":           types.StringType,
	}
)

func (d *ProcessConfigurationDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_work_process_configuration"
}

// processConfigurationCategoryAttributes is the shape of one backlog category.
func processConfigurationCategoryAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"name": schema.StringAttribute{
			Computed:    true,
			Description: "The name of the category, for example `Stories`.",
		},
		"reference_name": schema.StringAttribute{
			Computed:    true,
			Description: "The reference name of the category, for example `Microsoft.RequirementCategory`.",
		},
		"work_item_types": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The work item types that belong to the category.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"name": schema.StringAttribute{Computed: true, Description: "The name of the work item type."},
				},
			},
		},
	}
}

func (d *ProcessConfigurationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the process configuration of an Azure DevOps project: the backlog categories (bugs, requirements, tasks, portfolio levels) and the fields its process uses for effort, order, remaining work and team.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators:  []validator.String{stringvalidator.RegexMatches(processConfigurationUUIDPattern, "must be a valid UUID")},
			},
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source, the UUID of the project.",
			},
			"bug_work_items": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The category that holds the bug work items.",
				Attributes:  processConfigurationCategoryAttributes(),
			},
			"portfolio_backlogs": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The portfolio backlog categories (for example Epics and Features), in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: processConfigurationCategoryAttributes(),
				},
			},
			"requirement_backlog": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The requirement backlog category (for example Stories).",
				Attributes:  processConfigurationCategoryAttributes(),
			},
			"task_backlog": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The task backlog category.",
				Attributes:  processConfigurationCategoryAttributes(),
			},
			"type_fields": schema.MapNestedAttribute{
				Computed:    true,
				Description: "The fields the process uses for its well-known roles, keyed by role (for example `Effort`, `Order`, `RemainingWork`, `Team`, `Activity`).",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"reference_name": schema.StringAttribute{Computed: true, Description: "The reference name of the field, for example `Microsoft.VSTS.Scheduling.StoryPoints`."},
						"name":           schema.StringAttribute{Computed: true, Description: "The friendly name of the field."},
					},
				},
			},
		},
	}
}

func (d *ProcessConfigurationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *ProcessConfigurationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg processConfigurationModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	pc, err := d.client.WorkClient.GetProcessConfiguration(d.client.Ctx, adowork.GetProcessConfigurationArgs{
		Project: converter.String(cfg.ProjectID.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"reading process configuration",
			fmt.Sprintf("Get process configuration of project %q: %v", cfg.ProjectID.ValueString(), err),
		)
		return
	}
	if pc == nil {
		resp.Diagnostics.AddError(
			"reading process configuration",
			fmt.Sprintf("project %q: the service returned no process configuration", cfg.ProjectID.ValueString()),
		)
		return
	}

	state, diags := flattenProcessConfiguration(ctx, cfg, pc)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// flattenProcessConfiguration builds the data source state from the configured
// project and the process configuration the service returned.
func flattenProcessConfiguration(ctx context.Context, cfg processConfigurationModel, pc *adowork.ProcessConfiguration) (processConfigurationModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := processConfigurationModel{
		ProjectID: cfg.ProjectID,
		ID:        cfg.ProjectID,
	}

	var d diag.Diagnostics
	out.BugWorkItems, d = processConfigurationCategoryObject(ctx, pc.BugWorkItems)
	diags.Append(d...)
	out.RequirementBacklog, d = processConfigurationCategoryObject(ctx, pc.RequirementBacklog)
	diags.Append(d...)
	out.TaskBacklog, d = processConfigurationCategoryObject(ctx, pc.TaskBacklog)
	diags.Append(d...)

	portfolio := []attr.Value{}
	if pc.PortfolioBacklogs != nil {
		for i := range *pc.PortfolioBacklogs {
			obj, od := processConfigurationCategoryObject(ctx, &(*pc.PortfolioBacklogs)[i])
			diags.Append(od...)
			portfolio = append(portfolio, obj)
		}
	}
	out.PortfolioBacklogs, d = types.ListValue(types.ObjectType{AttrTypes: processConfigurationCategoryAttrTypes}, portfolio)
	diags.Append(d...)

	fields := map[string]attr.Value{}
	if pc.TypeFields != nil {
		for role, f := range *pc.TypeFields {
			obj, od := types.ObjectValueFrom(ctx, processConfigurationFieldAttrTypes, processConfigurationFieldFromReference(f))
			diags.Append(od...)
			fields[role] = obj
		}
	}
	out.TypeFields, d = types.MapValue(types.ObjectType{AttrTypes: processConfigurationFieldAttrTypes}, fields)
	diags.Append(d...)

	return out, diags
}

// processConfigurationCategoryObject flattens one backlog category; an absent
// category is a null object.
func processConfigurationCategoryObject(ctx context.Context, c *adowork.CategoryConfiguration) (types.Object, diag.Diagnostics) {
	if c == nil {
		return types.ObjectNull(processConfigurationCategoryAttrTypes), nil
	}
	var diags diag.Diagnostics
	wits := []processConfigurationWorkItemTypeModel{}
	if c.WorkItemTypes != nil {
		for _, w := range *c.WorkItemTypes {
			wits = append(wits, processConfigurationWorkItemTypeModel{Name: types.StringPointerValue(w.Name)})
		}
	}
	witList, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: processConfigurationWorkItemTypeAttrTypes}, wits)
	diags.Append(d...)
	obj, d := types.ObjectValueFrom(ctx, processConfigurationCategoryAttrTypes, processConfigurationCategoryModel{
		Name:          types.StringPointerValue(c.Name),
		ReferenceName: types.StringPointerValue(c.ReferenceName),
		WorkItemTypes: witList,
	})
	diags.Append(d...)
	return obj, diags
}

func processConfigurationFieldFromReference(f workitemtracking.WorkItemFieldReference) processConfigurationFieldModel {
	return processConfigurationFieldModel{
		ReferenceName: types.StringPointerValue(f.ReferenceName),
		Name:          types.StringPointerValue(f.Name),
	}
}
