package taskagent

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*VariableGroupResource)(nil)
	_ resource.ResourceWithConfigure   = (*VariableGroupResource)(nil)
	_ resource.ResourceWithImportState = (*VariableGroupResource)(nil)
)

// VariableGroupResource is the terraform-plugin-framework implementation of betterado_variable_group.
type VariableGroupResource struct {
	client *client.AggregatedClient
}

// NewVariableGroupResource returns a new resource.Resource for betterado_variable_group.
func NewVariableGroupResource() resource.Resource {
	return &VariableGroupResource{}
}

// variableModel is the state model for one variable entry inside the list.
type variableModel struct {
	Name        types.String `tfsdk:"name"`
	Value       types.String `tfsdk:"value"`
	SecretValue types.String `tfsdk:"secret_value"`
	IsSecret    types.Bool   `tfsdk:"is_secret"`
	IsReadOnly  types.Bool   `tfsdk:"is_read_only"`
	ContentType types.String `tfsdk:"content_type"`
	Enabled     types.Bool   `tfsdk:"enabled"`
	Expires     types.String `tfsdk:"expires"`
}

// keyVaultModel is the state model for the optional key_vault block.
type keyVaultModel struct {
	Name              types.String `tfsdk:"name"`
	ServiceEndpointID types.String `tfsdk:"service_endpoint_id"`
	SearchDepth       types.Int64  `tfsdk:"search_depth"`
	LastRefreshedOn   types.String `tfsdk:"last_refreshed_on"`
}

// variableGroupModel is the Terraform state model for betterado_variable_group.
type variableGroupModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	AllowAccess types.Bool   `tfsdk:"allow_access"`
	Variable    types.List   `tfsdk:"variable"`
	KeyVault    types.List   `tfsdk:"key_vault"`
	Type        types.String `tfsdk:"type"`
	IsShared    types.Bool   `tfsdk:"is_shared"`
	CreatedBy   types.String `tfsdk:"created_by"`
	CreatedOn   types.String `tfsdk:"created_on"`
	ModifiedBy  types.String `tfsdk:"modified_by"`
	ModifiedOn  types.String `tfsdk:"modified_on"`
}

// variableAttrTypes is the schema attribute type map for the variable nested object.
var variableAttrTypes = map[string]attr.Type{
	"name":         types.StringType,
	"value":        types.StringType,
	"secret_value": types.StringType,
	"is_secret":    types.BoolType,
	"is_read_only": types.BoolType,
	"content_type": types.StringType,
	"enabled":      types.BoolType,
	"expires":      types.StringType,
}

// keyVaultAttrTypes is the schema attribute type map for key_vault nested object.
var keyVaultAttrTypes = map[string]attr.Type{
	"name":                types.StringType,
	"service_endpoint_id": types.StringType,
	"search_depth":        types.Int64Type,
	"last_refreshed_on":   types.StringType,
}

func (r *VariableGroupResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_variable_group"
}

