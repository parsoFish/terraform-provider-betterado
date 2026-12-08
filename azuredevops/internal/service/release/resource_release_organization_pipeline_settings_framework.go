package release

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*releaseOrgPipelineSettingsResource)(nil)
	_ resource.ResourceWithConfigure   = (*releaseOrgPipelineSettingsResource)(nil)
	_ resource.ResourceWithImportState = (*releaseOrgPipelineSettingsResource)(nil)
)

// releaseOrgPipelineSettingsResource is the terraform-plugin-framework implementation
// of betterado_release_organization_pipeline_settings.
type releaseOrgPipelineSettingsResource struct {
	client *client.AggregatedClient
}

// NewReleaseOrganizationPipelineSettingsResource returns a new resource.Resource.
func NewReleaseOrganizationPipelineSettingsResource() resource.Resource {
	return &releaseOrgPipelineSettingsResource{}
}

// releaseOrgPipelineSettingsPrivateStore is the part of the framework's private state
// the resource uses (satisfied by the request's and the response's Private).
type releaseOrgPipelineSettingsPrivateStore interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

func (r *releaseOrgPipelineSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_organization_pipeline_settings"
}

func (r *releaseOrgPipelineSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the release pipeline settings of the Azure DevOps organization. " +
			"There is one set per organization: creating the resource adopts the existing settings, " +
			"and destroying it restores the values recorded then. A resource that was imported has no recorded value, " +
			"so destroying it leaves the settings as they are.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The id of the settings: always `" + releaseOrgPipelineSettingsID + "`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"org_enforce_job_auth_scope": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Description: "Whether the scope of access of all release pipelines in the organization is reduced to the " +
					"current project. Left unset, the value the organization has is kept.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"has_manage_pipeline_policies_permission": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the caller may manage the pipeline policies of the organization.",
			},
		},
	}
}

func (r *releaseOrgPipelineSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
	r.client = agg
}

func (r *releaseOrgPipelineSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan releaseOrgPipelineSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	diags, model := r.create(ctx, plan, resp.Private)
	resp.Diagnostics.Append(diags...)
	if model != nil {
		// Once the setting is written the resource exists, even when the service does not
		// confirm it: Terraform must track it (it is tainted) so that destroying it restores
		// the original value.
		resp.Diagnostics.Append(resp.State.Set(ctx, model)...)
	}
}

// create records the organization's current value in private state, writes the plan and
// returns the model to store: nil when nothing was written and the resource must not
// be tracked.
func (r *releaseOrgPipelineSettingsResource) create(ctx context.Context, plan releaseOrgPipelineSettingsModel, private releaseOrgPipelineSettingsPrivateStore) (diag.Diagnostics, *releaseOrgPipelineSettingsModel) {
	var diags diag.Diagnostics
	original, err := r.client.ReleaseOrgSettingsClient.GetOrgPipelineReleaseSettings(ctx)
	if err != nil {
		diags.AddError("reading the original organization release pipeline settings", err.Error())
		return diags, nil
	}
	if original.OrgEnforceJobAuthScope != nil {
		encoded, err := json.Marshal(*original.OrgEnforceJobAuthScope)
		if err != nil {
			diags.AddError("recording the original organization release pipeline settings", err.Error())
			return diags, nil
		}
		diags.Append(private.SetKey(ctx, releaseOrgPipelineSettingsOriginalKey, encoded)...)
		if diags.HasError() {
			return diags, nil
		}
	}

	enforce := releaseOrgPipelineSettingsPlanned(plan.OrgEnforceJobAuthScope)
	settled, err := releaseOrgPipelineSettingsApply(ctx, r.client.ReleaseOrgSettingsClient, enforce)
	if err != nil {
		diags.AddError("creating organization release pipeline settings", err.Error())
		if settled == nil { // the write itself failed: nothing was changed, nothing to track
			return diags, nil
		}
		model := releaseOrgPipelineSettingsFlatten(settled)
		return diags, &model
	}
	model := releaseOrgPipelineSettingsFlatten(settled)
	return diags, &model
}

func (r *releaseOrgPipelineSettingsResource) Read(ctx context.Context, _ resource.ReadRequest, resp *resource.ReadResponse) {
	got, err := r.client.ReleaseOrgSettingsClient.GetOrgPipelineReleaseSettings(ctx)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("reading organization release pipeline settings", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, releaseOrgPipelineSettingsFlatten(got))...)
}

func (r *releaseOrgPipelineSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan releaseOrgPipelineSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	settled, err := releaseOrgPipelineSettingsApply(ctx, r.client.ReleaseOrgSettingsClient, releaseOrgPipelineSettingsPlanned(plan.OrgEnforceJobAuthScope))
	if err != nil {
		resp.Diagnostics.AddError("updating organization release pipeline settings", err.Error())
		if settled != nil { // record what the service holds, so the next plan shows the difference
			resp.Diagnostics.Append(resp.State.Set(ctx, releaseOrgPipelineSettingsFlatten(settled))...)
		}
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, releaseOrgPipelineSettingsFlatten(settled))...)
}

// Delete puts back the value the organization had when Create took the settings over
// (kept in private state). A resource that was imported never recorded it: there is
// nothing to restore and the settings stay as they are.
func (r *releaseOrgPipelineSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.Append(r.restore(ctx, req.Private)...)
}

func (r *releaseOrgPipelineSettingsResource) restore(ctx context.Context, private releaseOrgPipelineSettingsPrivateStore) diag.Diagnostics {
	var diags diag.Diagnostics
	encoded, d := private.GetKey(ctx, releaseOrgPipelineSettingsOriginalKey)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	if len(encoded) == 0 {
		diags.Append(adoption.NoRecord("release pipeline settings of the organization")...)
		return diags
	}
	var original bool
	if err := json.Unmarshal(encoded, &original); err != nil {
		diags.AddError("decoding the original organization release pipeline settings", err.Error())
		return diags
	}
	current, err := r.client.ReleaseOrgSettingsClient.GetOrgPipelineReleaseSettings(ctx)
	if err != nil {
		diags.AddError("reading organization release pipeline settings before restoring them", err.Error())
		return diags
	}
	if current.OrgEnforceJobAuthScope != nil && *current.OrgEnforceJobAuthScope == original {
		return diags
	}
	if _, err := releaseOrgPipelineSettingsApply(ctx, r.client.ReleaseOrgSettingsClient, &original); err != nil {
		diags.AddError("restoring the original organization release pipeline settings", err.Error())
	}
	return diags
}

func (r *releaseOrgPipelineSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID != releaseOrgPipelineSettingsID {
		resp.Diagnostics.AddError("importing organization release pipeline settings",
			fmt.Sprintf("the import id is %q (there is one set of settings per organization), got %q", releaseOrgPipelineSettingsID, req.ID))
		return
	}
	got, err := r.client.ReleaseOrgSettingsClient.GetOrgPipelineReleaseSettings(ctx)
	if err != nil {
		resp.Diagnostics.AddError("importing organization release pipeline settings", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, releaseOrgPipelineSettingsFlatten(got))...)
}
