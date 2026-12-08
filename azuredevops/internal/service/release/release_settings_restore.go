package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasesettings"
)

// releaseSettingsPriorKey is the private-state key holding the value the
// project had when the resource adopted its release settings.
const releaseSettingsPriorKey = "prior_release_settings"

// releaseSettingsPrior is the adoption record: retain_build of the default
// environment retention policy, the one value a project can change. Nil means
// the service held no value.
type releaseSettingsPrior struct {
	RetainBuild *bool `json:"retain_build"`
}

func releaseSettingsPriorOf(s *releaseapi.ReleaseSettings) releaseSettingsPrior {
	if s == nil || s.RetentionSettings == nil || s.RetentionSettings.DefaultEnvironmentRetentionPolicy == nil {
		return releaseSettingsPrior{}
	}
	return releaseSettingsPrior{RetainBuild: s.RetentionSettings.DefaultEnvironmentRetentionPolicy.RetainBuild}
}

// create adopts the settings: it records the stored retain_build, writes the
// configured values, saves state as soon as the write is accepted and then
// fills it from the write's answer.
func (r *releaseSettingsResource) create(ctx context.Context, plan *releaseSettingsModel, store adoption.Store, state *tfsdk.State) diag.Diagnostics {
	current, diags := r.current(ctx, plan.ProjectID.ValueString(), "Create")
	if diags.HasError() {
		return diags
	}
	diags.Append(adoption.Record(ctx, store, releaseSettingsPriorKey, releaseSettingsPriorOf(current))...)
	if diags.HasError() {
		return diags
	}
	stored, putDiags := r.put(ctx, plan, current, "Create")
	diags.Append(putDiags...)
	if diags.HasError() {
		return diags
	}
	plan.ID = plan.ProjectID
	diags.Append(adoption.Keep(ctx, state, plan)...)
	diags.Append(releaseSettingsFromAPI(plan, stored)...)
	if diags.HasError() {
		return diags
	}
	diags.Append(state.Set(ctx, plan)...)
	return diags
}

// restore puts the recorded retain_build back and reads it back.
func (r *releaseSettingsResource) restore(ctx context.Context, projectID string, store adoption.Store) diag.Diagnostics {
	if recorded, found, diags := adoption.Recorded[releaseSettingsPrior](ctx, store, releaseSettingsPriorKey); diags.HasError() {
		return diags
	} else if found && recorded.RetainBuild == nil {
		// The service cannot unset retain_build: leave the value and say so.
		diags.AddWarning(fmt.Sprintf("Release settings of project %s left as written", projectID),
			"the service held no retain_build value when the settings were adopted and cannot unset one, so the value Terraform wrote stays")
		return diags
	}
	read := func(ctx context.Context) (*releaseapi.ReleaseSettings, error) {
		return r.client.ReleaseSettingsClient.GetReleaseSettings(ctx, releasesettings.GetReleaseSettingsArgs{Project: &projectID})
	}
	return adoption.Restore(ctx, store, adoption.Plan[releaseSettingsPrior]{
		What: fmt.Sprintf("release settings of project %s", projectID),
		Key:  releaseSettingsPriorKey,
		Put: func(ctx context.Context, want releaseSettingsPrior) error {
			current, err := read(ctx)
			if err != nil {
				return err
			}
			restored, diags := releaseSettingsApply(ctx, current, &releaseSettingsModel{
				Retention: releaseSettingsRetentionWithRetainBuild(*want.RetainBuild),
			})
			if diags.HasError() {
				return fmt.Errorf("building the settings to restore: %s", diags.Errors()[0].Detail())
			}
			_, err = r.client.ReleaseSettingsClient.UpdateReleaseSettings(ctx, releasesettings.UpdateReleaseSettingsArgs{
				Project:         &projectID,
				ReleaseSettings: restored,
			})
			return err
		},
		Get: func(ctx context.Context) (releaseSettingsPrior, error) {
			got, err := read(ctx)
			return releaseSettingsPriorOf(got), err
		},
		Matches: func(want, got releaseSettingsPrior) bool {
			return want.RetainBuild != nil && got.RetainBuild != nil && *want.RetainBuild == *got.RetainBuild
		},
		Gone:    utils.ResponseWasNotFound,
		Timeout: r.restoreTimeout,
	})
}
