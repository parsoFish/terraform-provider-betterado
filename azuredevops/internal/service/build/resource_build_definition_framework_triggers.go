package build

// resource_build_definition_framework_triggers.go — trigger expand (model -> API) and flatten
// (API -> model) for betterado_build_definition: ci_trigger, pull_request_trigger,
// build_completion_trigger and gated_check_in_trigger.
//
// The API carries triggers as a heterogeneous []interface{}; each element is a
// map[string]interface{} discriminated by "triggerType".

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

const (
	// settingsSourceTypeDefinition / settingsSourceTypeYAML are the API's settingsSourceType values.
	settingsSourceTypeDefinition = 1
	settingsSourceTypeYAML       = 2
	// defaultPRInitialBranch is the pull_request_trigger.initial_branch schema default.
	defaultPRInitialBranch = "Managed by Terraform"

	commentRequiredNone                    = ""
	commentRequiredAll                     = "All"
	commentRequiredNonTeamMembers          = "NonTeamMembers"
	commentRequiredNonTeamAndNonContribute = "NonTeamMembersAndNonContributors"
)

// bdFwCommentRequiredValues are the accepted values of pull_request_trigger.comment_required.
var bdFwCommentRequiredValues = []string{
	commentRequiredNone, commentRequiredAll, commentRequiredNonTeamMembers, commentRequiredNonTeamAndNonContribute,
}

var (
	bdFwFilterObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"include": types.ListType{ElemType: types.StringType},
		"exclude": types.ListType{ElemType: types.StringType},
	}}
	bdFwFilterListType = types.ListType{ElemType: bdFwFilterObjType}

	bdFwCIOverrideObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"batch":                            types.BoolType,
		"max_concurrent_builds_per_branch": types.Int64Type,
		"polling_interval":                 types.Int64Type,
		"polling_job_id":                   types.StringType,
		"branch_filter":                    bdFwFilterListType,
		"path_filter":                      bdFwFilterListType,
	}}
	bdFwCIObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"use_yaml": types.BoolType,
		"override": types.ListType{ElemType: bdFwCIOverrideObjType},
	}}

	bdFwPROverrideObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"auto_cancel":   types.BoolType,
		"branch_filter": bdFwFilterListType,
		"path_filter":   bdFwFilterListType,
	}}
	bdFwForksObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"enabled":                 types.BoolType,
		"share_secrets":           types.BoolType,
		"allow_full_access_token": types.BoolType,
	}}
	bdFwPRObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"use_yaml":         types.BoolType,
		"initial_branch":   types.StringType,
		"comment_required": types.StringType,
		"override":         types.ListType{ElemType: bdFwPROverrideObjType},
		"forks":            types.ListType{ElemType: bdFwForksObjType},
	}}

	bdFwCompletionObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"definition_id":             types.Int64Type,
		"requires_successful_build": types.BoolType,
		"branch_filter":             bdFwFilterListType,
	}}
	bdFwGatedObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"run_continuous_integration": types.BoolType,
		"use_workspace_mappings":     types.BoolType,
		"path_filter":                bdFwFilterListType,
	}}
)

// ── Expand ───────────────────────────────────────────────────────────────────

// expandBdFwTriggers builds the API trigger list from every trigger block in the model.
func expandBdFwTriggers(ctx context.Context, model buildDefinitionModel) ([]interface{}, error) {
	var all []interface{}

	if t, err := expandBdFwCITrigger(ctx, model.CITrigger); err != nil {
		return nil, err
	} else if t != nil {
		all = append(all, t)
	}
	if t, err := expandBdFwPRTrigger(ctx, model.PullRequestTrigger); err != nil {
		return nil, err
	} else if t != nil {
		all = append(all, t)
	}
	completion, err := expandBdFwCompletionTriggers(ctx, model)
	if err != nil {
		return nil, err
	}
	all = append(all, completion...)
	if t, err := expandBdFwGatedTrigger(ctx, model.GatedCheckInTrigger); err != nil {
		return nil, err
	} else if t != nil {
		all = append(all, t)
	}
	if t, err := expandBdFwScheduleTrigger(ctx, model.Schedules); err != nil {
		return nil, err
	} else if t != nil {
		all = append(all, t)
	}
	return all, nil
}

