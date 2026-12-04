package build

// resource_build_definition_framework_jobs_schema.go — the `jobs` block of
// betterado_build_definition: the phases (jobs) of a classic designer pipeline, each with its
// target, dependencies, variables and task steps.
//
// Optional attributes the service defaults are Optional+Computed without a schema default: the
// service decides the value when the configuration is silent, so a service default that differs
// from ours can never produce an "inconsistent result after apply".

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/model"
)

// Allowed values of the string enums of the jobs block.
var (
	bdFwJobTargetTypes = []string{
		string(model.PipelineJobTypeValues.AgentJob),
		string(model.PipelineJobTypeValues.AgentlessJob),
	}
	bdFwExecutionOptionTypes = []string{
		string(model.JobExecutionOptionsTypeValues.None),
		string(model.JobExecutionOptionsTypeValues.MultiConfiguration),
		string(model.JobExecutionOptionsTypeValues.MultiAgent),
	}
	bdFwServerExecutionOptionTypes = []string{
		string(model.JobExecutionOptionsTypeValues.None),
		string(model.JobExecutionOptionsTypeValues.MultiConfiguration),
	}
	bdFwUUIDRegexp = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// bdFwJobsBlock describes the classic designer jobs of the definition.
func bdFwJobsBlock() schema.Block {
	return schema.ListNestedBlock{
		Description: "The jobs (phases) of a classic designer pipeline. Setting this block makes the definition a classic " +
			"designer pipeline instead of a YAML pipeline, so `repository.yml_path` must be left empty. Azure DevOps " +
			"rejects classic pipelines in organisations that disable their creation.",
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"name": schema.StringAttribute{
					Required:    true,
					Description: "The name of the job.",
					Validators:  []validator.String{bdFwStringNotWhitespace{}},
				},
				"ref_name": schema.StringAttribute{
					Required:    true,
					Description: "The unique reference name of the job, used by `dependencies.scope` of other jobs.",
					Validators:  []validator.String{bdFwStringNotWhitespace{}},
				},
				"condition": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Description: "The condition that must be true for the job to run. The service default is `succeeded()`.",
				},
				"job_timeout_in_minutes": schema.Int64Attribute{
					Optional:    true,
					Computed:    true,
					Description: "The job execution timeout in minutes; `0` means no timeout.",
					Validators:  []validator.Int64{int64validator.Between(0, 1000000000)},
				},
				"job_cancel_timeout_in_minutes": schema.Int64Attribute{
					Optional:    true,
					Computed:    true,
					Description: "The time in minutes the job is given to finish after it is cancelled (0 to 60).",
					Validators:  []validator.Int64{int64validator.Between(0, 60)},
				},
				"job_authorization_scope": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Description: "The authorization scope of the job. Valid values: `projectCollection`, `project`. The service requires one, so `projectCollection` is sent when unset.",
					Validators: []validator.String{bdFwStringOneOf{values: []string{
						string(build.BuildAuthorizationScopeValues.ProjectCollection),
						string(build.BuildAuthorizationScopeValues.Project),
					}}},
				},
				"variables": bdFwJobVariablesAttribute(),
			},
			Blocks: map[string]schema.Block{
				"dependencies": schema.ListNestedBlock{
					Description: "Jobs this job depends on.",
					NestedObject: schema.NestedBlockObject{
						Attributes: map[string]schema.Attribute{
							"scope": schema.StringAttribute{
								Required:    true,
								Description: "The `ref_name` of the job this job depends on.",
								Validators:  []validator.String{bdFwStringNotWhitespace{}},
							},
							"event": schema.StringAttribute{
								Optional:    true,
								Computed:    true,
								Description: "The event of the referenced job the dependency waits for. Defaults to `Completed`.",
								Default:     bdFwStaticString("Completed"),
							},
						},
					},
				},
				"target": bdFwJobTargetBlock(),
				"steps":  bdFwJobStepsBlock(),
			},
		},
	}
}

