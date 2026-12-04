package git

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// gitBranchCommitIDPattern is the form the service accepts for a commit id: the 40
// character SHA-1.
var gitBranchCommitIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// gitBranchShortNameValidator rejects a branch name in the full refs/heads/ form: the
// resource takes the short name and adds the prefix itself.
type gitBranchShortNameValidator struct{}

func gitBranchShortName() validator.String { return gitBranchShortNameValidator{} }

func (gitBranchShortNameValidator) Description(_ context.Context) string {
	return "the branch name must be in short format, without the refs/heads/ prefix"
}

func (v gitBranchShortNameValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (gitBranchShortNameValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if strings.HasPrefix(req.ConfigValue.ValueString(), REF_BRANCH_PREFIX) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid branch name",
			fmt.Sprintf("Branch name must be in short format without refs/heads/ prefix, got: %q", req.ConfigValue.ValueString()))
	}
}

// gitBranchCommitIDValidator rejects a ref_commit_id that is not a 40 character SHA-1.
type gitBranchCommitIDValidator struct{}

func gitBranchCommitID() validator.String { return gitBranchCommitIDValidator{} }

func (gitBranchCommitIDValidator) Description(_ context.Context) string {
	return "the commit id must be a 40 character hexadecimal SHA-1"
}

func (v gitBranchCommitIDValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (gitBranchCommitIDValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if !gitBranchCommitIDPattern.MatchString(req.ConfigValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid commit id",
			fmt.Sprintf("ref_commit_id must be a 40 character hexadecimal commit id, got: %q", req.ConfigValue.ValueString()))
	}
}