func expandBdFwCITrigger(ctx context.Context, list types.List) (map[string]interface{}, error) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var cis []buildDefinitionCITriggerModel
	if diags := list.ElementsAs(ctx, &cis, false); diags.HasError() {
		return nil, fmt.Errorf("expanding ci_trigger")
	}
	if len(cis) == 0 {
		return nil, nil
	}
	ct := cis[0]
	triggerType := string(build.DefinitionTriggerTypeValues.ContinuousIntegration)
	if ct.UseYAML.ValueBool() {
		return map[string]interface{}{"triggerType": triggerType, "settingsSourceType": settingsSourceTypeYAML}, nil
	}
	var overrides []buildDefinitionCIOverrideModel
	if !ct.Override.IsNull() && !ct.Override.IsUnknown() {
		if diags := ct.Override.ElementsAs(ctx, &overrides, false); diags.HasError() {
			return nil, fmt.Errorf("expanding ci_trigger.override")
		}
	}
	if len(overrides) == 0 {
		// Bare ci_trigger block (no override, no use_yaml).
		return map[string]interface{}{"triggerType": triggerType, "settingsSourceType": settingsSourceTypeDefinition}, nil
	}
	ov := overrides[0]
	trigger := map[string]interface{}{
		"triggerType":                  triggerType,
		"batchChanges":                 ov.Batch.ValueBool(),
		"maxConcurrentBuildsPerBranch": int(ov.MaxConcurrentBuildsPerBranch.ValueInt64()),
		"branchFilters":                expandBdFwFilters(ctx, ov.BranchFilter),
		"pathFilters":                  expandBdFwFilters(ctx, ov.PathFilter),
	}
	if !ov.PollingInterval.IsNull() && !ov.PollingInterval.IsUnknown() {
		trigger["pollingInterval"] = int(ov.PollingInterval.ValueInt64())
	}
	return trigger, nil
}

func expandBdFwPRTrigger(ctx context.Context, list types.List) (map[string]interface{}, error) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var prs []buildDefinitionPRTriggerModel
	if diags := list.ElementsAs(ctx, &prs, false); diags.HasError() {
		return nil, fmt.Errorf("expanding pull_request_trigger")
	}
	if len(prs) == 0 {
		return nil, nil
	}
	pt := prs[0]
	commentRequired := pt.CommentRequired.ValueString()
	trigger := map[string]interface{}{
		"triggerType":                                       string(build.DefinitionTriggerTypeValues.PullRequest),
		"autoCancel":                                        true,
		"isCommentRequiredForPullRequest":                   commentRequired != commentRequiredNone,
		"requireCommentsForNonTeamMembersOnly":              commentRequired == commentRequiredNonTeamMembers,
		"requireCommentsForNonTeamMemberAndNonContributors": commentRequired == commentRequiredNonTeamAndNonContribute,
	}

	if !pt.Forks.IsNull() && !pt.Forks.IsUnknown() {
		var forks []buildDefinitionForksModel
		if diags := pt.Forks.ElementsAs(ctx, &forks, false); diags.HasError() {
			return nil, fmt.Errorf("expanding pull_request_trigger.forks")
		}
		if len(forks) > 0 {
			trigger["forks"] = map[string]interface{}{
				"enabled":              forks[0].Enabled.ValueBool(),
				"allowSecrets":         forks[0].ShareSecrets.ValueBool(),
				"allowFullAccessToken": forks[0].AllowFullAccessToken.ValueBool(),
			}
		}
	}

	if pt.UseYAML.ValueBool() {
		trigger["settingsSourceType"] = settingsSourceTypeYAML
		trigger["branchFilters"] = []string{"+" + pt.InitialBranch.ValueString()}
		trigger["pathFilters"] = []string{}
		return trigger, nil
	}

	trigger["settingsSourceType"] = settingsSourceTypeDefinition
	if !pt.Override.IsNull() && !pt.Override.IsUnknown() {
		var overrides []buildDefinitionPROverrideModel
		if diags := pt.Override.ElementsAs(ctx, &overrides, false); diags.HasError() {
			return nil, fmt.Errorf("expanding pull_request_trigger.override")
		}
		if len(overrides) > 0 {
			ov := overrides[0]
			trigger["autoCancel"] = ov.AutoCancel.ValueBool()
			trigger["branchFilters"] = expandBdFwFilters(ctx, ov.BranchFilter)
			trigger["pathFilters"] = expandBdFwFilters(ctx, ov.PathFilter)
		}
	}
	return trigger, nil
}

