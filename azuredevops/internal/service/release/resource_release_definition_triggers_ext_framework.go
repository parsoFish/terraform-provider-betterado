package release

// resource_release_definition_triggers_ext_framework.go — schema, expand and flatten
// helpers for the release trigger attributes added on top of the base
// betterado_release_definition resource: per-branch cd_artifact_trigger conditions,
// the package trigger, the pull request trigger's status policy name and explicit code
// repository reference, and the schedule trigger's server-assigned job id.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// releaseDefinitionCdTriggerConditionModel maps one ArtifactFilter of an artifactSource trigger.
type releaseDefinitionCdTriggerConditionModel struct {
	SourceBranch                types.String `tfsdk:"source_branch"`
	Tags                        types.List   `tfsdk:"tags"`
	UseBuildDefinitionBranch    types.Bool   `tfsdk:"use_build_definition_branch"`
	CreateReleaseOnBuildTagging types.Bool   `tfsdk:"create_release_on_build_tagging"`
}

// releaseDefinitionPackageTriggerModel maps the ADO "package" trigger.
type releaseDefinitionPackageTriggerModel struct {
	Alias types.String `tfsdk:"alias"`
}

var releaseDefinitionCdTriggerConditionAttrTypes = map[string]attr.Type{
	"source_branch":                   types.StringType,
	"tags":                            types.ListType{ElemType: types.StringType},
	"use_build_definition_branch":     types.BoolType,
	"create_release_on_build_tagging": types.BoolType,
}

var releaseDefinitionPackageTriggerAttrTypes = map[string]attr.Type{
	"alias": types.StringType,
}

var releaseDefinitionCodeRepositoryReferenceAttrTypes = map[string]attr.Type{
	"system_type":          types.StringType,
	"repository_reference": types.MapType{ElemType: types.StringType},
}

// releaseDefinitionPullRequestSystemTypes are the PullRequestSystemType values of the API.
var releaseDefinitionPullRequestSystemTypes = []string{"none", "tfsGit", "gitHub"}

// releaseDefinitionCdTriggerConditionsAttribute is the per-branch trigger_conditions attribute of
// cd_artifact_trigger.
func releaseDefinitionCdTriggerConditionsAttribute() schema.Attribute {
	return schema.ListNestedAttribute{
		Optional: true,
		Computed: true,
		MarkdownDescription: "Per-branch trigger conditions (one ArtifactFilter per entry), for filters that differ between " +
			"branches. Mutually exclusive with `branch_filters`, `tag_filter`, `use_build_definition_branch` and " +
			"`create_release_on_build_tagging`, which apply the same filter to every branch. Always populated on read.",
		Validators: []validator.List{
			listvalidator.ConflictsWith(
				path.MatchRelative().AtParent().AtName("branch_filters"),
				path.MatchRelative().AtParent().AtName("tag_filter"),
				path.MatchRelative().AtParent().AtName("use_build_definition_branch"),
				path.MatchRelative().AtParent().AtName("create_release_on_build_tagging"),
			),
		},
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"source_branch": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Source branch the condition applies to (e.g. `refs/heads/main`).",
				},
				"tags": schema.ListAttribute{
					Optional:            true,
					Computed:            true,
					ElementType:         types.StringType,
					MarkdownDescription: "Build tags that must be present on this branch to trigger.",
				},
				"use_build_definition_branch": schema.BoolAttribute{
					Optional:            true,
					Computed:            true,
					Default:             staticBool(false),
					MarkdownDescription: "Use the build definition's default branch as the source branch for this condition.",
				},
				"create_release_on_build_tagging": schema.BoolAttribute{
					Optional:            true,
					Computed:            true,
					Default:             staticBool(false),
					MarkdownDescription: "Create a release when a build on this branch is tagged.",
				},
			},
		},
	}
}

