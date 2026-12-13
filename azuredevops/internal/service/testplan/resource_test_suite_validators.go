package testplan

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// testSuiteMaxNameLength is the longest suite name the service accepts: a
// test suite is a work item and its name is the work item title.
const testSuiteMaxNameLength = 255

var (
	testSuiteNumericIDPattern = regexp.MustCompile(`^[1-9][0-9]*$`)
	testSuiteUUIDPattern      = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	testSuiteNonBlankPattern  = regexp.MustCompile(`\S`)
)

// testSuiteNameValidators rejects a blank or over-long suite name.
func testSuiteNameValidators() []validator.String {
	return []validator.String{
		stringvalidator.LengthAtMost(testSuiteMaxNameLength),
		stringvalidator.RegexMatches(testSuiteNonBlankPattern, "must not be blank"),
	}
}

// testSuiteNumericIDValidators rejects a value that is not a positive integer
// written as a string (the suite, plan and configuration IDs).
func testSuiteNumericIDValidators() []validator.String {
	return []validator.String{
		stringvalidator.RegexMatches(testSuiteNumericIDPattern, "must be a positive integer, for example 42"),
	}
}

// testSuiteConfigurationIDsValidators checks every element of default_configuration_ids.
func testSuiteConfigurationIDsValidators() []validator.Set {
	return []validator.Set{
		setvalidator.ValueStringsAre(testSuiteNumericIDValidators()...),
	}
}

// testSuiteTesterIDsValidators checks every element of default_testers.
func testSuiteTesterIDsValidators() []validator.Set {
	return []validator.Set{
		setvalidator.ValueStringsAre(
			validate.UUIDStringCanonical(),
		),
	}
}

// ValidateConfig checks the combinations of suite_type, query_string and
// requirement_id the service rejects at apply time: a dynamic suite needs a
// query, a requirement suite needs its requirement, and neither attribute
// belongs on any other type.
func (r *TestSuiteResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var model testSuiteModel
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("suite_type"), &model.SuiteType)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("query_string"), &model.QueryString)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("requirement_id"), &model.RequirementID)...)
	if resp.Diagnostics.HasError() || model.SuiteType.IsUnknown() || model.SuiteType.IsNull() {
		return
	}

	suiteType := model.SuiteType.ValueString()
	queryPath := path.Root("query_string")
	requirementPath := path.Root("requirement_id")

	switch suiteType {
	case suiteTypeDynamic:
		switch {
		case model.QueryString.IsNull():
			resp.Diagnostics.AddAttributeError(queryPath, "Missing query_string",
				fmt.Sprintf("query_string is required when suite_type is %q.", suiteTypeDynamic))
		case !model.QueryString.IsUnknown() && strings.TrimSpace(model.QueryString.ValueString()) == "":
			resp.Diagnostics.AddAttributeError(queryPath, "Blank query_string",
				fmt.Sprintf("query_string must not be blank when suite_type is %q.", suiteTypeDynamic))
		}
	default:
		if !model.QueryString.IsNull() {
			resp.Diagnostics.AddAttributeError(queryPath, "Unexpected query_string",
				fmt.Sprintf("query_string applies to %q suites only, not %q.", suiteTypeDynamic, suiteType))
		}
	}

	if suiteType == suiteTypeRequirement {
		if model.RequirementID.IsNull() {
			resp.Diagnostics.AddAttributeError(requirementPath, "Missing requirement_id",
				fmt.Sprintf("requirement_id is required when suite_type is %q.", suiteTypeRequirement))
		}
		return
	}
	if !model.RequirementID.IsNull() {
		resp.Diagnostics.AddAttributeError(requirementPath, "Unexpected requirement_id",
			fmt.Sprintf("requirement_id applies to %q suites only, not %q.", suiteTypeRequirement, suiteType))
	}
}
