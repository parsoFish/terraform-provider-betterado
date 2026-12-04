package git

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// ---- ValidateConfig ---------------------------------------------------------
// Implements RequiredWith / ConflictsWith parity with SDKv2 for nested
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

	if cfg.Initialization.IsNull() {
		return
	}

	var initBlocks []initializationModel
	resp.Diagnostics.Append(cfg.Initialization.ElementsAs(ctx, &initBlocks, false)...)
	if resp.Diagnostics.HasError() || len(initBlocks) == 0 {
		return
	}

	init := initBlocks[0]
	basePath := path.Root("initialization").AtListIndex(0)

	hasSourceURL := !init.SourceURL.IsNull() && !init.SourceURL.IsUnknown() && init.SourceURL.ValueString() != ""
	hasSourceType := !init.SourceType.IsNull() && !init.SourceType.IsUnknown() && init.SourceType.ValueString() != ""
	hasServiceConn := !init.ServiceConnectionID.IsNull() && !init.ServiceConnectionID.IsUnknown() && init.ServiceConnectionID.ValueString() != ""
	hasUsername := !init.Username.IsNull() && !init.Username.IsUnknown() && init.Username.ValueString() != ""
	hasPassword := !init.Password.IsNull() && !init.Password.IsUnknown() && init.Password.ValueString() != ""

	// source_type RequiredWith source_url
	if hasSourceType && !hasSourceURL {
		resp.Diagnostics.AddAttributeError(
			basePath.AtName("source_type"),
			"Missing required attribute",
			"\"source_type\" requires \"source_url\" to be set.",
		)
	}

	// source_url RequiredWith source_type
	if hasSourceURL && !hasSourceType {
		resp.Diagnostics.AddAttributeError(
			basePath.AtName("source_url"),
			"Missing required attribute",
			"\"source_url\" requires \"source_type\" to be set.",
		)
	}

	// service_connection_id RequiredWith source_url + source_type
	if hasServiceConn && (!hasSourceURL || !hasSourceType) {
		resp.Diagnostics.AddAttributeError(
			basePath.AtName("service_connection_id"),
			"Missing required attribute",
			"\"service_connection_id\" requires \"source_url\" and \"source_type\" to be set.",
		)
	}

	// username RequiredWith source_url + source_type
	if hasUsername && (!hasSourceURL || !hasSourceType) {
		resp.Diagnostics.AddAttributeError(
			basePath.AtName("username"),
			"Missing required attribute",
			"\"username\" requires \"source_url\" and \"source_type\" to be set.",
		)
	}

	// password RequiredWith source_url + source_type
	if hasPassword && (!hasSourceURL || !hasSourceType) {
		resp.Diagnostics.AddAttributeError(
			basePath.AtName("password"),
			"Missing required attribute",
			"\"password\" requires \"source_url\" and \"source_type\" to be set.",
		)
	}

	// service_connection_id ConflictsWith username
	if hasServiceConn && hasUsername {
		resp.Diagnostics.AddAttributeError(
			basePath.AtName("service_connection_id"),
			"Conflicting attributes",
			"\"service_connection_id\" cannot be set together with \"username\".",
		)
	}

	// service_connection_id ConflictsWith password
	if hasServiceConn && hasPassword {
		resp.Diagnostics.AddAttributeError(
			basePath.AtName("service_connection_id"),
			"Conflicting attributes",
			"\"service_connection_id\" cannot be set together with \"password\".",
		)
	}
}

// ---- ConfigValidators -------------------------------------------------------
// ConfigValidators returns none: the parent_repository_id / initialization
// constraint is one-directional (a fork needs its initialization block, a Clean
// repository needs no parent) and is checked in ValidateConfig.
func (r *gitRepositoryResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return nil
}
