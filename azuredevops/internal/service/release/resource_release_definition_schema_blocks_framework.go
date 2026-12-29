package release

import (
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// variableValueNestedAttributes returns the schema attributes for a single variable value nested object.
func variableValueNestedAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"value": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Sensitive:           true,
			Default:             staticString(""),
			MarkdownDescription: "Variable value; unset means an empty string, or no value for a secret. Sensitive for every variable, because ADO never returns the value of a secret.",
		},
		"is_secret": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticBool(false),
			MarkdownDescription: "Whether the variable is a secret.",
		},
		"allow_override": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticBool(false),
			MarkdownDescription: "Whether the variable can be overridden at release time.",
		},
	}
}

// approvalNestedAttributes returns the shared schema attributes for pre/post approval blocks.
func approvalNestedAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"approver": schema.ListNestedAttribute{
			Optional:            true,
			MarkdownDescription: "List of approvers.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"id": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "UUID of the approver identity.",
					},
					"is_automated": schema.BoolAttribute{
						Optional:            true,
						Computed:            true,
						Default:             staticBool(false),
						MarkdownDescription: "Whether this approval step is automated.",
					},
					"is_notification_on": releaseDefinitionApproverNotificationAttribute(),
					"rank": schema.Int64Attribute{
						Optional:            true,
						Computed:            true,
						Default:             staticInt64(1),
						MarkdownDescription: "Execution order of this approver.",
					},
					"step_id":      releaseDefinitionApprovalStepIDAttribute(),
					"display_name": releaseDefinitionApproverNameAttribute("Display name of the approver identity, as the service reports it."),
					"unique_name":  releaseDefinitionApproverNameAttribute("Unique name of the approver identity (a sign-in name or a descriptor), as the service reports it."),
				},
			},
		},
		"approval_options": schema.ListNestedAttribute{
			Optional:            true,
			Computed:            true,
			PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
			MarkdownDescription: "Approval policy options (max 1 block).",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"required_approver_count": schema.Int64Attribute{
						Optional:            true,
						Computed:            true,
						Default:             staticInt64(0),
						MarkdownDescription: "Number of approvals required (0 = all).",
					},
					"release_creator_can_be_approver": schema.BoolAttribute{
						Optional:            true,
						Computed:            true,
						Default:             staticBool(false),
						MarkdownDescription: "Whether the release creator can approve their own deployment.",
					},
					"enforce_identity_revalidation": schema.BoolAttribute{
						Optional:            true,
						Computed:            true,
						Default:             staticBool(false),
						MarkdownDescription: "Whether to revalidate approver identity before completing.",
					},
					"timeout_in_minutes": schema.Int64Attribute{
						Optional:            true,
						Computed:            true,
						Default:             staticInt64(0),
						Validators:          releaseDefinitionApprovalTimeoutValidators(),
						MarkdownDescription: "Timeout in minutes, 0 to 525600 (365 days); 0 = no timeout.",
					},
					"execution_order": schema.StringAttribute{
						Optional:            true,
						Computed:            true,
						Default:             staticString("beforeGates"),
						Validators:          releaseDefinitionOneOfValidator(releaseDefinitionApprovalExecutionOrders),
						MarkdownDescription: "Order of approval execution relative to gates: beforeGates, afterSuccessfulGates, afterGatesAlways.",
					},
					"auto_triggered_and_previous_environment_approved_can_be_skipped": schema.BoolAttribute{
						Optional:            true,
						Computed:            true,
						Default:             staticBool(false),
						MarkdownDescription: "Whether auto-triggered deployments can skip approval if previous stage was approved.",
					},
				},
			},
		},
	}
}

// deploymentGatesNestedAttributes returns the schema attributes for pre/post deployment gates.
func deploymentGatesNestedAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": releaseDefinitionGatesStepIDAttribute(),
		"gates_options": schema.ListNestedAttribute{
			Optional:            true,
			Computed:            true,
			PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
			MarkdownDescription: "Gate evaluation options (max 1 block).",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"is_enabled": schema.BoolAttribute{
						Optional:            true,
						Computed:            true,
						Default:             staticBool(false),
						MarkdownDescription: "Whether gates are enabled for this stage.",
					},
					"timeout": schema.Int64Attribute{
						Optional:            true,
						Computed:            true,
						Default:             staticInt64(0),
						MarkdownDescription: "Timeout in minutes after which gates fail.",
					},
					"sampling_interval": schema.Int64Attribute{
						Optional:            true,
						Computed:            true,
						Default:             staticInt64(0),
						MarkdownDescription: "Interval in minutes between gate evaluations.",
					},
					"stabilization_time": schema.Int64Attribute{
						Optional:            true,
						Computed:            true,
						Default:             staticInt64(0),
						MarkdownDescription: "Delay in minutes before the first gate evaluation.",
					},
					"minimum_success_duration": schema.Int64Attribute{
						Optional:            true,
						Computed:            true,
						Default:             staticInt64(0),
						MarkdownDescription: "Minimum duration in minutes for gates to stay green before passing.",
					},
				},
			},
		},
		"gate": schema.ListNestedAttribute{
			Optional:            true,
			Computed:            true,
			PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
			MarkdownDescription: "Individual gate definitions.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"is_generated": releaseDefinitionGateGeneratedAttribute(),
					"task": schema.ListNestedAttribute{
						Optional:            true,
						Computed:            true,
						PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
						MarkdownDescription: "Workflow tasks within this gate.",
						NestedObject: schema.NestedAttributeObject{
							Attributes: gateTaskNestedAttributes(),
						},
					},
				},
			},
		},
	}
}

