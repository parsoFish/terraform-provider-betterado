package build

// resource_build_definition_framework_schema.go — Schema() for betterado_build_definition.

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

// bdFwFilterBlock is the shared include/exclude filter block used for branch and path filters.
func bdFwFilterBlock(description string) schema.ListNestedBlock {
	return schema.ListNestedBlock{
		Description: description,
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"include": schema.ListAttribute{
					Optional:    true,
					ElementType: types.StringType,
					Description: "List of branch/path patterns to include.",
				},
				"exclude": schema.ListAttribute{
					Optional:    true,
					ElementType: types.StringType,
					Description: "List of branch/path patterns to exclude.",
				},
			},
		},
		Validators: []validator.List{listvalidator.SizeAtMost(1)},
	}
}

// bdFwRequiredFilterBlock is a filter block that must be present exactly once.
func bdFwRequiredFilterBlock(description string) schema.ListNestedBlock {
	b := bdFwFilterBlock(description)
	b.Validators = []validator.List{listvalidator.SizeBetween(1, 1)}
	return b
}

func (r *BuildDefinitionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a build (pipeline) definition within an Azure DevOps project.",
		Attributes:  bdFwTopLevelAttributes(),
		Blocks:      bdFwBlocks(),
	}
}

func bdFwTopLevelAttributes() map[string]schema.Attribute {
	attrs := bdFwCoreAttributes()
	for name, a := range bdFwComputedAttributes() {
		attrs[name] = a
	}
	for name, a := range bdFwReferenceAttributes() {
		attrs[name] = a
	}
	return attrs
}

func bdFwCoreAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:      true,
			Description:   "The ID of the build definition.",
			PlanModifiers: []planmodifier.String{bdFwUseStateForUnknown()},
		},
		"name": schema.StringAttribute{
			Required:    true,
			Description: "The name of the build definition.",
			Validators:  []validator.String{bdFwStringNotWhitespace{}},
		},
		"project_id": schema.StringAttribute{
			Required:      true,
			Description:   "The ID of the project the build definition belongs to.",
			PlanModifiers: []planmodifier.String{bdFwRequiresReplace()},
		},
		// revision changes on every update, so it carries no UseStateForUnknown: the framework
		// marks it unknown whenever the plan has a diff and keeps the stored value otherwise.
		"revision": schema.Int64Attribute{
			Computed:    true,
			Description: "The revision number of the build definition.",
		},
		"path": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Description: `The folder path of the build definition (e.g. "\\MyFolder"). Defaults to "\".`,
			Default:     bdFwStaticString(`\`),
			Validators:  []validator.String{bdFwPathValidator{}},
		},
		"agent_pool_name": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Description: "The name of the agent pool to use for builds.",
			Default:     bdFwStaticString("Azure Pipelines"),
		},
		"agent_specification": schema.StringAttribute{
			Optional: true,
			Description: "The agent specification (image identifier) sent as `process.target.agentSpecification`. " +
				"Azure DevOps Services ignores it for YAML pipelines (the image comes from the pipeline YAML) and honours it " +
				"only for classic designer pipelines, so the configured value is kept in state.",
		},
		"job_authorization_scope": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Description: "The authorization scope for the job. Valid values: `projectCollection`, `project`.",
			Default:     bdFwStaticString("projectCollection"),
			Validators: []validator.String{
				bdFwStringOneOf{values: []string{
					string(build.BuildAuthorizationScopeValues.ProjectCollection),
					string(build.BuildAuthorizationScopeValues.Project),
				}},
			},
		},
		"queue_status": schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Description: "The queue status of the build definition. Valid values: `enabled`, `paused`, `disabled`.",
			Default:     bdFwStaticString("enabled"),
			Validators: []validator.String{
				bdFwStringOneOf{values: []string{
					string(build.DefinitionQueueStatusValues.Enabled),
					string(build.DefinitionQueueStatusValues.Paused),
					string(build.DefinitionQueueStatusValues.Disabled),
				}},
			},
		},
		"skip_first_run": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Description: "If true (default), the first run of the pipeline is skipped after creation. Set to false to trigger an immediate pipeline run on Create.",
			Default:     bdFwStaticBool(true),
		},
		"description": schema.StringAttribute{
			Optional:    true,
			Description: "A free-text description of the build definition.",
		},
		"build_number_format": schema.StringAttribute{
			Optional:      true,
			Computed:      true,
			Description:   "The build number (run name) format, for example `$(Date:yyyyMMdd)$(Rev:.r)`.",
			PlanModifiers: []planmodifier.String{bdFwKeepStateForUnknown()},
		},
		"badge_enabled": schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Description: "Whether the status badge is enabled for the build definition. Defaults to `false`.",
			Default:     bdFwStaticBool(false),
		},
		"job_timeout_in_minutes": schema.Int64Attribute{
			Optional:      true,
			Computed:      true,
			Description:   "The job execution timeout in minutes for builds queued against the definition.",
			Validators:    []validator.Int64{int64validator.AtLeast(0)},
			PlanModifiers: []planmodifier.Int64{bdFwKeepStateForUnknownInt64()},
		},
		"job_cancel_timeout_in_minutes": schema.Int64Attribute{
			Optional:      true,
			Computed:      true,
			Description:   "The job cancel timeout in minutes for builds cancelled by a user.",
			Validators:    []validator.Int64{int64validator.AtLeast(0)},
			PlanModifiers: []planmodifier.Int64{bdFwKeepStateForUnknownInt64()},
		},
		"comment": schema.StringAttribute{
			Optional:    true,
			Description: "The revision comment saved with the definition on every create and update.",
		},
		"demands": schema.ListAttribute{
			Optional:    true,
			ElementType: types.StringType,
			Description: "Definition-level agent demands, each in the pipeline-YAML demand syntax (for example `npm` or `Agent.Version -gtVersion 2.0.0`).",
		},
		"drop_location": schema.StringAttribute{
			Optional: true,
			Description: "The drop location of the definition. Azure DevOps Services does not echo this value for YAML " +
				"pipelines, so the configured value is kept in state.",
		},
		"process_type": schema.Int64Attribute{
			Optional: true,
			Computed: true,
			Description: "The process type of the definition: `1` for a classic designer pipeline (needs `jobs`) or `2` for a YAML " +
				"pipeline (no `jobs`). Derived from `jobs` when unset. Docker (3) and just-in-time (4) processes cannot be authored here.",
			Validators: []validator.Int64{int64validator.OneOf(designerProcessType, yamlProcessType)},
		},
		"properties": schema.MapAttribute{
			Optional:      true,
			Computed:      true,
			ElementType:   types.StringType,
			Description:   "The definition's property bag: free-form string keys and values stored with the definition.",
			PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
		},
		"agent_pool_id": schema.Int64Attribute{
			Computed:    true,
			Description: "The ID of the agent pool the definition resolved to.",
		},
		"agent_pool_is_hosted": schema.BoolAttribute{
			Computed:    true,
			Description: "Whether the agent pool the definition resolved to is Microsoft-hosted.",
		},
		"authored_by": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The identity that authored the current revision of the definition.",
			Attributes: map[string]schema.Attribute{
				"id":           schema.StringAttribute{Computed: true, Description: "The identity ID."},
				"display_name": schema.StringAttribute{Computed: true, Description: "The identity display name."},
				"unique_name":  schema.StringAttribute{Computed: true, Description: "The identity unique name."},
			},
		},
		"created_date": schema.StringAttribute{
			Computed:    true,
			Description: "The creation timestamp (RFC 3339) of the current revision of the definition.",
		},
		"draft_of": schema.SingleNestedAttribute{
			Computed:      true,
			Description:   "The definition this definition is a draft of, if it is a draft.",
			PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
			Attributes: map[string]schema.Attribute{
				"id":   schema.Int64Attribute{Computed: true, Description: "The referenced definition ID."},
				"name": schema.StringAttribute{Computed: true, Description: "The referenced definition name."},
			},
		},
		"latest_build": schema.SingleNestedAttribute{
			Computed: true,
			Description: "The most recent build of the definition (any state), null until the definition has been run. " +
				"Refreshed on every read; it is not a setting.",
			Attributes:    bdFwLatestBuildAttributes(),
			PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
		},
		"drafts": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The drafts of this definition, if it is not itself a draft.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"id":   schema.Int64Attribute{Computed: true, Description: "The draft definition ID."},
					"name": schema.StringAttribute{Computed: true, Description: "The draft definition name."},
				},
			},
		},
	}
}

func bdFwBlocks() map[string]schema.Block {
	return map[string]schema.Block{
		"variable":                 bdFwVariableBlock(),
		"repository":               bdFwRepositoryBlock(),
		"ci_trigger":               bdFwCITriggerBlock(),
		"pull_request_trigger":     bdFwPRTriggerBlock(),
		"build_completion_trigger": bdFwCompletionTriggerBlock(),
		"gated_check_in_trigger":   bdFwGatedTriggerBlock(),
		"schedules":                bdFwSchedulesBlock(),
		"jobs":                     bdFwJobsBlock(),
		"option":                   bdFwOptionBlock(),
		"retention_rule":           bdFwRetentionRuleBlock(),
		"process_parameters":       bdFwProcessParametersBlock(),
	}
}

// bdFwVariableBlock is a set block: its optional attributes are deliberately not Computed and
// carry no schema defaults, because a defaulted/computed attribute inside a set element makes the
// planned element differ from the stored one on every plan. The defaults (empty value, not secret,
// override allowed) are applied in expand and folded back to null in flatten.
func bdFwVariableBlock() schema.Block {
	return schema.SetNestedBlock{
		Description: "A set of variable blocks to set on the build definition.",
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"name": schema.StringAttribute{
					Required:    true,
					Description: "The name of the variable.",
					Validators:  []validator.String{bdFwStringNotWhitespace{}},
				},
				"value": schema.StringAttribute{
					Optional:    true,
					Description: "The value of the variable. Defaults to an empty string.",
				},
				"secret_value": schema.StringAttribute{
					Optional:    true,
					Sensitive:   true,
					Description: "The secret value of the variable (when is_secret is true).",
				},
				"is_secret": schema.BoolAttribute{
					Optional:    true,
					Description: "Whether the variable is secret. Defaults to `false`.",
				},
				"allow_override": schema.BoolAttribute{
					Optional:    true,
					Description: "Whether the variable can be overridden at queue time. Defaults to `true`.",
				},
			},
		},
	}
}

func bdFwRepositoryBlock() schema.Block {
	return schema.ListNestedBlock{
		Description: "The repository block describing the source repository for the pipeline.",
		Validators:  []validator.List{listvalidator.IsRequired(), listvalidator.SizeBetween(1, 1)},
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"yml_path": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Description: "The path of the YAML pipeline file in the repository.",
					Default:     bdFwStaticString(""),
				},
				"repo_id": schema.StringAttribute{
					Required:    true,
					Description: "The ID of the repository.",
				},
				"repo_type": schema.StringAttribute{
					Required:    true,
					Description: "The type of repository (GitHub, TfsGit, TfsVersionControl, Bitbucket, GitHubEnterprise, Git).",
					Validators: []validator.String{
						bdFwStringOneOf{values: []string{"GitHub", "TfsGit", "TfsVersionControl", "Bitbucket", "GitHubEnterprise", "Git"}},
					},
				},
				"branch_name": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Description: "The default branch of the repository.",
					Default:     bdFwStaticString("master"),
				},
				"service_connection_id": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Description: "The ID of the service connection to use for the repository.",
					Default:     bdFwStaticString(""),
				},
				"github_enterprise_url": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Description: "The URL of the GitHub Enterprise instance. Conflicts with url.",
					Default:     bdFwStaticString(""),
				},
				"url": schema.StringAttribute{
					Optional:      true,
					Computed:      true,
					Description:   "The URL of the repository. Conflicts with github_enterprise_url.",
					PlanModifiers: []planmodifier.String{bdFwKeepWhileRepoUnchanged()},
				},
				"report_build_status": schema.BoolAttribute{
					Optional:    true,
					Computed:    true,
					Description: "Whether to report the build status to the repository host.",
					Default:     bdFwStaticBool(true),
				},
				"name": schema.StringAttribute{
					Computed: true,
					Description: "The repository name as reported by the service (for Azure Repos the repository's own name, " +
						"for GitHub the `owner/repo` full name). It is derived from `repo_id` and cannot be set.",
					PlanModifiers: []planmodifier.String{bdFwKeepWhileRepoUnchanged()},
				},
				"checkout_submodules": schema.BoolAttribute{
					Optional:      true,
					Computed:      true,
					Description:   "Whether to check out submodules. The service defaults to `false`.",
					PlanModifiers: []planmodifier.Bool{bdFwKeepStateForUnknownBool()},
				},
				"clean": schema.StringAttribute{
					Optional:      true,
					Computed:      true,
					Description:   "Whether to clean the target folder before getting the code: `true` or `false`. Unset by default.",
					Validators:    []validator.String{bdFwStringOneOf{values: []string{"true", "false"}}},
					PlanModifiers: []planmodifier.String{bdFwKeepStateForUnknown()},
				},
				"root_folder": schema.StringAttribute{
					Optional:      true,
					Computed:      true,
					Description:   "The root folder of the repository (the server path for Team Foundation Version Control).",
					PlanModifiers: []planmodifier.String{bdFwKeepStateForUnknown()},
				},
				"properties": schema.MapAttribute{
					Optional:    true,
					Computed:    true,
					ElementType: types.StringType,
					Description: "Further repository properties the service stores with the definition, for example `fetchDepth`, " +
						"`gitLfsSupport`, `labelSources` or `checkoutNestedSubmodules`. `connectedServiceId` and `reportBuildStatus` " +
						"have their own attributes. Only the keys you set are tracked once you set any.",
					Validators:    []validator.Map{mapvalidator.KeysAre(stringvalidator.NoneOf("connectedServiceId", "reportBuildStatus"))},
					PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
				},
			},
		},
	}
}

func bdFwCITriggerBlock() schema.Block {
	return schema.ListNestedBlock{
		Description: "A block for configuring the continuous integration trigger.",
		Validators:  []validator.List{listvalidator.SizeAtMost(1)},
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"use_yaml": schema.BoolAttribute{
					Optional:    true,
					Computed:    true,
					Description: "Whether to use the YAML-defined trigger. Conflicts with override.",
					Default:     bdFwStaticBool(false),
				},
			},
			Blocks: map[string]schema.Block{
				"override": schema.ListNestedBlock{
					Description: "Override block for CI trigger settings (conflicts with use_yaml).",
					Validators:  []validator.List{listvalidator.SizeAtMost(1)},
					NestedObject: schema.NestedBlockObject{
						Attributes: map[string]schema.Attribute{
							"batch": schema.BoolAttribute{
								Optional:    true,
								Computed:    true,
								Description: "Whether to batch changes while a build is in progress.",
								Default:     bdFwStaticBool(true),
							},
							"max_concurrent_builds_per_branch": schema.Int64Attribute{
								Optional:    true,
								Computed:    true,
								Description: "The maximum number of concurrent builds per branch.",
								Default:     bdFwStaticInt64(1),
							},
							"polling_interval": schema.Int64Attribute{
								Optional:    true,
								Description: "The polling interval in seconds.",
							},
							"polling_job_id": schema.StringAttribute{
								Computed:      true,
								Description:   "The polling job ID (computed).",
								PlanModifiers: []planmodifier.String{bdFwUseStateForUnknown()},
							},
						},
						Blocks: map[string]schema.Block{
							"branch_filter": bdFwRequiredFilterBlock("Branch filter block."),
							"path_filter":   bdFwFilterBlock("Path filter block."),
						},
					},
				},
			},
		},
	}
}

func bdFwPRTriggerBlock() schema.Block {
	return schema.ListNestedBlock{
		Description: "A block for configuring the pull request trigger.",
		Validators:  []validator.List{listvalidator.SizeAtMost(1)},
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"use_yaml": schema.BoolAttribute{
					Optional:    true,
					Computed:    true,
					Description: "Whether to use the YAML-defined PR trigger. Conflicts with override.",
					Default:     bdFwStaticBool(false),
				},
				"initial_branch": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Description: "The initial branch to use for PR triggers when use_yaml is true.",
					Default:     bdFwStaticString("Managed by Terraform"),
				},
				"comment_required": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Description: "Whether a comment is required to trigger the PR build. Valid values: ``, `All`, `NonTeamMembers`, `NonTeamMembersAndNonContributors`.",
					Default:     bdFwStaticString(""),
					Validators:  []validator.String{bdFwStringOneOf{values: bdFwCommentRequiredValues}},
				},
			},
			Blocks: map[string]schema.Block{
				"override": schema.ListNestedBlock{
					Description: "Override block for PR trigger settings (conflicts with use_yaml).",
					Validators:  []validator.List{listvalidator.SizeAtMost(1)},
					NestedObject: schema.NestedBlockObject{
						Attributes: map[string]schema.Attribute{
							"auto_cancel": schema.BoolAttribute{
								Optional:    true,
								Computed:    true,
								Description: "Whether to auto-cancel pending builds when new commits are pushed.",
								Default:     bdFwStaticBool(true),
							},
						},
						Blocks: map[string]schema.Block{
							"branch_filter": bdFwRequiredFilterBlock("Branch filter block."),
							"path_filter":   bdFwFilterBlock("Path filter block."),
						},
					},
				},
				"forks": schema.ListNestedBlock{
					Description: "Forks settings for the pull request trigger.",
					Validators:  []validator.List{listvalidator.IsRequired(), listvalidator.SizeBetween(1, 1)},
					NestedObject: schema.NestedBlockObject{
						Attributes: map[string]schema.Attribute{
							"enabled": schema.BoolAttribute{
								Required:    true,
								Description: "Whether fork-based pull request builds are enabled.",
							},
							"share_secrets": schema.BoolAttribute{
								Required:    true,
								Description: "Whether secrets are shared with fork builds.",
							},
							"allow_full_access_token": schema.BoolAttribute{
								Optional:    true,
								Computed:    true,
								Description: "Whether fork builds get a full-access token instead of a scoped-down one. Defaults to `false`.",
								Default:     bdFwStaticBool(false),
							},
						},
					},
				},
			},
		},
	}
}

func bdFwCompletionTriggerBlock() schema.Block {
	return schema.ListNestedBlock{
		Description: "A build completion (pipeline chaining) trigger: queue this definition when another pipeline completes.",
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"definition_id": schema.Int64Attribute{
					Required:    true,
					Description: "The ID of the build definition whose completion triggers this one.",
					Validators:  []validator.Int64{int64validator.AtLeast(1)},
				},
				"requires_successful_build": schema.BoolAttribute{
					Optional:    true,
					Computed:    true,
					Description: "Whether the triggering build must have succeeded. Defaults to `true`.",
					Default:     bdFwStaticBool(true),
				},
			},
			Blocks: map[string]schema.Block{
				"branch_filter": bdFwFilterBlock("Branch filter block selecting the triggering pipeline's branches."),
			},
		},
	}
}

func bdFwGatedTriggerBlock() schema.Block {
	return schema.ListNestedBlock{
		Description: "A gated check-in trigger (TFVC repositories only).",
		Validators:  []validator.List{listvalidator.SizeAtMost(1)},
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"run_continuous_integration": schema.BoolAttribute{
					Optional:    true,
					Computed:    true,
					Description: "Whether CI triggers run after the gated check-in succeeds. Defaults to `false`.",
					Default:     bdFwStaticBool(false),
				},
				"use_workspace_mappings": schema.BoolAttribute{
					Optional:    true,
					Computed:    true,
					Description: "Whether workspace mappings are considered when deciding whether to build. Defaults to `false`.",
					Default:     bdFwStaticBool(false),
				},
			},
			Blocks: map[string]schema.Block{
				"path_filter": bdFwFilterBlock("Path filter block."),
			},
		},
	}
}
