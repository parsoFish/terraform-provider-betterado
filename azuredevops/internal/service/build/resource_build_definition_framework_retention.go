package build

// resource_build_definition_framework_retention.go — the `retention_rule` block of
// betterado_build_definition: per-definition retention rules of a classic designer pipeline.
//
// Azure DevOps stores retention rules only for classic pipelines. For a YAML pipeline it accepts
// the request and drops the rules (live probe: a rule sent on create and on update is absent from
// both responses), so ValidateConfig rejects retention_rule without jobs instead of letting the
// rule vanish silently. Retention of YAML pipelines is set in the project's pipeline settings.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

type buildDefinitionRetentionRuleModel struct {
	Branches              types.List  `tfsdk:"branches"`
	Artifacts             types.List  `tfsdk:"artifacts"`
	ArtifactTypesToDelete types.List  `tfsdk:"artifact_types_to_delete"`
	DaysToKeep            types.Int64 `tfsdk:"days_to_keep"`
	MinimumToKeep         types.Int64 `tfsdk:"minimum_to_keep"`
	DeleteBuildRecord     types.Bool  `tfsdk:"delete_build_record"`
	DeleteTestResults     types.Bool  `tfsdk:"delete_test_results"`
}

var bdFwRetentionObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"branches":                 types.ListType{ElemType: types.StringType},
	"artifacts":                types.ListType{ElemType: types.StringType},
	"artifact_types_to_delete": types.ListType{ElemType: types.StringType},
	"days_to_keep":             types.Int64Type,
	"minimum_to_keep":          types.Int64Type,
	"delete_build_record":      types.BoolType,
	"delete_test_results":      types.BoolType,
}}

func bdFwRetentionRuleBlock() schema.Block {
	stringList := func(description string) schema.ListAttribute {
		return schema.ListAttribute{
			Optional:      true,
			Computed:      true,
			ElementType:   types.StringType,
			Description:   description,
			PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
		}
	}
	return schema.ListNestedBlock{
		Description: "A retention rule of a classic designer pipeline (`jobs`). Azure DevOps ignores retention rules on YAML " +
			"pipelines, whose retention is set in the project's pipeline settings, so the block requires `jobs`. " +
			"Attributes you leave out take the service's default.",
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"branches":                 stringList("The branch filters the rule applies to, each prefixed `+` (include) or `-` (exclude), for example `+refs/heads/main`."),
				"artifacts":                stringList("The artifacts to delete."),
				"artifact_types_to_delete": stringList("The artifact types to delete, for example `FilePath` and `SymbolStore`."),
				"days_to_keep": schema.Int64Attribute{
					Optional:      true,
					Computed:      true,
					Description:   "The number of days to keep builds.",
					Validators:    []validator.Int64{int64validator.AtLeast(0)},
					PlanModifiers: []planmodifier.Int64{bdFwKeepStateForUnknownInt64()},
				},
				"minimum_to_keep": schema.Int64Attribute{
					Optional:      true,
					Computed:      true,
					Description:   "The minimum number of builds to keep.",
					Validators:    []validator.Int64{int64validator.AtLeast(0)},
					PlanModifiers: []planmodifier.Int64{bdFwKeepStateForUnknownInt64()},
				},
				"delete_build_record": schema.BoolAttribute{
					Optional:      true,
					Computed:      true,
					Description:   "Whether the build record itself is deleted, not only its artifacts.",
					PlanModifiers: []planmodifier.Bool{bdFwKeepStateForUnknownBool()},
				},
				"delete_test_results": schema.BoolAttribute{
					Optional:      true,
					Computed:      true,
					Description:   "Whether the test results of the build are deleted.",
					PlanModifiers: []planmodifier.Bool{bdFwKeepStateForUnknownBool()},
				},
			},
		},
	}
}

// bdFwValidateRetention rejects retention_rule on a definition without jobs.
func bdFwValidateRetention(rules, jobs types.List) diag.Diagnostics {
	var diags diag.Diagnostics
	if !bdFwKnown(rules) || len(rules.Elements()) == 0 {
		return diags
	}
	if jobs.IsUnknown() || (bdFwKnown(jobs) && len(jobs.Elements()) > 0) {
		return diags
	}
	diags.AddAttributeError(path.Root("retention_rule"), "retention_rule needs a classic pipeline",
		"Azure DevOps stores retention rules only for classic designer pipelines and silently drops them for YAML pipelines. "+
			"Define the pipeline with `jobs`, or set the retention in the project's pipeline settings.")
	return diags
}

// expandBdFwRetentionRules converts the retention_rule blocks to API retention policies. An empty
// list is sent as an empty list; an unknown one is left out.
func expandBdFwRetentionRules(ctx context.Context, list types.List) (*[]build.RetentionPolicy, error) {
	if !bdFwKnown(list) {
		return nil, nil
	}
	var models []buildDefinitionRetentionRuleModel
	if diags := list.ElementsAs(ctx, &models, false); diags.HasError() {
		return nil, fmt.Errorf("expanding retention_rule: %s", diags)
	}
	out := make([]build.RetentionPolicy, 0, len(models))
	for i, m := range models {
		var rule build.RetentionPolicy
		for _, f := range []struct {
			list types.List
			dest **[]string
			name string
		}{
			{m.Branches, &rule.Branches, "branches"},
			{m.Artifacts, &rule.Artifacts, "artifacts"},
			{m.ArtifactTypesToDelete, &rule.ArtifactTypesToDelete, "artifact_types_to_delete"},
		} {
			if !bdFwKnown(f.list) {
				continue
			}
			values, err := bdFwStringsFromList(ctx, f.list)
			if err != nil {
				return nil, fmt.Errorf("retention_rule[%d].%s: %w", i, f.name, err)
			}
			if values == nil {
				values = []string{}
			}
			*f.dest = &values
		}
		rule.DaysToKeep = bdFwIntPtr(m.DaysToKeep)
		rule.MinimumToKeep = bdFwIntPtr(m.MinimumToKeep)
		rule.DeleteBuildRecord = bdFwBoolPtr(m.DeleteBuildRecord)
		rule.DeleteTestResults = bdFwBoolPtr(m.DeleteTestResults)
		out = append(out, rule)
	}
	return &out, nil
}

// flattenBdFwRetentionRules maps the API retention policies onto the retention_rule blocks.
func flattenBdFwRetentionRules(ctx context.Context, api *[]build.RetentionPolicy) (types.List, error) {
	var models []buildDefinitionRetentionRuleModel
	if api != nil {
		for _, r := range *api {
			models = append(models, buildDefinitionRetentionRuleModel{
				Branches:              bdFwPresentStringList(r.Branches),
				Artifacts:             bdFwPresentStringList(r.Artifacts),
				ArtifactTypesToDelete: bdFwPresentStringList(r.ArtifactTypesToDelete),
				DaysToKeep:            bdFwInt64FromAPI(r.DaysToKeep),
				MinimumToKeep:         bdFwInt64FromAPI(r.MinimumToKeep),
				DeleteBuildRecord:     bdFwBoolFromAPI(r.DeleteBuildRecord),
				DeleteTestResults:     bdFwBoolFromAPI(r.DeleteTestResults),
			})
		}
	}
	return bdFwListFrom(ctx, bdFwRetentionObjType, models)
}

// bdFwPresentStringList maps an API slice to a list: null only when the service sent none.
func bdFwPresentStringList(api *[]string) types.List {
	if api == nil {
		return types.ListNull(types.StringType)
	}
	return bdFwStringList(*api)
}

func bdFwBoolFromAPI(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}
