package branch

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
)

// branchSettingsLayout is the layout of a branch policy: one settings block
// with the type's fields and its scope blocks.
var branchSettingsLayout = policybase.SettingsBlock{
	DataSettings: "The policy settings (one element).",
}

// branchDataText describes the common attributes of a branch policy data source.
var branchDataText = policybase.DataText{
	ID:                "The ID of the policy configuration.",
	ProjectID:         "The ID or name of the project that holds the policy.",
	Enabled:           "Whether the policy is enabled.",
	Blocking:          "Whether the policy blocks completion of a pull request.",
	EnterpriseManaged: "Whether the policy requires the Manage Enterprise Policies permission to edit.",
	Revision:          "The revision number of the policy configuration.",
	CreatedBy:         "The display name of the identity that created the policy.",
	CreatedDate:       "The time the policy was created (RFC 3339, UTC).",
}

// boolSetting is an optional bool setting with a default.
func boolSetting(def bool, validators ...validator.Bool) rschema.BoolAttribute {
	return rschema.BoolAttribute{
		Optional:   true,
		Computed:   true,
		Default:    policybase.StaticBool(def),
		Validators: validators,
	}
}

// stringListSetting is an optional list of strings the service may leave empty.
func stringListSetting() rschema.ListAttribute {
	return rschema.ListAttribute{ElementType: types.StringType, Optional: true, Computed: true}
}

// scopeOnlySettingsLayout is the layout of a branch policy (Automatic Copilot
// code review, Proof Of Presence) whose only setting is its scope, which it
// requires. label names the policy in the diagnostic for a settings block
// count other than one.
func scopeOnlySettingsLayout(label string) policybase.SettingsBlock {
	return policybase.SettingsBlock{
		SettingsValidators: []validator.List{listvalidator.IsRequired(), listvalidator.SizeAtMost(1)},
		ScopeValidators:    []validator.List{listvalidator.SizeAtLeast(1)},
		NoMatchTypeDefault: true,
		CountError:         scopeOnlyCountError(label),
		DataSettings:       "The policy settings: one entry holding the scope.",
		DataScope: policybase.ScopeText{
			Scope:         "The repositories and branches the policy applies to.",
			RepositoryID:  "The repository the scope applies to; empty for every repository of the project.",
			RepositoryRef: "The branch or branch prefix the scope applies to.",
			MatchType:     "How repository_ref is matched: Exact, Prefix or DefaultBranch.",
		},
	}
}

// scopeOnlyDataText describes the common attributes of a scope-only branch
// policy data source.
var scopeOnlyDataText = policybase.DataText{
	ID:                "The ID of the policy configuration.",
	ProjectID:         "The ID or name of the project that holds the policy.",
	Enabled:           "Whether the policy is enabled.",
	Blocking:          "Whether the policy blocks a pull request that does not satisfy it.",
	EnterpriseManaged: "Whether the policy requires the Manage Enterprise Policies permission to edit.",
	Revision:          "The revision number of the policy configuration.",
	CreatedBy:         "The display name of the identity that created the current revision of the policy.",
	CreatedDate:       "The time the current revision of the policy was created (RFC 3339, UTC).",
}

// scopeOnlyCountError names the policy in the diagnostic for a settings block
// count other than one.
func scopeOnlyCountError(label string) func(int) diag.Diagnostic {
	return func(count int) diag.Diagnostic {
		return diag.NewErrorDiagnostic("Invalid settings",
			fmt.Sprintf("exactly one settings block is required for a %s policy, got %d", label, count))
	}
}

// scopeOnlySpec describes a branch policy whose only setting is its scope and
// which, unlike the older types, refuses a configuration of another type on
// every read and tolerates a delete of one that is already gone. label is the
// policy's display name.
func scopeOnlySpec(typeSuffix string, typeID uuid.UUID, label string) policybase.Spec {
	return policybase.Spec{
		TypeSuffix:          typeSuffix,
		TypeID:              typeID,
		Subject:             label + " policy",
		MarkdownDescription: fmt.Sprintf("Manages a `%s` branch policy.", label),
		Layout:              scopeOnlySettingsLayout(label),
		Data:                scopeOnlyDataText,
		DataDescription:     fmt.Sprintf("Reads one %s branch policy configuration.", label),
		DeleteToleratesGone: true,
		RefuseOtherType: func(id int, _ *uuid.UUID) (string, string) {
			return "Wrong policy type",
				fmt.Sprintf("policy configuration %d is not a %s policy (type %s)", id, label, typeID)
		},
	}
}

// defaultedStringSetting is an optional string setting with a default.
func defaultedStringSetting(def string) rschema.StringAttribute {
	return rschema.StringAttribute{Optional: true, Computed: true, Default: policybase.StaticString(def)}
}