func expandBdFwCompletionTriggers(ctx context.Context, model buildDefinitionModel) ([]interface{}, error) {
	if model.BuildCompletionTrigger.IsNull() || model.BuildCompletionTrigger.IsUnknown() {
		return nil, nil
	}
	var cts []buildDefinitionCompletionTriggerModel
	if diags := model.BuildCompletionTrigger.ElementsAs(ctx, &cts, false); diags.HasError() {
		return nil, fmt.Errorf("expanding build_completion_trigger")
	}
	out := make([]interface{}, 0, len(cts))
	for _, ct := range cts {
		out = append(out, map[string]interface{}{
			"triggerType":             string(build.DefinitionTriggerTypeValues.BuildCompletion),
			"branchFilters":           expandBdFwFilters(ctx, ct.BranchFilter),
			"requiresSuccessfulBuild": ct.RequiresSuccessfulBuild.ValueBool(),
			// The service requires the project on the referenced definition.
			"definition": map[string]interface{}{
				"id":      int(ct.DefinitionID.ValueInt64()),
				"project": map[string]interface{}{"id": model.ProjectID.ValueString()},
			},
		})
	}
	return out, nil
}

func expandBdFwGatedTrigger(ctx context.Context, list types.List) (map[string]interface{}, error) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var gts []buildDefinitionGatedTriggerModel
	if diags := list.ElementsAs(ctx, &gts, false); diags.HasError() {
		return nil, fmt.Errorf("expanding gated_check_in_trigger")
	}
	if len(gts) == 0 {
		return nil, nil
	}
	gt := gts[0]
	return map[string]interface{}{
		"triggerType":              string(build.DefinitionTriggerTypeValues.GatedCheckIn),
		"pathFilters":              expandBdFwFilters(ctx, gt.PathFilter),
		"runContinuousIntegration": gt.RunContinuousIntegration.ValueBool(),
		"useWorkspaceMappings":     gt.UseWorkspaceMappings.ValueBool(),
	}, nil
}

// expandBdFwFilters converts a list of filter models to ADO branch/path filter strings.
// It always returns a non-nil slice so the API receives [] rather than null.
func expandBdFwFilters(ctx context.Context, filterList types.List) []string {
	result := []string{}
	if filterList.IsNull() || filterList.IsUnknown() {
		return result
	}
	var filters []buildDefinitionFilterModel
	if diags := filterList.ElementsAs(ctx, &filters, false); diags.HasError() {
		return result
	}
	for _, f := range filters {
		result = append(result, prefixedStrings(ctx, f.Include, "+")...)
		result = append(result, prefixedStrings(ctx, f.Exclude, "-")...)
	}
	return result
}

func prefixedStrings(ctx context.Context, list types.List, prefix string) []string {
	if list.IsNull() || list.IsUnknown() {
		return nil
	}
	var vals []string
	if diags := list.ElementsAs(ctx, &vals, false); diags.HasError() {
		return nil
	}
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		out = append(out, prefix+v)
	}
	return out
}

// ── Flatten ──────────────────────────────────────────────────────────────────

// bdFwJSONInt reads a JSON number (float64 after decoding, int in tests) as int64.
func bdFwJSONInt(v interface{}) (int64, bool) {
	switch n := v.(type) {
	case float64:
		return int64(n), true
	case int:
		return int64(n), true
	case int64:
		return n, true
	}
	return 0, false
}

func bdFwJSONIsYAML(ms map[string]interface{}) bool {
	n, ok := bdFwJSONInt(ms["settingsSourceType"])
	return ok && n == settingsSourceTypeYAML
}