// deployPhaseNestedAttributes returns the schema attributes for a deploy_phase block.
func deployPhaseNestedAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"name": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticString(""),
			MarkdownDescription: "Name of the deploy phase.",
			PlanModifiers: []planmodifier.String{
				// When the HCL omits `name` the Default("") fires, giving plan=""
				// while state holds the ADO-generated name (e.g. "Agent job").
				// useStateForEmpty() substitutes the state value so the plan
				// matches state and no perpetual diff is produced.
				useStateForEmpty(),
			},
		},
		"rank": schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Rank of the deploy phase.",
		},
		"ref_name": schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: "Reference name of the deploy phase, used to address the phase in expressions.",
		},
		"phase_type": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticString("agentBasedDeployment"),
			Validators:          releaseDefinitionOneOfValidator(releaseDefinitionPhaseTypes),
			MarkdownDescription: "Type of the deploy phase: agentBasedDeployment, runOnServer, machineGroupBasedDeployment, deploymentGates.",
		},
		"deployment_input": schema.ListNestedAttribute{
			Optional:            true,
			Computed:            true,
			PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
			MarkdownDescription: "Deployment input configuration (max 1 block).",
			NestedObject: schema.NestedAttributeObject{
				Attributes: deploymentInputNestedAttributes(),
			},
		},
		"workflow_task": schema.ListNestedAttribute{
			Optional:            true,
			Computed:            true,
			PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
			MarkdownDescription: "Workflow tasks for this deploy phase.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: workflowTaskNestedAttributes(),
			},
		},
	}
}

// deploymentInputNestedAttributes returns schema attributes for the deployment_input block.
func deploymentInputNestedAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"queue_id": schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "ID of the agent queue to use for this phase.",
		},
		"condition": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticString("succeeded()"),
			MarkdownDescription: "Condition that must be satisfied before the phase runs.",
		},
		"timeout_in_minutes": schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			Default:             staticInt64(0),
			MarkdownDescription: "Timeout in minutes for the phase (0 = no timeout).",
		},
		"job_cancel_timeout_in_minutes": schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			Default:             staticInt64(1),
			MarkdownDescription: "Timeout in minutes for job cancellation (default 1).",
		},
		"skip_artifacts_download": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticBool(false),
			MarkdownDescription: "Whether to skip downloading artifacts for this phase.",
		},
		"enable_access_token": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticBool(false),
			MarkdownDescription: "Whether to enable OAuth access token for scripts in this phase.",
		},
		"agent_specification": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticString(""),
			MarkdownDescription: "Agent specification identifier (e.g. ubuntu-latest).",
		},
		"override_inputs": schema.MapAttribute{
			Optional:            true,
			Computed:            true,
			ElementType:         types.StringType,
			PlanModifiers:       []planmodifier.Map{useStateForUnknownMapModifier()},
			MarkdownDescription: "Phase-level task input overrides (e.g. for parameterised task groups).",
		},
		"demands": schema.ListAttribute{
			Optional:            true,
			Computed:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "List of demands for agent selection.",
		},
		"parallel_execution": schema.ListNestedAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Parallel execution configuration (max 1 block).",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"type": schema.StringAttribute{
						Optional:            true,
						Computed:            true,
						Validators:          releaseDefinitionOneOfValidator(releaseDefinitionParallelExecutionTypes),
						MarkdownDescription: "Parallel execution type: none, multiConfiguration, multiMachine.",
					},
					"max_number_of_agents": schema.Int64Attribute{
						Optional:            true,
						Computed:            true,
						Default:             staticInt64(1),
						MarkdownDescription: "Maximum number of agents to use for parallel execution.",
					},
					"multipliers": schema.ListAttribute{
						Optional:            true,
						Computed:            true,
						ElementType:         types.StringType,
						MarkdownDescription: "Variable names used as multipliers for multi-configuration.",
					},
					"continue_on_error": schema.BoolAttribute{
						Optional:            true,
						Computed:            true,
						Default:             staticBool(false),
						MarkdownDescription: "Whether the remaining parallel deployments continue when one of them fails.",
					},
				},
			},
		},
		"image_id": schema.Int64Attribute{
			Optional:            true,
			MarkdownDescription: "Image id of the agent job (legacy; `agent_specification` is the current form). Agent phases only.",
		},
		"artifacts_download_input": releaseDefinitionArtifactsDownloadInputAttribute(),
		"deployment_health_option": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "How many targets of the deployment group are deployed to at once: `OneTargetAtATime` or `Custom` (with `health_percent`). `machineGroupBasedDeployment` phases only.",
		},
		"health_percent": schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Percentage of the deployment group's targets that must stay healthy with a `Custom` health option. `machineGroupBasedDeployment` phases only.",
		},
		"tags": schema.ListAttribute{
			Optional:            true,
			Computed:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "Target tags that select which deployment group targets run the phase. `machineGroupBasedDeployment` phases only.",
		},
	}
}

