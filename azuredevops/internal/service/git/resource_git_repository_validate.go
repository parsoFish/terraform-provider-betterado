package git

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Values of initialization.source_type.
const (
	sourceTypeGit  = "Git"
	sourceTypeTfvc = "Tfvc"
)

// ---- ValidateConfig ---------------------------------------------------------
// Implements RequiredWith / ConflictsWith rules of provider 2.0.2 for nested
// initialization block attributes.

func (r *gitRepositoryResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg gitRepositoryModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if cfg.Initialization.IsUnknown() {
		return
	}

	// parent_repository_id is only meaningful with an initialization block
	// (init_type = "Fork"); the reverse is not required.
	hasParent := !cfg.ParentRepositoryID.IsNull() && !cfg.ParentRepositoryID.IsUnknown() && cfg.ParentRepositoryID.ValueString() != ""
	if hasParent && (cfg.Initialization.IsNull() || len(cfg.Initialization.Elements()) == 0) {
		resp.Diagnostics.AddAttributeError(
			path.Root("parent_repository_id"),
			"Missing required block",
			"\"parent_repository_id\" requires an \"initialization\" block with init_type = \"Fork\".",
		)
		return
	}

	if cfg.Initialization.IsNull() || len(cfg.Initialization.Elements()) == 0 {
		resp.Diagnostics.AddAttributeError(
			path.Root("initialization"),
			"Insufficient initialization blocks",
			"At least 1 \"initialization\" block is required.",
		)
		return
	}

	var initBlocks []initializationModel
	resp.Diagnostics.Append(cfg.Initialization.ElementsAs(ctx, &initBlocks, false)...)
	if resp.Diagnostics.HasError() || len(initBlocks) == 0 {
		return
	}
	if hasParent && !initBlocks[0].InitType.IsUnknown() && !strings.EqualFold(initBlocks[0].InitType.ValueString(), string(RepoInitTypeValues.Fork)) {
		resp.Diagnostics.AddAttributeWarning(
			path.Root("parent_repository_id"),
			"parent_repository_id is ignored: the repository is not a fork",
			fmt.Sprintf("Only initialization.init_type = %q creates a fork from a parent; with init_type = %q the service ignores parent_repository_id and Terraform only keeps the value. "+
				"Remove it: that changes nothing in Azure DevOps. (Provider 2.0.2 required it with the initialization block, so older configurations carry a placeholder.)",
				string(RepoInitTypeValues.Fork), initBlocks[0].InitType.ValueString()),
		)
	}

	validateInitializationBlock(initBlocks[0], &resp.Diagnostics)
}

// configSet reports whether a string attribute is configured with a non-empty
// value. An unknown value (a reference resolved at apply time) counts as set, so a
// "requires" rule never reports a false error for it.
func configSet(v types.String) bool {
	if v.IsNull() {
		return false
	}
	return v.IsUnknown() || v.ValueString() != ""
}

// configKnownSet reports whether a string attribute is configured with a known,
// non-empty value; used by the "conflicts" rules, which need the actual value.
func configKnownSet(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown() && v.ValueString() != ""
}

// validateInitializationBlock implements the RequiredWith / ConflictsWith rules of the
// initialization block attributes.
func validateInitializationBlock(init initializationModel, diags *diag.Diagnostics) {
	basePath := path.Root("initialization").AtListIndex(0)

	isTfvc := configKnownSet(init.SourceType) && strings.EqualFold(init.SourceType.ValueString(), sourceTypeTfvc)
	isGit := configKnownSet(init.SourceType) && strings.EqualFold(init.SourceType.ValueString(), sourceTypeGit)
	hasSourceURL := configSet(init.SourceURL)
	hasSourceType := configSet(init.SourceType)
	hasServiceConn := configSet(init.ServiceConnectionID)
	hasUsername := configSet(init.Username)
	hasPassword := configSet(init.Password)
	hasGitSource := hasSourceURL && hasSourceType

	requires := func(attrName, message string) {
		diags.AddAttributeError(basePath.AtName(attrName), "Missing required attribute", message)
	}
	conflicts := func(attrName, message string) {
		diags.AddAttributeError(basePath.AtName(attrName), "Conflicting attributes", message)
	}

	// source_type (Git) RequiredWith source_url; a TFVC import has no source_url.
	if hasSourceType && !hasSourceURL && !isTfvc {
		requires("source_type", "\"source_type\" requires \"source_url\" to be set.")
	}
	// source_url RequiredWith source_type
	if hasSourceURL && !hasSourceType {
		requires("source_url", "\"source_url\" requires \"source_type\" to be set.")
	}
	if isTfvc && hasSourceURL {
		conflicts("source_url", "\"source_url\" cannot be set when \"source_type\" is \"Tfvc\"; use \"tfvc_path\".")
	}
	// service_connection_id / username / password RequiredWith source_url + source_type
	if hasServiceConn && !hasGitSource {
		requires("service_connection_id", "\"service_connection_id\" requires \"source_url\" and \"source_type\" to be set.")
	}
	if hasUsername && !hasGitSource {
		requires("username", "\"username\" requires \"source_url\" and \"source_type\" to be set.")
	}
	if hasPassword && !hasGitSource {
		requires("password", "\"password\" requires \"source_url\" and \"source_type\" to be set.")
	}
	// service_connection_id ConflictsWith username / password
	if hasServiceConn && hasUsername {
		conflicts("service_connection_id", "\"service_connection_id\" cannot be set together with \"username\".")
	}
	if hasServiceConn && hasPassword {
		conflicts("service_connection_id", "\"service_connection_id\" cannot be set together with \"password\".")
	}

	// TFVC import attributes
	if isTfvc && !configSet(init.TfvcPath) {
		requires("tfvc_path", "\"tfvc_path\" must be set when \"source_type\" is \"Tfvc\".")
	}
	if !isTfvc && !init.SourceType.IsUnknown() {
		for attrName, set := range map[string]bool{
			"tfvc_path":                            configSet(init.TfvcPath),
			"tfvc_import_history":                  !init.TfvcImportHistory.IsNull(),
			"tfvc_import_history_duration_in_days": !init.TfvcImportHistoryDurationInDays.IsNull(),
		} {
			if set {
				requires(attrName, fmt.Sprintf("%q requires \"source_type\" to be \"Tfvc\".", attrName))
			}
		}
	}

	// Git import attributes
	if !init.SourceOverwrite.IsNull() && !isGit && !init.SourceType.IsUnknown() {
		requires("source_overwrite", "\"source_overwrite\" requires \"source_type\" to be \"Git\".")
	}
	if !init.DeleteServiceEndpointAfterImport.IsNull() && !hasServiceConn && !hasUsername {
		requires("delete_service_endpoint_after_import", "\"delete_service_endpoint_after_import\" requires \"service_connection_id\" or \"username\" to be set.")
	}

	// Fork attribute
	if configSet(init.SourceRef) && !init.InitType.IsUnknown() && !strings.EqualFold(init.InitType.ValueString(), string(RepoInitTypeValues.Fork)) {
		requires("source_ref", "\"source_ref\" requires \"init_type\" to be \"Fork\".")
	}
}

// ---- ConfigValidators -------------------------------------------------------
// ConfigValidators returns none: the parent_repository_id / initialization
// constraint is one-directional (a fork needs its initialization block, a Clean
// repository needs no parent) and is checked in ValidateConfig.
func (r *gitRepositoryResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return nil
}