// flattenTriggersIntoModel parses the raw API trigger list back into the trigger blocks of
// model. A trigger kind absent from the API response yields an empty list, so out-of-band
// removal surfaces as drift.
func (r *BuildDefinitionResource) flattenTriggersIntoModel(ctx context.Context, triggers []interface{}, model *buildDefinitionModel) error {
	priorPR := bdFwPriorPRTrigger(ctx, model.PullRequestTrigger)

	var (
		ciTriggers         []buildDefinitionCITriggerModel
		prTriggers         []buildDefinitionPRTriggerModel
		completionTriggers []buildDefinitionCompletionTriggerModel
		gatedTriggers      []buildDefinitionGatedTriggerModel
		schedules          []buildDefinitionScheduleModel
	)

	for _, raw := range triggers {
		ms, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		triggerType, _ := ms["triggerType"].(string)
		isYaml := bdFwJSONIsYAML(ms)

		switch {
		case strings.EqualFold(triggerType, string(build.DefinitionTriggerTypeValues.ContinuousIntegration)):
			ct, err := bdFwFlattenCITrigger(ctx, ms, isYaml)
			if err != nil {
				return err
			}
			ciTriggers = append(ciTriggers, ct)
		case strings.EqualFold(triggerType, string(build.DefinitionTriggerTypeValues.PullRequest)):
			pt, err := bdFwFlattenPRTrigger(ctx, ms, isYaml, priorPR)
			if err != nil {
				return err
			}
			prTriggers = append(prTriggers, pt)
		case strings.EqualFold(triggerType, string(build.DefinitionTriggerTypeValues.BuildCompletion)):
			ct, err := bdFwFlattenCompletionTrigger(ctx, ms)
			if err != nil {
				return err
			}
			completionTriggers = append(completionTriggers, ct)
		case strings.EqualFold(triggerType, string(build.DefinitionTriggerTypeValues.GatedCheckIn)):
			gt, err := bdFwFlattenGatedTrigger(ctx, ms)
			if err != nil {
				return err
			}
			gatedTriggers = append(gatedTriggers, gt)
		case strings.EqualFold(triggerType, string(build.DefinitionTriggerTypeValues.Schedule)):
			sched, err := bdFwFlattenScheduleTrigger(ctx, ms)
			if err != nil {
				return err
			}
			schedules = append(schedules, sched...)
		}
	}

	var err error
	if model.CITrigger, err = bdFwListFrom(ctx, bdFwCIObjType, ciTriggers); err != nil {
		return fmt.Errorf("ci_trigger: %w", err)
	}
	if model.PullRequestTrigger, err = bdFwListFrom(ctx, bdFwPRObjType, prTriggers); err != nil {
		return fmt.Errorf("pull_request_trigger: %w", err)
	}
	if model.BuildCompletionTrigger, err = bdFwListFrom(ctx, bdFwCompletionObjType, completionTriggers); err != nil {
		return fmt.Errorf("build_completion_trigger: %w", err)
	}
	if model.GatedCheckInTrigger, err = bdFwListFrom(ctx, bdFwGatedObjType, gatedTriggers); err != nil {
		return fmt.Errorf("gated_check_in_trigger: %w", err)
	}
	if model.Schedules, err = bdFwListFrom(ctx, bdFwScheduleObjType, schedules); err != nil {
		return fmt.Errorf("schedules: %w", err)
	}
	return nil
}

// bdFwListFrom converts a model slice to a list value; a nil slice yields an empty (non-null) list.
func bdFwListFrom[T any](ctx context.Context, objType types.ObjectType, items []T) (types.List, error) {
	if len(items) == 0 {
		return types.ListValueMust(objType, []attr.Value{}), nil
	}
	list, diags := types.ListValueFrom(ctx, objType, items)
	if diags.HasError() {
		return types.ListNull(objType), fmt.Errorf("%s", diags)
	}
	return list, nil
}

// bdFwPriorPRTrigger returns the first pull_request_trigger element of the prior model, if any.
func bdFwPriorPRTrigger(ctx context.Context, list types.List) *buildDefinitionPRTriggerModel {
	if list.IsNull() || list.IsUnknown() {
		return nil
	}
	var prs []buildDefinitionPRTriggerModel
	if diags := list.ElementsAs(ctx, &prs, false); diags.HasError() || len(prs) == 0 {
		return nil
	}
	return &prs[0]
}

