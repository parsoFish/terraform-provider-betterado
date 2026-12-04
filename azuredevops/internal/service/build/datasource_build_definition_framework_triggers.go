package build

// datasource_build_definition_framework_triggers.go — the trigger and designer-job attributes of
// data.betterado_build_definition: the full ci_trigger, pull_request_trigger and
// gated_check_in_trigger, and the server execution options of the designer jobs.
//
// The nested objects are the resource's own (bdFwCIObjType, bdFwPRObjType, bdFwGatedObjType), so
// one flatten serves both the resource and the data source.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/model"
)

var (
	bddsDsJobTargetObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"server_execution_options_type": types.StringType,
	}}
	bddsDsJobObjType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"target": types.ListType{ElemType: bddsDsJobTargetObjType},
	}}
)

// bddsDsFilterListAttribute is the computed include/exclude filter list (branch and path filters).
func bddsDsFilterListAttribute(description string) schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: description,
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"include": schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Patterns to include."},
			"exclude": schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Patterns to exclude."},
		}},
	}
}

func bddsDsCITriggerAttribute() schema.Attribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: "The continuous integration trigger configuration.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"use_yaml": schema.BoolAttribute{Computed: true, Description: "Whether the YAML-defined trigger is used."},
			"override": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The trigger settings of the definition; empty when the YAML-defined trigger is used.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"batch":                            schema.BoolAttribute{Computed: true, Description: "Whether changes are batched while a build is in progress."},
					"max_concurrent_builds_per_branch": schema.Int64Attribute{Computed: true, Description: "The maximum number of concurrent builds per branch."},
					"polling_interval":                 schema.Int64Attribute{Computed: true, Description: "The polling interval in seconds."},
					"polling_job_id":                   schema.StringAttribute{Computed: true, Description: "The polling job ID."},
					"branch_filter":                    bddsDsFilterListAttribute("The branch filter."),
					"path_filter":                      bddsDsFilterListAttribute("The path filter."),
				}},
			},
		}},
	}
}

func bddsDsPRTriggerAttribute() schema.Attribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: "The pull request trigger configuration.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"use_yaml": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the YAML-defined PR trigger is used.",
			},
			"initial_branch": schema.StringAttribute{
				Computed:    true,
				Description: "The initial branch used for PR triggers. Only reported when the YAML-defined trigger is used.",
			},
			"comment_required": schema.StringAttribute{
				Computed:    true,
				Description: "Whether a comment is required to trigger the PR build.",
			},
			"override": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The trigger settings of the definition; empty when the YAML-defined trigger is used.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"auto_cancel":   schema.BoolAttribute{Computed: true, Description: "Whether pending builds are cancelled when new commits are pushed."},
					"branch_filter": bddsDsFilterListAttribute("The branch filter."),
					"path_filter":   bddsDsFilterListAttribute("The path filter."),
				}},
			},
			"forks": schema.ListNestedAttribute{
				Computed:    true,
				Description: "How pull requests from forks are built.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"enabled":                 schema.BoolAttribute{Computed: true, Description: "Whether fork-based pull request builds are enabled."},
					"share_secrets":           schema.BoolAttribute{Computed: true, Description: "Whether secrets are shared with fork builds."},
					"allow_full_access_token": schema.BoolAttribute{Computed: true, Description: "Whether fork builds get a full-access token."},
				}},
			},
		}},
	}
}

func bddsDsGatedTriggerAttribute() schema.Attribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: "The gated check-in trigger (TFVC repositories only); empty when the definition has none.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"run_continuous_integration": schema.BoolAttribute{Computed: true, Description: "Whether CI triggers run after the gated check-in succeeds."},
			"use_workspace_mappings":     schema.BoolAttribute{Computed: true, Description: "Whether workspace mappings are considered when deciding whether to build."},
			"path_filter":                bddsDsFilterListAttribute("The path filter."),
		}},
	}
}

func bddsDsJobsAttribute() schema.Attribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: "The jobs (phases) of a classic designer pipeline; empty for a YAML pipeline.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"target": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Where the job runs.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"server_execution_options_type": schema.StringAttribute{
						Computed: true,
						Description: "The execution options type of an agentless (server) job: `None`, `Multi-Configuration` or `Multi-Agent`. " +
							"Null for a job that runs on an agent.",
					},
				}},
			},
		}},
	}
}

// bddsDsFlattenTriggers maps the CI, pull request and gated check-in triggers. It reuses the
// resource's flatten; the service echoes initial_branch only for a YAML trigger, so for a
// definition trigger it is reported as null rather than as the resource's configuration default.
func bddsDsFlattenTriggers(ctx context.Context, triggers []interface{}) (ci, pr, gated types.List, err error) {
	scratch := buildDefinitionModel{}
	if err = (&BuildDefinitionResource{}).flattenTriggersIntoModel(ctx, triggers, &scratch); err != nil {
		return ci, pr, gated, err
	}
	var prs []buildDefinitionPRTriggerModel
	if diags := scratch.PullRequestTrigger.ElementsAs(ctx, &prs, false); diags.HasError() {
		return ci, pr, gated, fmt.Errorf("reading pull request triggers: %s", diags)
	}
	for i := range prs {
		if !prs[i].UseYAML.ValueBool() {
			prs[i].InitialBranch = types.StringNull()
		}
	}
	if pr, err = bdFwListFrom(ctx, bdFwPRObjType, prs); err != nil {
		return ci, pr, gated, fmt.Errorf("pull_request_trigger: %w", err)
	}
	return scratch.CITrigger, pr, scratch.GatedCheckInTrigger, nil
}

// bddsDsFlattenJobs maps the designer phases of the process onto jobs. A process without phases
// (a YAML pipeline) yields an empty list.
func bddsDsFlattenJobs(ctx context.Context, process interface{}) (types.List, error) {
	empty := types.ListValueMust(bddsDsJobObjType, []attr.Value{})
	pm, ok := process.(map[string]interface{})
	if !ok {
		return empty, nil
	}
	phases, _ := pm["phases"].([]interface{})
	jobs := make([]attr.Value, 0, len(phases))
	for i, raw := range phases {
		phase, ok := raw.(map[string]interface{})
		if !ok {
			return empty, fmt.Errorf("phase %d of the process is not an object", i)
		}
		target, _ := phase["target"].(map[string]interface{})
		serverType := types.StringNull()
		if targetType, ok := bdFwProcIntValue(target, "type"); ok && targetType != 1 {
			// A server job carries its execution options type; an agent job's are its own block.
			exec, _ := target["executionOptions"].(map[string]interface{})
			execType, _ := bdFwProcIntValue(exec, "type")
			name, known := model.JobExecutionOptionsTypValueTypeMap[execType]
			if !known {
				return empty, fmt.Errorf("phase %d: unknown execution options type %d", i, execType)
			}
			serverType = types.StringValue(name)
		}
		targetObj := types.ObjectValueMust(bddsDsJobTargetObjType.AttrTypes, map[string]attr.Value{"server_execution_options_type": serverType})
		jobs = append(jobs, types.ObjectValueMust(bddsDsJobObjType.AttrTypes, map[string]attr.Value{
			"target": types.ListValueMust(bddsDsJobTargetObjType, []attr.Value{targetObj}),
		}))
	}
	return types.ListValueMust(bddsDsJobObjType, jobs), nil
}
