package release

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func (r *releaseDefinitionFrameworkResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version:             1,
		MarkdownDescription: "Manages an Azure DevOps release definition (pipeline).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					useStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the release definition.",
			},
			"project_id": schema.StringAttribute{
				Required: true,
				// Another project forces replacement; ModifyPlan decides, as a name and a UUID can be one project.
				MarkdownDescription: "UUID of the project that owns this release definition. Another project forces a new definition; the name of the same project does not.",
			},
			"path": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             staticString(`\`),
				MarkdownDescription: "Folder path within the release definitions hierarchy.",
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             staticString(""),
				MarkdownDescription: "Optional description for this release definition.",
			},
			"release_name_format": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             staticString("Release-$(rev:r)"),
				MarkdownDescription: "Format string for auto-generated release names.",
			},
			"tags": schema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Definition-level tags applied to the release definition.",
				PlanModifiers:       []planmodifier.Set{useStateForUnknownSetModifier()},
			},
			"revision": schema.Int64Attribute{
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{useStateForUnknownInt64Modifier()},
				MarkdownDescription: "Current revision number (managed by ADO; used for optimistic concurrency).",
			},
			"stages": schema.ListNestedAttribute{
				Required:            true,
				MarkdownDescription: "List of deployment stages (mapped from ADO 'environments').",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Required:            true,
							Validators:          releaseDefinitionStageNameValidators(),
							MarkdownDescription: "Name of the stage.",
						},
						"rank": schema.Int64Attribute{
							Optional:            true,
							Computed:            true,
							Default:             staticInt64(1),
							Validators:          releaseDefinitionStageRankValidators(),
							MarkdownDescription: "Execution order rank of the stage (1-based).",
						},
						"condition": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							MarkdownDescription: "Conditions that must be met before the stage runs.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"condition_type": schema.StringAttribute{
										Required:            true,
										Validators:          releaseDefinitionOneOfValidator(releaseDefinitionConditionTypes),
										MarkdownDescription: "Type of condition: event, environmentState, artifact, undefined.",
									},
									"name": schema.StringAttribute{
										Required:            true,
										MarkdownDescription: "Condition name.",
									},
									"value": schema.StringAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticString(""),
										MarkdownDescription: "Condition value expression.",
									},
									"result": releaseDefinitionConditionResultAttribute(),
								},
							},
						},
						"environment_options": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							MarkdownDescription: "Stage-level execution options (max 1 block).",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"email_notification_type": schema.StringAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticString("OnlyOnFailure"),
										Validators:          releaseDefinitionOneOfValidator(releaseDefinitionEmailNotificationTypes),
										MarkdownDescription: "When to send email notifications: OnlyOnFailure, Always, Never.",
									},
									"email_recipients": schema.StringAttribute{
										Optional:            true,
										Computed:            true,
										MarkdownDescription: "(deprecated) Email recipients for deployment notifications. ADO defaults to 'release.environment.owner;release.creator'.",
									},
									"skip_artifacts_download": schema.BoolAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticBool(false),
										MarkdownDescription: "(deprecated) Whether to skip artifact download for this stage. Prefer deployment_input.skip_artifacts_download.",
									},
									"timeout_in_minutes": schema.Int64Attribute{
										Optional:            true,
										Computed:            true,
										Default:             staticInt64(0),
										MarkdownDescription: "(deprecated) Timeout in minutes for this stage. Prefer deployment_input.timeout_in_minutes.",
									},
									"enable_access_token": schema.BoolAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticBool(false),
										MarkdownDescription: "(deprecated) Whether to enable OAuth access token. Prefer deployment_input.enable_access_token.",
									},
									"publish_deployment_status": schema.BoolAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticBool(false),
										MarkdownDescription: "Whether to publish deployment status to the ADO build.",
									},
									"badge_enabled": schema.BoolAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticBool(false),
										MarkdownDescription: "Whether to show a badge for this stage.",
									},
									"auto_link_workitems": schema.BoolAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticBool(false),
										MarkdownDescription: "Whether to auto-link work items to the deployment.",
									},
									"pull_request_deployment_enabled": schema.BoolAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticBool(false),
										MarkdownDescription: "Whether pull request deployments are enabled for this stage.",
									},
									"publish_deployment_status_to_devops_project_settings": schema.BoolAttribute{
										Optional:           true,
										Computed:           true,
										Default:            staticBool(false),
										DeprecationMessage: "The service has no such option: nothing is sent or read for it and only `false` is accepted. Use publish_deployment_status.",
										Validators:         releaseDefinitionProjectSettingsStatusValidators(),
										MarkdownDescription: "Deprecated: the service has no option to publish deployment status to the project settings page, so only `false` " +
											"is accepted. Use `publish_deployment_status` to publish the status to the build.",
									},
								},
							},
						},
						"retention_policy": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							MarkdownDescription: "Retention policy for this stage's releases (max 1 block).",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"days_to_keep": schema.Int64Attribute{
										Optional:            true,
										Computed:            true,
										Default:             staticInt64(30),
										MarkdownDescription: "Number of days to keep releases.",
									},
									"releases_to_keep": schema.Int64Attribute{
										Optional:            true,
										Computed:            true,
										Default:             staticInt64(3),
										MarkdownDescription: "Number of releases to retain.",
									},
									"retain_build": schema.BoolAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticBool(true),
										MarkdownDescription: "Whether to retain the triggering build.",
									},
								},
							},
						},
						"pre_deploy_approval": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							MarkdownDescription: "Pre-deployment approval configuration (max 1 block).",
							NestedObject: schema.NestedAttributeObject{
								Attributes: approvalNestedAttributes(),
							},
						},
						"post_deploy_approval": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							MarkdownDescription: "Post-deployment approval configuration (max 1 block).",
							NestedObject: schema.NestedAttributeObject{
								Attributes: approvalNestedAttributes(),
							},
						},
						"pre_deployment_gates": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							MarkdownDescription: "Pre-deployment gates configuration (max 1 block).",
							NestedObject: schema.NestedAttributeObject{
								Attributes: deploymentGatesNestedAttributes(),
							},
						},
						"post_deployment_gates": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							MarkdownDescription: "Post-deployment gates configuration (max 1 block).",
							NestedObject: schema.NestedAttributeObject{
								Attributes: deploymentGatesNestedAttributes(),
							},
						},
						"deploy_phase": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							MarkdownDescription: "Deploy phases for this stage.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: deployPhaseNestedAttributes(),
							},
						},
						"variables": schema.MapNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.Map{useStateForUnknownMapModifier()},
							MarkdownDescription: "Stage-level variables keyed by variable name.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: variableValueNestedAttributes(),
							},
						},
						"variable_groups": schema.ListAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							ElementType:         types.Int64Type,
							MarkdownDescription: "IDs of variable groups linked to this stage.",
						},
						"execution_policy": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							MarkdownDescription: "Execution policy for concurrent deployments (max 1 block).",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"concurrency_count": schema.Int64Attribute{
										Optional:            true,
										Computed:            true,
										Default:             staticInt64(0),
										MarkdownDescription: "Max concurrent deployments (0 = unlimited).",
									},
									"queue_depth_count": schema.Int64Attribute{
										Optional:            true,
										Computed:            true,
										Default:             staticInt64(0),
										Validators:          releaseDefinitionQueueDepthValidators(),
										MarkdownDescription: "Number of releases that may wait for the stage: 0 queues every release, 1 keeps only the latest.",
									},
								},
							},
						},
						"environment_trigger": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							MarkdownDescription: "Environment-level triggers (e.g. rollback/redeploy).",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"definition_environment_id": schema.Int64Attribute{
										Optional:            true,
										Computed:            true,
										MarkdownDescription: "ID of the source environment for this trigger (ADO-assigned when not set).",
									},
									"release_definition_id": releaseDefinitionEnvironmentTriggerDefinitionAttribute(),
									"trigger_type": schema.StringAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticString(""),
										Validators:          releaseDefinitionOneOfValidator(releaseDefinitionEnvironmentTriggerTypes),
										MarkdownDescription: "Trigger type: rollbackRedeploy, deploymentGroupRedeploy, undefined.",
									},
									"trigger_content": schema.StringAttribute{
										Optional:            true,
										Computed:            true,
										MarkdownDescription: "Serialised trigger content (ADO internal).",
									},
								},
							},
						},
						"schedule": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							MarkdownDescription: "Stage-level scheduled deployment triggers.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"days_to_release": schema.Int64Attribute{
										Optional:            true,
										Computed:            true,
										Default:             staticInt64(127),
										Validators:          releaseDefinitionStageScheduleDaysValidators(),
										MarkdownDescription: "Bitmask of days to release (127 = all days).",
									},
									"start_hours": schema.Int64Attribute{
										Optional:            true,
										Computed:            true,
										Default:             staticInt64(0),
										Validators:          releaseDefinitionScheduleHoursValidators(),
										MarkdownDescription: "Hour of day to start (0-23).",
									},
									"start_minutes": schema.Int64Attribute{
										Optional:            true,
										Computed:            true,
										Default:             staticInt64(0),
										Validators:          releaseDefinitionScheduleMinutesValidators(),
										MarkdownDescription: "Minute of hour to start (0-59).",
									},
									"time_zone_id": schema.StringAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticString("UTC"),
										MarkdownDescription: "Time zone identifier (e.g. 'UTC', 'Eastern Standard Time').",
									},
									"job_id": schema.StringAttribute{
										Computed:            true,
										MarkdownDescription: "ADO-assigned job UUID for the schedule.",
									},
								},
							},
						},
						"process_parameters": releaseDefinitionProcessParametersAttribute(),
						"properties": schema.MapAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.Map{useStateForUnknownMapModifier()},
							ElementType:         types.StringType,
							MarkdownDescription: "Stage-level properties (key/value string pairs). ADO wraps values in {\"$type\":\"System.String\",\"$value\":\"...\"} on the wire; this is handled automatically.",
						},
						"owner": schema.StringAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.String{useStateForUnknown()},
							MarkdownDescription: "Identity UUID of the stage owner (ADO-assigned when not set).",
						},
						"id": schema.Int64Attribute{
							Computed:            true,
							PlanModifiers:       []planmodifier.Int64{useStateForUnknownInt64Modifier()},
							MarkdownDescription: "ADO-assigned ID of this stage.",
						},
						"badge_url":          releaseDefinitionStageBadgeURLAttribute(),
						"current_release_id": releaseDefinitionStageCurrentReleaseAttribute(),
						"deploy_step_id":     releaseDefinitionStageDeployStepAttribute(),
					},
				},
			},
			"variables": schema.MapNestedAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.Map{useStateForUnknownMapModifier()},
				MarkdownDescription: "Definition-level variables keyed by variable name.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: variableValueNestedAttributes(),
				},
			},
			"variable_groups": schema.ListAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
				ElementType:         types.Int64Type,
				MarkdownDescription: "IDs of variable groups linked to this release definition.",
			},
			"artifact": schema.ListNestedAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
				MarkdownDescription: "Artifact sources linked to this release definition.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"alias": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "Artifact source alias (e.g. '_build').",
						},
						"type": schema.StringAttribute{
							Optional:            true,
							Computed:            true,
							Default:             staticString("Build"),
							MarkdownDescription: "Artifact type: Build, Git, GitHub, TFVC, PackageManagement, GitHubRelease, AzureContainerRepository, DockerHub or Jenkins (matched case-insensitively by the service).",
							Validators:          []validator.String{stringvalidator.OneOfCaseInsensitive(releaseDefinitionArtifactTypes...)},
						},
						"is_primary": schema.BoolAttribute{
							Optional:            true,
							Computed:            true,
							Default:             staticBool(false),
							MarkdownDescription: "Whether this is the primary artifact.",
						},
						"definition_reference": schema.MapAttribute{
							Optional:      true,
							Computed:      true,
							PlanModifiers: []planmodifier.Map{useStateForUnknownMapModifier()},
							ElementType:   types.StringType,
							MarkdownDescription: "Key/value pairs describing the artifact source (user-set keys round-trip; API-computed keys are stripped). " +
								"The default version of the artifact is set with `defaultVersionType`, `defaultVersionBranch`, `defaultVersionSpecific` and `defaultVersionTags`. " +
								"When these are not set they do not show in the plan, and an update keeps what the pipeline has, unless the artifact is pointed at another source.",
						},
						"is_retained": schema.BoolAttribute{
							Computed:            true,
							MarkdownDescription: "Whether the artifact is retained by a release (set by the service).",
						},
						"definition_reference_names": schema.MapAttribute{
							Optional:            true,
							Computed:            true,
							ElementType:         types.StringType,
							MarkdownDescription: "Display names of the artifact source references, keyed like `definition_reference` (e.g. `definition`, `project`). Empty when the definition was written with ids only.",
						},
					},
				},
			},
			"triggers": schema.ListNestedAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
				MarkdownDescription: "Release triggers (CD artifact, schedule, source repo, container image, pull request).",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"cd_artifact_trigger": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							MarkdownDescription: "CD artifact trigger (max 1 per triggers block).",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"artifact_alias": schema.StringAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticString(""),
										MarkdownDescription: "Alias of the artifact that triggers this release.",
									},
									"branch_filters": schema.ListAttribute{
										Optional:            true,
										Computed:            true,
										ElementType:         types.StringType,
										MarkdownDescription: "Branch filter expressions for this CD trigger.",
									},
									"tag_filter": schema.ListNestedAttribute{
										Optional:            true,
										Computed:            true,
										PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
										MarkdownDescription: "Build-tag filter (ADO 7.1 does not persist tagFilter.pattern — only the tags list round-trips).",
										NestedObject: schema.NestedAttributeObject{
											Attributes: map[string]schema.Attribute{
												"tags": schema.ListAttribute{
													Optional:            true,
													Computed:            true,
													ElementType:         types.StringType,
													MarkdownDescription: "Build tags that must be present to trigger.",
												},
											},
										},
									},
									"use_build_definition_branch": schema.BoolAttribute{
										Optional:            true,
										Computed:            true,
										MarkdownDescription: "Use the build definition's default branch as the trigger source branch (applies to every branch filter; false when unset).",
									},
									"create_release_on_build_tagging": schema.BoolAttribute{
										Optional:            true,
										Computed:            true,
										MarkdownDescription: "Create a release when the build is tagged (applies to every branch filter; false when unset).",
									},
									"trigger_conditions": releaseDefinitionCdTriggerConditionsAttribute(),
								},
							},
						},
						"schedule_trigger": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							MarkdownDescription: "Schedule trigger (max 1 per triggers block).",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"schedule_only_with_changes": schema.BoolAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticBool(false),
										MarkdownDescription: "Only trigger when there are new changes.",
									},
									"start_hours": schema.Int64Attribute{
										Optional:            true,
										Computed:            true,
										Default:             staticInt64(0),
										Validators:          releaseDefinitionScheduleHoursValidators(),
										MarkdownDescription: "Hour of the day to start (0-23).",
									},
									"start_minutes": schema.Int64Attribute{
										Optional:            true,
										Computed:            true,
										Default:             staticInt64(0),
										Validators:          releaseDefinitionScheduleMinutesValidators(),
										MarkdownDescription: "Minute of the hour to start (0-59).",
									},
									"time_zone_id": schema.StringAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticString("UTC"),
										MarkdownDescription: "Time zone identifier (e.g. 'UTC', 'Eastern Standard Time').",
									},
									"days_to_release": schema.Int64Attribute{
										Optional:            true,
										Computed:            true,
										Default:             staticInt64(0),
										Validators:          releaseDefinitionScheduleDaysValidators(),
										MarkdownDescription: "Bitmask of days (0=all) on which to trigger.",
									},
									"job_id": schema.StringAttribute{
										Computed:            true,
										MarkdownDescription: "ADO-assigned job UUID of the schedule.",
									},
								},
							},
						},
						"source_repo_trigger": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							MarkdownDescription: "Source repository trigger (triggerType=sourceRepo).",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"alias": schema.StringAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticString(""),
										MarkdownDescription: "Alias of the source repository artifact.",
									},
									"branch_filters": schema.ListAttribute{
										Optional:            true,
										Computed:            true,
										ElementType:         types.StringType,
										MarkdownDescription: "Branch filter expressions for this source-repo trigger.",
									},
								},
							},
						},
						"container_image_trigger": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							MarkdownDescription: "Container image trigger (triggerType=containerImage).",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"artifact_alias": schema.StringAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticString(""),
										MarkdownDescription: "Alias of the container-image artifact this trigger monitors.",
									},
									"label": schema.StringAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticString(""),
										MarkdownDescription: "Image tag/label to filter on (empty = any tag).",
									},
								},
							},
						},
						"package_trigger": releaseDefinitionPackageTriggerAttribute(),
						"pull_request_trigger": schema.ListNestedAttribute{
							Optional:            true,
							Computed:            true,
							PlanModifiers:       []planmodifier.List{useStateForUnknownListModifier()},
							MarkdownDescription: "Pull request trigger (triggerType=pullRequest).",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"artifact_alias": schema.StringAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticString(""),
										MarkdownDescription: "Alias of the artifact associated with the pull request trigger.",
									},
									"target_branches": schema.ListAttribute{
										Optional:            true,
										Computed:            true,
										ElementType:         types.StringType,
										MarkdownDescription: "Target branches that trigger on pull request (e.g. refs/heads/main).",
									},
									"tags": schema.ListAttribute{
										Optional:            true,
										Computed:            true,
										ElementType:         types.StringType,
										MarkdownDescription: "Pull request tags that must be present to trigger.",
									},
									"use_artifact_reference": schema.BoolAttribute{
										Optional:            true,
										Computed:            true,
										Default:             staticBool(true),
										MarkdownDescription: "When true (default), ADO derives the pull request code repository reference from the linked source-based artifact. Required by ADO for artifact-linked pull request triggers.",
									},
									"status_policy_name": schema.StringAttribute{
										Optional:            true,
										MarkdownDescription: "Name of the policy used to publish the release status to the pull request.",
									},
									"code_repository_reference": releaseDefinitionCodeRepositoryReferenceAttribute(),
								},
							},
						},
					},
				},
			},
		},
	}
	resp.Schema.Attributes = releaseDefinitionMergeAttributes(resp.Schema.Attributes, releaseDefinitionMetaAttributes())
}