// releaseDefinitionPackageTriggerAttribute is the package_trigger list of the triggers block.
func releaseDefinitionPackageTriggerAttribute() schema.Attribute {
	return schema.ListNestedAttribute{
		Optional:            true,
		Computed:            true,
		PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
		MarkdownDescription: "Package (feed) trigger (triggerType=package).",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"alias": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Alias of the artifact whose new package versions trigger a release.",
				},
			},
		},
	}
}

// releaseDefinitionCodeRepositoryReferenceAttribute is the explicit code repository of a
// pull_request_trigger.
func releaseDefinitionCodeRepositoryReferenceAttribute() schema.Attribute {
	return schema.SingleNestedAttribute{
		Optional: true,
		Computed: true,
		MarkdownDescription: "Explicit code repository the pull request trigger listens to, for artifacts that carry no " +
			"repository themselves. For `tfsGit` the reference holds `pullRequestProjectId` and `pullRequestRepositoryId`. " +
			"Read back as `none` with an empty reference when the trigger derives it from the artifact.",
		Attributes: map[string]schema.Attribute{
			"system_type": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Repository system: `none`, `tfsGit` or `gitHub`.",
				Validators:          []validator.String{stringvalidator.OneOf(releaseDefinitionPullRequestSystemTypes...)},
			},
			"repository_reference": schema.MapAttribute{
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Repository reference values keyed by input name (each is the `value` of a ReleaseManagementInputValue).",
			},
		},
	}
}

// releaseDefinitionExpandCdTriggerConditions returns the explicit per-branch conditions and true
// when trigger_conditions is configured; false when the trigger-wide attributes apply instead.
func releaseDefinitionExpandCdTriggerConditions(ctx context.Context, list types.List) ([]map[string]interface{}, bool) {
	if list.IsNull() || list.IsUnknown() {
		return nil, false
	}
	var models []releaseDefinitionCdTriggerConditionModel
	if d := list.ElementsAs(ctx, &models, false); d.HasError() || len(models) == 0 {
		return nil, false
	}
	conditions := make([]map[string]interface{}, 0, len(models))
	for _, m := range models {
		cond := map[string]interface{}{"sourceBranch": m.SourceBranch.ValueString()}
		if !m.Tags.IsNull() && !m.Tags.IsUnknown() {
			var tags []string
			if d := m.Tags.ElementsAs(ctx, &tags, false); !d.HasError() && len(tags) > 0 {
				cond["tags"] = tags
			}
		}
		if m.UseBuildDefinitionBranch.ValueBool() {
			cond["useBuildDefinitionBranch"] = true
		}
		if m.CreateReleaseOnBuildTagging.ValueBool() {
			cond["createReleaseOnBuildTagging"] = true
		}
		conditions = append(conditions, cond)
	}
	return conditions, true
}

// releaseDefinitionFlattenCdTriggerConditions maps every ArtifactFilter of an artifactSource trigger.
func releaseDefinitionFlattenCdTriggerConditions(conds []interface{}) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elemType := types.ObjectType{AttrTypes: releaseDefinitionCdTriggerConditionAttrTypes}
	objs := make([]attr.Value, 0, len(conds))
	for _, c := range conds {
		cm, ok := c.(map[string]interface{})
		if !ok {
			continue
		}
		branch, _ := cm["sourceBranch"].(string)
		tagVals := []attr.Value{}
		if v, ok := cm["tags"].([]interface{}); ok {
			for _, tag := range v {
				if s, ok := tag.(string); ok {
					tagVals = append(tagVals, types.StringValue(s))
				}
			}
		}
		tags, d := types.ListValue(types.StringType, tagVals)
		diags.Append(d...)
		useBranch, _ := cm["useBuildDefinitionBranch"].(bool)
		onTagging, _ := cm["createReleaseOnBuildTagging"].(bool)
		obj, d := types.ObjectValue(releaseDefinitionCdTriggerConditionAttrTypes, map[string]attr.Value{
			"source_branch":                   types.StringValue(branch),
			"tags":                            tags,
			"use_build_definition_branch":     types.BoolValue(useBranch),
			"create_release_on_build_tagging": types.BoolValue(onTagging),
		})
		diags.Append(d...)
		objs = append(objs, obj)
	}
	list, d := types.ListValue(elemType, objs)
	diags.Append(d...)
	return list, diags
}

