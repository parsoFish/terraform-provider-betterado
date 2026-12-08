package approvalsandchecks

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

var (
	_ datasource.DataSource              = (*ApprovalDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ApprovalDataSource)(nil)
)

// ApprovalDataSource reads one existing approval check, by its id or by the
// resource it is placed on.
type ApprovalDataSource struct {
	client *client.AggregatedClient
}

func NewApprovalDataSource() datasource.DataSource {
	return &ApprovalDataSource{}
}

func (d *ApprovalDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_check_approval"
}

func (d *ApprovalDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *ApprovalDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Reads an approval check, either by its id or by the resource (type and id) it is placed on.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the project the check belongs to.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The id of the check configuration. Set it, or set target_resource_type and target_resource_id.",
			},
			"target_resource_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The id of the resource the check is placed on.",
				Validators:  []validator.String{approvalNotBlankValidator()},
			},
			"target_resource_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The type of the resource the check is placed on.",
				Validators:  []validator.String{stringvalidator.OneOf(approvalTargetResourceTypes...)},
			},
			"target_resource_name": computedString("The display name of the target resource, as the service reports it."),
			"check_type_name":      computedString("The name of the check type (`Approval`)."),
			"approvers": schema.ListAttribute{
				Computed: true, ElementType: types.StringType,
				Description: "Ids of the identities that approve.",
			},
			"blocked_approvers": schema.ListAttribute{
				Computed: true, ElementType: types.StringType,
				Description: "Ids of the identities that may not approve.",
			},
			"execution_order":            computedString("`anyOrder` or `inSequence`."),
			"instructions":               computedString("The instructions shown to the approvers."),
			"requester_can_approve":      schema.BoolAttribute{Computed: true, Description: "Whether the requester may approve their own run."},
			"minimum_required_approvers": schema.Int64Attribute{Computed: true, Description: "How many approvers must approve."},
			"timeout":                    schema.Int64Attribute{Computed: true, Description: "The timeout, in minutes."},
			"version":                    schema.Int64Attribute{Computed: true, Description: "The version of the check configuration."},
			"created_by":                 computedString("The display name of the identity that configured the check."),
			"created_on":                 computedString("When the check was configured (RFC 3339)."),
			"modified_by":                computedString("The display name of the identity that last modified the check."),
			"modified_on":                computedString("When the check was last modified (RFC 3339)."),
			"issue": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The error or warning the service reports on the check; null when there is none.",
				Attributes: map[string]schema.Attribute{
					"type":             computedString("The severity: `error` or `warning`."),
					"message":          computedString("A description of the issue."),
					"detailed_message": computedString("A more detailed description of the issue."),
				},
			},
		},
	}
}

func (d *ApprovalDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model approvalModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()
	id, diags := d.resolveCheckID(ctx, &model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	check, notFound, err := readCheckFromAPI(d.client, projectID, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading approval check", err.Error())
		return
	}
	if notFound || !approvalIsApproval(check) {
		resp.Diagnostics.AddError("Approval check not found",
			fmt.Sprintf("project %s has no approval check with id %d", projectID, id))
		return
	}
	resp.Diagnostics.Append(flattenApprovalFW(ctx, &model, check)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// resolveCheckID returns the configured id, or finds the one approval check placed
// on the target resource.
func (d *ApprovalDataSource) resolveCheckID(ctx context.Context, model *approvalModel) (int, diag.Diagnostics) {
	var diags diag.Diagnostics
	hasID := !model.ID.IsNull() && !model.ID.IsUnknown() && model.ID.ValueString() != ""
	hasType := !model.TargetResourceType.IsNull() && !model.TargetResourceType.IsUnknown()
	hasTarget := !model.TargetResourceID.IsNull() && !model.TargetResourceID.IsUnknown()
	switch {
	case hasID && (hasType || hasTarget):
		diags.AddError("Conflicting arguments", "set either id, or target_resource_type and target_resource_id, not both")
		return 0, diags
	case hasID:
		id, err := strconv.Atoi(model.ID.ValueString())
		if err != nil {
			diags.AddError("Invalid check ID", err.Error())
		}
		return id, diags
	case hasType && hasTarget:
		return d.findOnResource(ctx, model)
	}
	diags.AddError("Missing arguments", "set either id, or both target_resource_type and target_resource_id")
	return 0, diags
}

func (d *ApprovalDataSource) findOnResource(_ context.Context, model *approvalModel) (int, diag.Diagnostics) {
	var diags diag.Diagnostics
	projectID := model.ProjectID.ValueString()
	resourceType := model.TargetResourceType.ValueString()
	resourceID := model.TargetResourceID.ValueString()
	expand := pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings
	checks, err := d.client.PipelinesChecksClientExtras.GetCheckConfigurationsOnResource(d.client.Ctx, pipelineschecksextras.GetCheckConfigurationsOnResourceArgs{
		Project: &projectID, ResourceType: &resourceType, ResourceId: &resourceID, Expand: &expand,
	})
	if err != nil {
		diags.AddError("Error listing the checks on the resource", err.Error())
		return 0, diags
	}
	var found []int
	if checks != nil {
		for i := range *checks {
			if c := &(*checks)[i]; c.Id != nil && approvalIsApproval(c) {
				found = append(found, *c.Id)
			}
		}
	}
	switch len(found) {
	case 1:
		return found[0], diags
	case 0:
		diags.AddError("Approval check not found",
			fmt.Sprintf("the %s %s has no approval check in project %s", resourceType, resourceID, projectID))
	default:
		diags.AddError("More than one approval check",
			fmt.Sprintf("the %s %s has %d approval checks (%v): set id to pick one", resourceType, resourceID, len(found), found))
	}
	return 0, diags
}

// approvalIsApproval reports whether a check configuration is an approval check.
func approvalIsApproval(check *pipelineschecksextras.CheckConfiguration) bool {
	return check != nil && check.Type != nil && check.Type.Id != nil &&
		*check.Type.Id == *approvalAndCheckType.Approval.Id
}