func bdFwFlattenCITrigger(ctx context.Context, ms map[string]interface{}, isYaml bool) (buildDefinitionCITriggerModel, error) {
	ct := buildDefinitionCITriggerModel{UseYAML: types.BoolValue(isYaml)}
	if isYaml {
		ct.Override = types.ListValueMust(bdFwCIOverrideObjType, []attr.Value{})
		return ct, nil
	}
	batch, _ := ms["batchChanges"].(bool)
	maxConc, _ := bdFwJSONInt(ms["maxConcurrentBuildsPerBranch"])
	pollingJobID, _ := ms["pollingJobId"].(string)

	branchFilter, err := bdFwFlattenFilters(ctx, ms["branchFilters"], bdFwFilterObjType, bdFwFilterListType)
	if err != nil {
		return ct, fmt.Errorf("ci_trigger branch_filter: %w", err)
	}
	pathFilter, err := bdFwFlattenFilters(ctx, ms["pathFilters"], bdFwFilterObjType, bdFwFilterListType)
	if err != nil {
		return ct, fmt.Errorf("ci_trigger path_filter: %w", err)
	}
	ov := buildDefinitionCIOverrideModel{
		Batch:                        types.BoolValue(batch),
		MaxConcurrentBuildsPerBranch: types.Int64Value(maxConc),
		PollingInterval:              types.Int64Null(),
		PollingJobID:                 types.StringValue(pollingJobID),
		BranchFilter:                 branchFilter,
		PathFilter:                   pathFilter,
	}
	// A polling interval of 0 is the service's "unset".
	if pi, ok := bdFwJSONInt(ms["pollingInterval"]); ok && pi != 0 {
		ov.PollingInterval = types.Int64Value(pi)
	}
	if ct.Override, err = bdFwListFrom(ctx, bdFwCIOverrideObjType, []buildDefinitionCIOverrideModel{ov}); err != nil {
		return ct, fmt.Errorf("ci_trigger override: %w", err)
	}
	return ct, nil
}

func bdFwFlattenPRTrigger(ctx context.Context, ms map[string]interface{}, isYaml bool, prior *buildDefinitionPRTriggerModel) (buildDefinitionPRTriggerModel, error) {
	pt := buildDefinitionPRTriggerModel{UseYAML: types.BoolValue(isYaml)}

	// initial_branch is only meaningful (and only echoed by the service) for a YAML trigger;
	// otherwise keep the configured value.
	initialBranch := defaultPRInitialBranch
	if prior != nil && !prior.InitialBranch.IsNull() && !prior.InitialBranch.IsUnknown() {
		initialBranch = prior.InitialBranch.ValueString()
	}
	branchFilters, _ := ms["branchFilters"].([]interface{})
	if isYaml && len(branchFilters) > 0 {
		if s, ok := branchFilters[0].(string); ok {
			initialBranch = strings.TrimPrefix(s, "+")
		}
	}
	pt.InitialBranch = types.StringValue(initialBranch)

	required, _ := ms["isCommentRequiredForPullRequest"].(bool)
	nonTeamOnly, _ := ms["requireCommentsForNonTeamMembersOnly"].(bool)
	nonContributors, _ := ms["requireCommentsForNonTeamMemberAndNonContributors"].(bool)
	switch {
	case required && nonContributors:
		pt.CommentRequired = types.StringValue(commentRequiredNonTeamAndNonContribute)
	case required && nonTeamOnly:
		pt.CommentRequired = types.StringValue(commentRequiredNonTeamMembers)
	case required:
		pt.CommentRequired = types.StringValue(commentRequiredAll)
	default:
		pt.CommentRequired = types.StringValue(commentRequiredNone)
	}

	forksEnabled, shareSecrets, fullAccess := false, false, false
	if forkMap, ok := ms["forks"].(map[string]interface{}); ok {
		forksEnabled, _ = forkMap["enabled"].(bool)
		shareSecrets, _ = forkMap["allowSecrets"].(bool)
		fullAccess, _ = forkMap["allowFullAccessToken"].(bool)
	}
	var err error
	if pt.Forks, err = bdFwListFrom(ctx, bdFwForksObjType, []buildDefinitionForksModel{{
		Enabled:              types.BoolValue(forksEnabled),
		ShareSecrets:         types.BoolValue(shareSecrets),
		AllowFullAccessToken: types.BoolValue(fullAccess),
	}}); err != nil {
		return pt, fmt.Errorf("pull_request_trigger forks: %w", err)
	}

	if isYaml {
		pt.Override = types.ListValueMust(bdFwPROverrideObjType, []attr.Value{})
		return pt, nil
	}
	autoCancel := true
	if ac, ok := ms["autoCancel"].(bool); ok {
		autoCancel = ac
	}
	branchFilter, err := bdFwFlattenFilters(ctx, ms["branchFilters"], bdFwFilterObjType, bdFwFilterListType)
	if err != nil {
		return pt, fmt.Errorf("pull_request_trigger branch_filter: %w", err)
	}
	pathFilter, err := bdFwFlattenFilters(ctx, ms["pathFilters"], bdFwFilterObjType, bdFwFilterListType)
	if err != nil {
		return pt, fmt.Errorf("pull_request_trigger path_filter: %w", err)
	}
	if pt.Override, err = bdFwListFrom(ctx, bdFwPROverrideObjType, []buildDefinitionPROverrideModel{{
		AutoCancel:   types.BoolValue(autoCancel),
		BranchFilter: branchFilter,
		PathFilter:   pathFilter,
	}}); err != nil {
		return pt, fmt.Errorf("pull_request_trigger override: %w", err)
	}
	return pt, nil
}