func (r *VariableGroupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Variable Group within Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					useStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
				PlanModifiers: []planmodifier.String{
					requiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the variable group.",
				Validators:  []validator.String{variableGroupNonBlankValidator()},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     defaultString(""),
				Description: "The description of the variable group.",
			},
			"allow_access": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     defaultBool(false),
				Description: "Boolean that indicate if this variable group is shared by all pipelines of this project.",
			},
			"key_vault": schema.ListNestedAttribute{
				Optional:    true,
				Description: "A key_vault block as documented below.",
				Validators:  []validator.List{listvalidator.SizeAtMost(1)},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Required:    true,
							Description: "The name of the Azure Key Vault.",
							Validators:  []validator.String{variableGroupNonBlankValidator()},
						},
						"service_endpoint_id": schema.StringAttribute{
							Required:    true,
							Description: "The ID of the Azure RM service endpoint.",
							Validators:  []validator.String{validate.UUIDStringCanonical()},
						},
						"search_depth": schema.Int64Attribute{
							Optional:    true,
							Computed:    true,
							Description: "The number of pages to search for the secrets. Defaults to `20`.",
						},
						"last_refreshed_on": schema.StringAttribute{
							Computed:    true,
							Description: "The time the Key Vault secrets of this group were last refreshed (RFC 3339).",
						},
					},
				},
			},
			"type": schema.StringAttribute{
				Computed:      true,
				Description:   "The type of the variable group: `Vsts`, or `AzureKeyVault` when `key_vault` is configured.",
				PlanModifiers: []planmodifier.String{variableGroupTypePlanModifier{}},
			},
			"is_shared": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the variable group is shared with other projects.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"created_by": schema.StringAttribute{
				Computed:      true,
				Description:   "The display name of the identity that created the variable group.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_on": schema.StringAttribute{
				Computed:      true,
				Description:   "The time the variable group was created (RFC 3339).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"modified_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that last modified the variable group.",
			},
			"modified_on": schema.StringAttribute{
				Computed:    true,
				Description: "The time the variable group was last modified (RFC 3339).",
			},
		},
		Blocks: map[string]schema.Block{
			// variable is a ListNestedBlock (not a Set) so that:
			//   1. the HCL is the block syntax provider 2.0.2 took and the docs show:
			//      variable { name = "..." ... }; the stored state is the same list of objects;
			//   2. the list uses positional indexing, which avoids the set-hash bug where
			//      Default values applied to nested sensitive attributes change the
			//      element hash mid-transform, causing sibling defaults to fail and
			//      producing "inconsistent values for sensitive attribute" errors.
			// Elements are returned sorted by name to give a stable canonical ordering.
			"variable": schema.ListNestedBlock{
				Description: "One or more variable blocks as documented below.",
				// A block that is not written at all is null and skips SizeAtLeast, so IsRequired stands in for Required.
				Validators: []validator.List{listvalidator.IsRequired(), listvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Required:    true,
							Description: "The key or name of the variable.",
						},
						"value": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Default:     defaultString(""),
							Description: "The value of the variable.",
						},
						"secret_value": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Sensitive:   true,
							Default:     defaultString(""),
							Description: "The secret value of the variable. Used when `is_secret` is `true`.",
						},
						"is_secret": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     defaultBool(false),
							Description: "If `true`, the variable will be treated as a secret.",
						},
						"is_read_only": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     defaultBool(false),
							Description: "If `true`, the variable cannot be changed at pipeline runtime.",
						},
						"content_type": schema.StringAttribute{
							Computed:    true,
							Description: "The content type of the variable (for key vault variables).",
						},
						"enabled": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the variable is enabled (for key vault variables).",
						},
						"expires": schema.StringAttribute{
							Computed:    true,
							Description: "The expiry date of the variable (for key vault variables).",
						},
					},
				},
			},
		},
	}
}

func (r *VariableGroupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = c
}

