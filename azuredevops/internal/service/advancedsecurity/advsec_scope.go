package advancedsecurity

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/advancedsecurity"
)

// advsecScopeOps are the calls that read and write the enablement of one scope
// (the organisation, or one project).
type advsecScopeOps struct {
	get    func(ctx context.Context) (*advancedsecurity.ScopeEnablement, error)
	update func(ctx context.Context, update advancedsecurity.ScopeEnablementUpdate) error
}

// advsecScopeWrite writes the on-create defaults that are set, waits until a
// read shows them and returns that read. Nothing is written when none is set.
func advsecScopeWrite(ctx context.Context, what string, ops advsecScopeOps, secretProtection, codeSecurity types.Bool) (*advancedsecurity.ScopeEnablement, error) {
	want := advsecOnCreateUpdate(secretProtection, codeSecurity)
	if want != nil {
		if err := ops.update(ctx, advancedsecurity.ScopeEnablementUpdate{EnablementOnCreateSettings: want}); err != nil {
			return nil, fmt.Errorf("updating the Advanced Security settings of %s: %w", what, err)
		}
	}
	var settled *advancedsecurity.ScopeEnablement
	err := advsecSettleAfterWrite(ctx, "the Advanced Security settings of "+what, func(ctx context.Context) (string, error) {
		got, err := ops.get(ctx)
		if err != nil {
			return "", err
		}
		settled = got
		var gotSettings *advancedsecurity.EnablementOnCreateSettings
		if got != nil {
			gotSettings = got.EnablementOnCreateSettings
		}
		return advsecOnCreateDifference(want, gotSettings), nil
	})
	if err != nil {
		return nil, err
	}
	return settled, nil
}

// advsecScopeDisable resets the on-create defaults of the scope to off.
func advsecScopeDisable(ctx context.Context, ops advsecScopeOps) error {
	off := false
	return ops.update(ctx, advancedsecurity.ScopeEnablementUpdate{EnablementOnCreateSettings: &advancedsecurity.EnablementOnCreateSettings{
		EnableSecretProtectionOnCreate: &off,
		EnableCodeSecurityOnCreate:     &off,
	}})
}

func advsecScopeOnCreateFlag(description string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Optional:      true,
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
	}
}

// advsecScopeResourceAttributes are the attributes the organisation and the
// project resources share; each adds its own identifying ones.
func advsecScopeResourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"enable_secret_protection_on_create": advsecScopeOnCreateFlag("Whether Secret Protection is enabled on repositories created from now on. Repositories that exist are not changed."),
		"enable_code_security_on_create":     advsecScopeOnCreateFlag("Whether Code Security is enabled on repositories created from now on. Repositories that exist are not changed."),
		"is_bundled_sku": schema.BoolAttribute{
			Computed:      true,
			Description:   "Whether the organisation uses the bundled Advanced Security SKU.",
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
		"repositories": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The Advanced Security status of the repositories in the scope, ordered by project and repository ID. Manage a repository with `betterado_advanced_security_repository_enablement`.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: advsecRepositoryResourceAttributes(),
			},
		},
	}
}

func advsecRepositoryResourceAttributes() map[string]schema.Attribute {
	str := func(d string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: d} }
	flag := func(d string) schema.Attribute { return schema.BoolAttribute{Computed: true, Description: d} }
	return map[string]schema.Attribute{
		"project_id":                            str("The ID of the project of the repository."),
		"repository_id":                         str("The ID of the repository."),
		"is_bundled_sku":                        flag("Whether the organisation uses the bundled Advanced Security SKU."),
		"secret_protection_enabled":             flag("Whether Secret Protection is enabled."),
		"secret_protection_last_changed_date":   str("When the Secret Protection status was last changed, as an RFC 3339 timestamp."),
		"secret_protection_changed_by":          str("The ID of the identity that last changed the Secret Protection status."),
		"code_security_enabled":                 flag("Whether Code Security is enabled."),
		"code_security_last_changed_date":       str("When the Code Security status was last changed, as an RFC 3339 timestamp."),
		"code_security_changed_by":              str("The ID of the identity that last changed the Code Security status."),
		"dependabot_enabled":                    flag("Whether Dependabot alerts are enabled."),
		"dependency_scanning_injection_enabled": flag("Whether the dependency scanning task is injected into pipelines."),
		"codeql_enabled":                        flag("Whether CodeQL default setup is used."),
		"autofix_enabled":                       flag("Whether Copilot Autofix is enabled."),
		"malware_alerts_enabled":                flag("Whether alerts are raised for malware in dependencies."),
	}
}