func bdFwFlattenCompletionTrigger(ctx context.Context, ms map[string]interface{}) (buildDefinitionCompletionTriggerModel, error) {
	ct := buildDefinitionCompletionTriggerModel{DefinitionID: types.Int64Value(0)}
	if def, ok := ms["definition"].(map[string]interface{}); ok {
		if id, ok := bdFwJSONInt(def["id"]); ok {
			ct.DefinitionID = types.Int64Value(id)
		}
	}
	requires, _ := ms["requiresSuccessfulBuild"].(bool)
	ct.RequiresSuccessfulBuild = types.BoolValue(requires)
	var err error
	if ct.BranchFilter, err = bdFwFlattenFilters(ctx, ms["branchFilters"], bdFwFilterObjType, bdFwFilterListType); err != nil {
		return ct, fmt.Errorf("build_completion_trigger branch_filter: %w", err)
	}
	return ct, nil
}

func bdFwFlattenGatedTrigger(ctx context.Context, ms map[string]interface{}) (buildDefinitionGatedTriggerModel, error) {
	runCI, _ := ms["runContinuousIntegration"].(bool)
	useMappings, _ := ms["useWorkspaceMappings"].(bool)
	gt := buildDefinitionGatedTriggerModel{
		RunContinuousIntegration: types.BoolValue(runCI),
		UseWorkspaceMappings:     types.BoolValue(useMappings),
	}
	var err error
	if gt.PathFilter, err = bdFwFlattenFilters(ctx, ms["pathFilters"], bdFwFilterObjType, bdFwFilterListType); err != nil {
		return gt, fmt.Errorf("gated_check_in_trigger path_filter: %w", err)
	}
	return gt, nil
}

// bdFwFlattenFilters converts an API branch/path filter slice ([]string with "+"/"-" prefix)
// into a types.List holding one filter object (or an empty list when there are no filters).
func bdFwFlattenFilters(ctx context.Context, raw interface{}, filterObjType types.ObjectType, _ types.ListType) (types.List, error) {
	emptyList := types.ListValueMust(filterObjType, []attr.Value{})
	rawSlice, ok := raw.([]interface{})
	if !ok || len(rawSlice) == 0 {
		return emptyList, nil
	}

	var include, exclude []string
	for _, v := range rawSlice {
		s, ok := v.(string)
		if !ok {
			continue
		}
		if strings.HasPrefix(s, "-") {
			exclude = append(exclude, strings.TrimPrefix(s, "-"))
		} else {
			include = append(include, strings.TrimPrefix(s, "+"))
		}
	}

	inclListVal, diags := types.ListValueFrom(ctx, types.StringType, include)
	if diags.HasError() {
		return emptyList, fmt.Errorf("include filter list")
	}
	exclListVal, diags := types.ListValueFrom(ctx, types.StringType, exclude)
	if diags.HasError() {
		return emptyList, fmt.Errorf("exclude filter list")
	}
	listVal, diags := types.ListValueFrom(ctx, filterObjType, []buildDefinitionFilterModel{{Include: inclListVal, Exclude: exclListVal}})
	if diags.HasError() {
		return emptyList, fmt.Errorf("filter model list")
	}
	return listVal, nil
}