func (r *VariableGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import format: <projectID>/<variableGroupID>
	parts := splitImportID(req.ID)
	if len(parts) != 2 {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			fmt.Sprintf("Expected format <projectID>/<variableGroupID>, got: %s", req.ID),
		)
		return
	}
	projectID := parts[0]
	idStr := parts[1]

	// Resolve numeric ID
	vgID, err := strconv.Atoi(idStr)
	if err != nil {
		resp.Diagnostics.AddError("Invalid variable group ID", fmt.Sprintf("%s is not an integer: %v", idStr, err))
		return
	}

	vg, err := r.client.TaskAgentClient.GetVariableGroup(ctx, taskagent.GetVariableGroupArgs{
		GroupId: &vgID,
		Project: &projectID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading variable group", err.Error())
		return
	}
	if vg == nil || vg.Id == nil {
		resp.Diagnostics.AddError("Variable group not found", fmt.Sprintf("Variable group %s not found in project %s", idStr, projectID))
		return
	}

	state, diags := r.flattenToModel(ctx, vg, projectID, nil)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Read allow_access
	resourceRefType := "variablegroup"
	varGroupIDStr := strconv.Itoa(*vg.Id)
	projectResources, err := r.client.BuildClient.GetProjectResources(ctx, build.GetProjectResourcesArgs{
		Project: &projectID,
		Type:    &resourceRefType,
		Id:      &varGroupIDStr,
	})
	if err == nil {
		state.AllowAccess = types.BoolValue(extractAllowAccess(projectResources, varGroupIDStr))
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *VariableGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan variableGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := plan.ProjectID.ValueString()
	params, diags := r.expandToParams(ctx, &plan, nil)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.createVariableGroupWithRetry(ctx, params, &projectID)
	if err != nil {
		resp.Diagnostics.AddError("Error creating variable group", err.Error())
		return
	}

	// Update allow_access
	allowAccess := plan.AllowAccess.ValueBool()
	vgIDStr := strconv.Itoa(*created.Id)
	resourceRefType := "variablegroup"
	defRef := []build.DefinitionResourceReference{{
		Type:       &resourceRefType,
		Authorized: &allowAccess,
		Name:       created.Name,
		Id:         &vgIDStr,
	}}
	projectResources, err := r.client.BuildClient.AuthorizeProjectResources(ctx, build.AuthorizeProjectResourcesArgs{
		Resources: &defRef,
		Project:   &projectID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error setting allow_access", err.Error())
		return
	}

	// Build state using plan as prior-state so that secret values and ordering
	// are preserved faithfully (the API never returns secret values, and the
	// plan already has the correct user-supplied values).
	state, diags2 := r.flattenToModel(ctx, created, projectID, &plan)
	resp.Diagnostics.Append(diags2...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.AllowAccess = types.BoolValue(extractAllowAccess(projectResources, vgIDStr))

	// Preserve the plan's variable list order and sensitive values verbatim.
	// The API never returns secret values and may iterate map keys in a
	// different order; using the plan list avoids "inconsistent values for
	// sensitive attribute" errors from Terraform core's post-apply check.
	mergedVars, mergeDiags := r.mergeVariableListWithPlan(ctx, state.Variable, plan.Variable)
	resp.Diagnostics.Append(mergeDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Variable = mergedVars

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *VariableGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state variableGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := state.ProjectID.ValueString()
	idStr := state.ID.ValueString()
	vgID, err := strconv.Atoi(idStr)
	if err != nil {
		resp.Diagnostics.AddError("Invalid variable group ID in state", err.Error())
		return
	}

	vg, err := r.client.TaskAgentClient.GetVariableGroup(ctx, taskagent.GetVariableGroupArgs{
		GroupId: &vgID,
		Project: &projectID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading variable group", err.Error())
		return
	}
	if vg == nil || vg.Id == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	newState, diags := r.flattenToModel(ctx, vg, projectID, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Read allow_access
	resourceRefType := "variablegroup"
	varGroupIDStr := strconv.Itoa(*vg.Id)
	projectResources, err := r.client.BuildClient.GetProjectResources(ctx, build.GetProjectResourcesArgs{
		Project: &projectID,
		Type:    &resourceRefType,
		Id:      &varGroupIDStr,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading allow_access", err.Error())
		return
	}
	newState.AllowAccess = types.BoolValue(extractAllowAccess(projectResources, varGroupIDStr))

	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *VariableGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state variableGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := plan.ProjectID.ValueString()
	idStr := state.ID.ValueString()
	vgID, err := strconv.Atoi(idStr)
	if err != nil {
		resp.Diagnostics.AddError("Invalid variable group ID in state", err.Error())
		return
	}

	// The update replaces the group's project references, so carry over the ones
	// the group already has: a group shared to other projects out of band must
	// stay shared.
	current, err := r.client.TaskAgentClient.GetVariableGroup(ctx, taskagent.GetVariableGroupArgs{
		GroupId: &vgID,
		Project: &projectID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading variable group before update", err.Error())
		return
	}
	var existingRefs []taskagent.VariableGroupProjectReference
	if current != nil && current.VariableGroupProjectReferences != nil {
		existingRefs = *current.VariableGroupProjectReferences
	}

	params, diags := r.expandToParams(ctx, &plan, existingRefs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	_, err = r.client.TaskAgentClient.UpdateVariableGroup(ctx, taskagent.UpdateVariableGroupArgs{
		GroupId:                 &vgID,
		VariableGroupParameters: params,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating variable group", err.Error())
		return
	}

	// ADO's UpdateVariableGroup may return stale data from the previous state.
	// Do a fresh Get to ensure the post-apply state reflects the actual API state.
	updated, err := r.client.TaskAgentClient.GetVariableGroup(ctx, taskagent.GetVariableGroupArgs{
		GroupId: &vgID,
		Project: &projectID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading variable group after update", err.Error())
		return
	}
	if updated == nil || updated.Id == nil {
		resp.Diagnostics.AddError("Variable group not found after update", fmt.Sprintf("Variable group %d not found in project %s after update", vgID, projectID))
		return
	}

	// Update allow_access
	allowAccess := plan.AllowAccess.ValueBool()
	vgIDStr := strconv.Itoa(*updated.Id)
	resourceRefType := "variablegroup"
	defRef := []build.DefinitionResourceReference{{
		Type:       &resourceRefType,
		Authorized: &allowAccess,
		Name:       updated.Name,
		Id:         &vgIDStr,
	}}
	projectResources, err := r.client.BuildClient.AuthorizeProjectResources(ctx, build.AuthorizeProjectResourcesArgs{
		Resources: &defRef,
		Project:   &projectID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error setting allow_access", err.Error())
		return
	}

	// Build state using plan as prior-state so that secret values and ordering
	// are preserved faithfully.
	newState, diags2 := r.flattenToModel(ctx, updated, projectID, &plan)
	resp.Diagnostics.Append(diags2...)
	if resp.Diagnostics.HasError() {
		return
	}
	newState.AllowAccess = types.BoolValue(extractAllowAccess(projectResources, vgIDStr))

	// For non-computed user-configured attributes (name, description), always
	// use the plan values to avoid "inconsistent result after apply" errors from
	// ADO's eventual consistency on updates (the fresh Get may still return the
	// prior values for a brief window after the PUT).
	newState.Name = plan.Name
	newState.Description = plan.Description

	// Preserve plan order and sensitive values verbatim.
	mergedVarsU, mergeDiagsU := r.mergeVariableListWithPlan(ctx, newState.Variable, plan.Variable)
	resp.Diagnostics.Append(mergeDiagsU...)
	if resp.Diagnostics.HasError() {
		return
	}
	newState.Variable = mergedVarsU

	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *VariableGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state variableGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := state.ProjectID.ValueString()
	idStr := state.ID.ValueString()
	vgID, err := strconv.Atoi(idStr)
	if err != nil {
		resp.Diagnostics.AddError("Invalid variable group ID in state", err.Error())
		return
	}

	// Remove allow_access first (set to unauthorized).
	resp.Diagnostics.Append(r.unauthorize(ctx, projectID, idStr)...)

	err = r.client.TaskAgentClient.DeleteVariableGroup(ctx, taskagent.DeleteVariableGroupArgs{
		ProjectIds: &[]string{projectID},
		GroupId:    &vgID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error deleting variable group", err.Error())
		return
	}

	// ADO variable group deletion is eventually consistent — wait until the
	// resource is no longer found before returning, so that CheckDestroy in
	// acceptance tests does not race against the API.
	//
	// We require 4 consecutive "not found" responses (Stable: 4) to guard against ADO's
	// transient flicker where a deleted VG briefly resurfaces on some backend nodes.
	// Each poll is ~5 s, so 4 consecutive = ~20 s of stable "gone" confirmation before
	// the provider declares the delete complete. CheckDestroy adds its own 300 s safety
	// window for the remaining propagation across ADO's distributed backend. The service
	// answers a deleted group with a 404 or a 400, and both mean it is gone; any other
	// error ends the wait.
	waitErr := retry.UntilGone(ctx, retry.Options{
		What:     fmt.Sprintf("variable group %d to be deleted", vgID),
		Timeout:  variableGroupDeleteTimeout, // the flicker guard needs 4 reads 5 s apart, with room to restart its streak
		Delay:    2 * time.Second,
		Interval: 5 * time.Second,
		Stable:   4,
		// A throttle or a server fault is the service catching up, not an answer: read again.
		// 401 and 403 stay errors.
		Retryable: utils.ResponseWasTransient,
	}, func(ctx context.Context) (bool, error) {
		vg, getErr := r.client.TaskAgentClient.GetVariableGroup(ctx, taskagent.GetVariableGroupArgs{
			GroupId: &vgID,
			Project: &projectID,
		})
		if getErr != nil {
			if utils.ResponseWasNotFound(getErr) || utils.ResponseWasStatusCode(getErr, http.StatusBadRequest) {
				return false, nil
			}
			return false, getErr
		}
		return vg != nil && vg.Id != nil, nil
	})
	if waitErr != nil {
		resp.Diagnostics.AddError("Timeout waiting for variable group deletion", waitErr.Error())
	}
}

// unauthorize removes the pipeline authorisation of a variable group before it
// is deleted. The delete goes ahead either way, but a failed unauthorise leaves a
// stale authorisation behind, so it is reported as a warning rather than dropped.
func (r *VariableGroupResource) unauthorize(ctx context.Context, projectID, groupID string) diag.Diagnostics {
	var diags diag.Diagnostics
	auth := false
	emptyName := ""
	resourceRefType := "variablegroup"
	defRef := []build.DefinitionResourceReference{{
		Type:       &resourceRefType,
		Authorized: &auth,
		Name:       &emptyName,
		Id:         &groupID,
	}}
	if _, err := r.client.BuildClient.AuthorizeProjectResources(ctx, build.AuthorizeProjectResourcesArgs{
		Resources: &defRef,
		Project:   &projectID,
	}); err != nil {
		diags.AddWarning(
			"Could not remove the pipeline authorisation of the variable group",
			fmt.Sprintf("Unauthorising variable group %s in project %s failed before delete: %v", groupID, projectID, err),
		)
	}
	return diags
}

// createVariableGroupWithRetry creates a variable group and waits until it is ready.
func (r *VariableGroupResource) createVariableGroupWithRetry(ctx context.Context, params *taskagent.VariableGroupParameters, project *string) (*taskagent.VariableGroup, error) {
	created, err := r.client.TaskAgentClient.AddVariableGroup(ctx, taskagent.AddVariableGroupArgs{
		VariableGroupParameters: params,
	})
	if err != nil {
		return nil, err
	}

	vg, err := retry.UntilValue(ctx, retry.Options{
		What:    "the variable group to show its variables",
		Timeout: variableGroupCreateTimeout,
		Stable:  2,
	}, func(ctx context.Context) (*taskagent.VariableGroup, bool, error) {
		vg, err := r.client.TaskAgentClient.GetVariableGroup(ctx, taskagent.GetVariableGroupArgs{
			GroupId: created.Id,
			Project: project,
		})
		if err != nil {
			return nil, false, fmt.Errorf("getting variable group: %w", err)
		}
		return vg, vg != nil && vg.Variables != nil && params.Variables != nil && len(*params.Variables) == len(*vg.Variables), nil
	})
	if err != nil {
		return nil, retry.Wrapf(err, "waiting for variable group to be ready")
	}
	return vg, nil
}

// extractAllowAccess extracts the allow_access value from the project resources.
func extractAllowAccess(refs *[]build.DefinitionResourceReference, vgID string) bool {
	if refs == nil {
		return false
	}
	for _, ref := range *refs {
		if ref.Id != nil && *ref.Id == vgID && ref.Authorized != nil {
			return *ref.Authorized
		}
	}
	return false
}

// splitImportID splits an import ID "a/b" into ["a", "b"] by the last slash.
func splitImportID(id string) []string {
	for i := len(id) - 1; i >= 0; i-- {
		if id[i] == '/' {
			return []string{id[:i], id[i+1:]}
		}
	}
	return []string{id}
}

const (
	// variableGroupCreateTimeout bounds how long a create waits for the group to list its variables.
	variableGroupCreateTimeout = 10 * time.Minute
	// variableGroupDeleteTimeout bounds how long a delete waits for the group to stop being served.
	variableGroupDeleteTimeout = 90 * time.Second
)