// workflowTaskNestedAttributes returns schema attributes for a workflow_task block.
func workflowTaskNestedAttributes() map[string]schema.Attribute {
	return releaseDefinitionMergeAttributes(workflowTaskBaseAttributes(), releaseDefinitionTaskExtraAttributes())
}

// workflowTaskBaseAttributes are the deploy phase task attributes of the original schema.
func workflowTaskBaseAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"task_id": schema.StringAttribute{
			Required:            true,
			Validators:          releaseDefinitionTaskIDValidators(),
			MarkdownDescription: "UUID of the task definition.",
		},
		"display_name": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticString(""),
			MarkdownDescription: "Display name for the task step.",
		},
		"version_spec": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticString("0.*"),
			MarkdownDescription: "Version spec for the task (e.g. '1.*', '0.*').",
		},
		"enabled": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticBool(true),
			MarkdownDescription: "Whether the task is enabled.",
		},
		"always_run": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticBool(false),
			MarkdownDescription: "Whether the task runs even if a previous step failed.",
		},
		"condition": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticString("succeeded()"),
			MarkdownDescription: "Run condition expression for the task.",
		},
		"timeout_in_minutes": schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			Default:             staticInt64(0),
			MarkdownDescription: "Timeout in minutes for the task (0 = no timeout).",
		},
		"retry_count_on_task_failure": schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			Default:             staticInt64(0),
			MarkdownDescription: "Number of retries on task failure.",
		},
		"inputs": schema.MapAttribute{
			Optional:            true,
			Computed:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "Task-specific input values as key/value pairs.",
		},
		"definition_type": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticString("task"),
			MarkdownDescription: "Task definition type (e.g. 'task', 'metaTask'). Defaults to 'task'.",
		},
		"continue_on_error": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticBool(false),
			MarkdownDescription: "Whether the phase continues when this task fails.",
		},
		"check_config": releaseDefinitionCheckConfigAttribute(),
	}
}

// gateTaskNestedAttributes returns schema attributes for a task within a gate block.
// Mirrors workflowTaskNestedAttributes but kept separate for gate-task customisation.
func gateTaskNestedAttributes() map[string]schema.Attribute {
	return releaseDefinitionMergeAttributes(
		releaseDefinitionMergeAttributes(gateTaskBaseAttributes(), releaseDefinitionTaskExtraAttributes()),
		releaseDefinitionGateTaskExtraAttributes(),
	)
}

// gateTaskBaseAttributes are the gate task attributes of the original schema.
func gateTaskBaseAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"task_id": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "UUID of the gate task definition.",
		},
		"display_name": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticString(""),
			MarkdownDescription: "Display name for the gate task step.",
		},
		"version_spec": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticString("0.*"),
			MarkdownDescription: "Version spec for the gate task (e.g. '0.*', '1.*').",
		},
		"enabled": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticBool(true),
			MarkdownDescription: "Whether the gate task is enabled.",
		},
		"always_run": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticBool(false),
			MarkdownDescription: "Whether the gate task always runs.",
		},
		"condition": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticString("succeeded()"),
			MarkdownDescription: "Run condition expression for the gate task.",
		},
		"timeout_in_minutes": schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			Default:             staticInt64(0),
			MarkdownDescription: "Timeout in minutes for the gate task (0 = no timeout).",
		},
		"retry_count_on_task_failure": schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			Default:             staticInt64(0),
			MarkdownDescription: "Number of retries on gate task failure.",
		},
		"inputs": schema.MapAttribute{
			Optional:            true,
			Computed:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "Gate task-specific input values as key/value pairs.",
		},
		"definition_type": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticString("task"),
			MarkdownDescription: "Gate task definition type (e.g. 'task', 'metaTask'). Defaults to 'task'.",
		},
	}
}
