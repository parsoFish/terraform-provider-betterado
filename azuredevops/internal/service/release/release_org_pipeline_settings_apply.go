package release

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releaseorgsettings"
)

// releaseOrgPipelineSettingsID is the id of the organisation's release pipeline
// settings: there is one per organisation, so the id is a constant, and it is
// the value `terraform import` takes.
const releaseOrgPipelineSettingsID = "organization"

// releaseOrgPipelineSettingsOriginalKey is the private-state key under which Create
// keeps the org_enforce_job_auth_scope the organisation had before Terraform managed
// it, so Delete can put it back (a singleton cannot be deleted).
const releaseOrgPipelineSettingsOriginalKey = "original_org_enforce_job_auth_scope"

// The service applies the setting asynchronously: a read straight after the write can
// still return the old value. releaseOrgPipelineSettingsApply trusts the write's own
// response and polls the read only when that response does not carry the value sent.
var (
	releaseOrgPipelineSettingsSettleTimeout  time.Duration // zero: the retry package's default
	releaseOrgPipelineSettingsSettleInterval time.Duration // zero: the retry package's default
)

// releaseOrgPipelineSettingsModel is the tfsdk model of the resource and the data
// source (the data source's schema carries the same three attributes).
type releaseOrgPipelineSettingsModel struct {
	ID                                  types.String `tfsdk:"id"`
	OrgEnforceJobAuthScope              types.Bool   `tfsdk:"org_enforce_job_auth_scope"`
	HasManagePipelinePoliciesPermission types.Bool   `tfsdk:"has_manage_pipeline_policies_permission"`
}

// releaseOrgPipelineSettingsFlatten returns the model for what the service reports.
func releaseOrgPipelineSettingsFlatten(s *releaseapi.OrgPipelineReleaseSettings) releaseOrgPipelineSettingsModel {
	m := releaseOrgPipelineSettingsModel{
		ID:                                  types.StringValue(releaseOrgPipelineSettingsID),
		OrgEnforceJobAuthScope:              types.BoolNull(),
		HasManagePipelinePoliciesPermission: types.BoolNull(),
	}
	if s == nil {
		return m
	}
	if s.OrgEnforceJobAuthScope != nil {
		m.OrgEnforceJobAuthScope = types.BoolValue(*s.OrgEnforceJobAuthScope)
	}
	if s.HasManagePipelinePoliciesPermission != nil {
		m.HasManagePipelinePoliciesPermission = types.BoolValue(*s.HasManagePipelinePoliciesPermission)
	}
	return m
}

// releaseOrgPipelineSettingsApply writes enforce (nothing is written for nil) and
// returns what the service reports once it reflects the value. On an error the last
// reading, when there is one, comes back with it.
func releaseOrgPipelineSettingsApply(ctx context.Context, c releaseorgsettings.Client, enforce *bool) (*releaseapi.OrgPipelineReleaseSettings, error) {
	if enforce == nil {
		return c.GetOrgPipelineReleaseSettings(ctx)
	}

	written, err := c.UpdateOrgPipelineReleaseSettings(ctx, releaseorgsettings.UpdateOrgPipelineReleaseSettingsArgs{
		NewSettings: &releaseapi.OrgPipelineReleaseSettingsUpdateParameters{OrgEnforceJobAuthScope: enforce},
	})
	if err != nil {
		return nil, err
	}
	if written != nil && written.OrgEnforceJobAuthScope != nil && *written.OrgEnforceJobAuthScope == *enforce {
		if written.HasManagePipelinePoliciesPermission != nil {
			return written, nil
		}
		// The write's response carries the setting but not the caller's permission fact.
		read, err := c.GetOrgPipelineReleaseSettings(ctx)
		if err != nil {
			return written, fmt.Errorf("reading the release pipeline settings after writing them: %w", err)
		}
		settled := *written
		settled.HasManagePipelinePoliciesPermission = read.HasManagePipelinePoliciesPermission
		return &settled, nil
	}

	var last *releaseapi.OrgPipelineReleaseSettings
	got, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("the service to apply org_enforce_job_auth_scope = %t", *enforce),
		Timeout:  releaseOrgPipelineSettingsSettleTimeout,
		Interval: releaseOrgPipelineSettingsSettleInterval,
	}, func(context.Context) (*releaseapi.OrgPipelineReleaseSettings, bool, error) {
		got, err := c.GetOrgPipelineReleaseSettings(ctx)
		if err != nil {
			return nil, false, err
		}
		last = got
		return got, got.OrgEnforceJobAuthScope != nil && *got.OrgEnforceJobAuthScope == *enforce, nil
	})
	if err != nil {
		if last == nil { // the write went through: report that, with what it returned
			last = releaseOrgPipelineSettingsWritten(written)
		}
		if retry.IsTimeout(err) {
			return last, retry.Describe(err, func(t *retry.TimeoutError) string {
				return fmt.Sprintf("the service did not apply org_enforce_job_auth_scope = %t within %s; an organization policy may pin the setting", *enforce, t.Timeout)
			})
		}
		return last, fmt.Errorf("reading the release pipeline settings after writing them: %w", err)
	}
	return got, nil
}

// releaseOrgPipelineSettingsWritten is what a write's response reported, never nil.
func releaseOrgPipelineSettingsWritten(written *releaseapi.OrgPipelineReleaseSettings) *releaseapi.OrgPipelineReleaseSettings {
	if written == nil {
		return &releaseapi.OrgPipelineReleaseSettings{}
	}
	return written
}

// releaseOrgPipelineSettingsPlanned is the value to write for a planned attribute:
// nil when the plan leaves it unknown or null (nothing to write).
func releaseOrgPipelineSettingsPlanned(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	b := v.ValueBool()
	return &b
}