// releaseDefinitionExpandPackageTriggers builds the raw package triggers.
func releaseDefinitionExpandPackageTriggers(ctx context.Context, list types.List) ([]interface{}, error) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var models []releaseDefinitionPackageTriggerModel
	if d := list.ElementsAs(ctx, &models, false); d.HasError() {
		return nil, fmt.Errorf("decoding package_trigger: %s", d)
	}
	result := make([]interface{}, 0, len(models))
	for _, m := range models {
		result = append(result, map[string]interface{}{
			"triggerType": "package",
			"alias":       m.Alias.ValueString(),
		})
	}
	return result, nil
}

// releaseDefinitionExpandPullRequestExtras adds the status policy name and the explicit code
// repository reference of a pull request trigger to its raw trigger entry and configuration.
func releaseDefinitionExpandPullRequestExtras(ctx context.Context, pr pullRequestTriggerModel, trigEntry, prConfig map[string]interface{}) error {
	if !pr.StatusPolicyName.IsNull() && !pr.StatusPolicyName.IsUnknown() && pr.StatusPolicyName.ValueString() != "" {
		trigEntry["statusPolicyName"] = pr.StatusPolicyName.ValueString()
	}
	if pr.CodeRepositoryReference.IsNull() || pr.CodeRepositoryReference.IsUnknown() {
		return nil
	}
	var ref struct {
		SystemType          types.String `tfsdk:"system_type"`
		RepositoryReference types.Map    `tfsdk:"repository_reference"`
	}
	if d := pr.CodeRepositoryReference.As(ctx, &ref, basetypes.ObjectAsOptions{}); d.HasError() {
		return fmt.Errorf("decoding code_repository_reference: %s", d)
	}
	out := map[string]interface{}{}
	if !ref.SystemType.IsNull() && !ref.SystemType.IsUnknown() {
		out["systemType"] = ref.SystemType.ValueString()
	}
	if !ref.RepositoryReference.IsNull() && !ref.RepositoryReference.IsUnknown() {
		var values map[string]string
		if d := ref.RepositoryReference.ElementsAs(ctx, &values, false); d.HasError() {
			return fmt.Errorf("decoding code_repository_reference.repository_reference: %s", d)
		}
		inputs := make(map[string]interface{}, len(values))
		for k, v := range values {
			inputs[k] = map[string]interface{}{"value": v}
		}
		out["repositoryReference"] = inputs
	}
	prConfig["codeRepositoryReference"] = out
	return nil
}

// releaseDefinitionFlattenCodeRepositoryReference maps pullRequestConfiguration.codeRepositoryReference.
// It is null when the API did not return one.
func releaseDefinitionFlattenCodeRepositoryReference(raw interface{}) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	null := types.ObjectNull(releaseDefinitionCodeRepositoryReferenceAttrTypes)
	ref, ok := raw.(map[string]interface{})
	if !ok {
		return null, nil
	}
	systemType, _ := ref["systemType"].(string)
	if systemType == "" {
		systemType = "none"
	}
	values := map[string]attr.Value{}
	if inputs, ok := ref["repositoryReference"].(map[string]interface{}); ok {
		for k, v := range inputs {
			if input, ok := v.(map[string]interface{}); ok {
				if s, ok := input["value"].(string); ok {
					values[k] = types.StringValue(s)
				}
			}
		}
	}
	refMap, d := types.MapValue(types.StringType, values)
	diags.Append(d...)
	obj, d := types.ObjectValue(releaseDefinitionCodeRepositoryReferenceAttrTypes, map[string]attr.Value{
		"system_type":          types.StringValue(systemType),
		"repository_reference": refMap,
	})
	diags.Append(d...)
	return obj, diags
}