func bdFwJobVariablesAttribute() schema.Attribute {
	return schema.MapNestedAttribute{
		Optional:    true,
		Description: "Variables scoped to the job, keyed by variable name.",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"value": schema.StringAttribute{
					Optional:    true,
					Description: "The value of the variable. Defaults to an empty string.",
				},
				"secret_value": schema.StringAttribute{
					Optional:    true,
					Sensitive:   true,
					Description: "The secret value of the variable (when `is_secret` is true).",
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

func bdFwJobTargetBlock() schema.Block {
	return schema.ListNestedBlock{
		Description: "Where the job runs.",
		Validators:  []validator.List{listvalidator.IsRequired(), listvalidator.SizeBetween(1, 1)},
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"type": schema.StringAttribute{
					Required:    true,
					Description: "The kind of job: `AgentJob` (runs on an agent) or `AgentlessJob` (runs on the server).",
					Validators:  []validator.String{bdFwStringOneOf{values: bdFwJobTargetTypes}},
				},
				"agent_specification": schema.StringAttribute{
					Optional:    true,
					Description: "The agent specification (image identifier, for example `ubuntu-latest`) of an `AgentJob`.",
					Validators:  []validator.String{bdFwStringNotWhitespace{}},
				},
				"allow_scripts_auth_access_option": schema.BoolAttribute{
					Optional:    true,
					Computed:    true,
					Description: "Whether scripts and other processes of an `AgentJob` can access the OAuth token. Defaults to `false`.",
				},
				"demands": schema.ListAttribute{
					Optional:    true,
					Computed:    true,
					ElementType: types.StringType,
					Description: "Demands of an `AgentJob`, each in the pipeline-YAML demand syntax.",
				},
				"server_execution_options_type": schema.StringAttribute{
					Optional: true,
					Description: "The execution options type of an `AgentlessJob`: `None` or `Multi-Configuration`. " +
						"`Multi-Configuration` also needs an `execution_options` block of the same type for its multipliers.",
					Validators: []validator.String{bdFwStringOneOf{values: bdFwServerExecutionOptionTypes}},
				},
			},
			Blocks: map[string]schema.Block{
				"execution_options": schema.ListNestedBlock{
					Description: "How the job fans out. Omit it for a plain job (`None`).",
					Validators:  []validator.List{listvalidator.SizeAtMost(1)},
					NestedObject: schema.NestedBlockObject{
						Attributes: map[string]schema.Attribute{
							"type": schema.StringAttribute{
								Required:    true,
								Description: "`None`, `Multi-Configuration` or `Multi-Agent` (`Multi-Agent` only for an `AgentJob`).",
								Validators:  []validator.String{bdFwStringOneOf{values: bdFwExecutionOptionTypes}},
							},
							"max_concurrency": schema.Int64Attribute{
								Optional:    true,
								Computed:    true,
								Description: "The maximum number of parallel executions. Required for an `AgentJob` with `Multi-Configuration` or `Multi-Agent`.",
								Validators:  []validator.Int64{int64validator.Between(1, 99)},
							},
							"multipliers": schema.StringAttribute{
								Optional:    true,
								Description: "Comma-separated variables whose values multiply the job (`Multi-Configuration` only).",
								Validators:  []validator.String{bdFwStringNotWhitespace{}},
							},
							"continue_on_error": schema.BoolAttribute{
								Optional:    true,
								Computed:    true,
								Description: "Whether the remaining executions continue when one fails.",
							},
						},
					},
				},
				"queue": schema.ListNestedBlock{
					Description: "The agent queue of the job, when it differs from the definition's queue.",
					Validators:  []validator.List{listvalidator.SizeAtMost(1)},
					NestedObject: schema.NestedBlockObject{
						Attributes: map[string]schema.Attribute{
							"id": schema.Int64Attribute{
								Optional:    true,
								Computed:    true,
								Description: "The ID of the agent queue.",
							},
							"name": schema.StringAttribute{
								Optional:    true,
								Computed:    true,
								Description: "The name of the agent queue.",
							},
							"pool_id": schema.Int64Attribute{
								Computed:    true,
								Description: "The ID of the agent pool the queue serves.",
							},
						},
					},
				},
			},
		},
	}
}

func bdFwJobStepsBlock() schema.Block {
	return schema.ListNestedBlock{
		Description: "The task steps of the job, in order.",
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"display_name": schema.StringAttribute{
					Required:    true,
					Description: "The display name of the step.",
					Validators:  []validator.String{bdFwStringNotWhitespace{}},
				},
				"task_id": schema.StringAttribute{
					Required:    true,
					Description: "The ID (GUID) of the task the step runs.",
					Validators: []validator.String{stringvalidator.RegexMatches(bdFwUUIDRegexp,
						"task_id must be a GUID")},
				},
				"task_version_spec": schema.StringAttribute{
					Required:    true,
					Description: "The version of the task, for example `2.*`.",
					Validators:  []validator.String{bdFwStringNotWhitespace{}},
				},
				"task_definition_type": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Description: "The kind of task: `task` or `metaTask` (a task group). Defaults to `task`.",
					Validators:  []validator.String{bdFwStringOneOf{values: []string{"task", "metaTask"}}},
				},
				"ref_name": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Description: "The reference name of the step, used to refer to its outputs.",
				},
				"condition": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Description: "The condition that must be true for the step to run. The service default is `succeeded()`.",
				},
				"enabled": schema.BoolAttribute{
					Optional:    true,
					Computed:    true,
					Description: "Whether the step is enabled. Defaults to `true`.",
				},
				"always_run": schema.BoolAttribute{
					Optional:    true,
					Computed:    true,
					Description: "Whether the step runs even when a previous step failed. Defaults to `false`.",
				},
				"continue_on_error": schema.BoolAttribute{
					Optional:    true,
					Computed:    true,
					Description: "Whether the job continues when the step fails. Defaults to `false`.",
				},
				"timeout_in_minutes": schema.Int64Attribute{
					Optional:    true,
					Computed:    true,
					Description: "The time in minutes the step may run; `0` means no timeout.",
					Validators:  []validator.Int64{int64validator.AtLeast(0)},
				},
				"retry_count_on_task_failure": schema.Int64Attribute{
					Optional:    true,
					Computed:    true,
					Description: "How many times the step is retried when it fails.",
					Validators:  []validator.Int64{int64validator.Between(0, 10)},
				},
				"environment": schema.MapAttribute{
					Optional:    true,
					Computed:    true,
					ElementType: types.StringType,
					Description: "Environment variables of the step.",
				},
				"inputs": schema.MapAttribute{
					Optional:    true,
					Computed:    true,
					ElementType: types.StringType,
					Description: "The inputs of the task.",
				},
			},
		},
	}
}
