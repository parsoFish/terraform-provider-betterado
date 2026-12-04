package build

// resource_build_definition_framework_schema.go — Schema() for betterado_build_definition.

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

func (r *BuildDefinitionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	// Shared filter sub-block used by ci_trigger.override and pull_request_trigger.override.
	filterNestedObj := schema.NestedAttributeObject{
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
	}

	ciOverrideNestedObj := schema.NestedAttributeObject{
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
				Computed:    true,
				Description: "The polling job ID (computed).",
				PlanModifiers: []planmodifier.String{
					bdFwUseStateForUnknown(),
				},
			},
			"branch_filter": schema.ListNestedAttribute{
				Required:     true,
				Description:  "Branch filter blocks.",
				NestedObject: filterNestedObj,
			},
			"path_filter": schema.ListNestedAttribute{
				Optional:     true,
				Description:  "Path filter blocks.",
				NestedObject: filterNestedObj,
			},
		},
	}

	prOverrideNestedObj := schema.NestedAttributeObject{
		Attributes: map[string]schema.Attribute{
			"auto_cancel": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Whether to auto-cancel pending builds when new commits are pushed.",
				Default:     bdFwStaticBool(true),
			},
			"branch_filter": schema.ListNestedAttribute{
				Required:     true,
				Description:  "Branch filter blocks.",
				NestedObject: filterNestedObj,
			},
			"path_filter": schema.ListNestedAttribute{
				Optional:     true,
				Description:  "Path filter blocks.",
				NestedObject: filterNestedObj,
			},
		},
	}

	resp.Schema = schema.Schema{
		Description: "Manages a build (pipeline) definition within an Azure DevOps project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the build definition.",
				PlanModifiers: []planmodifier.String{
					bdFwUseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the build definition.",
				Validators: []validator.String{
					bdFwStringNotWhitespace{},
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the build definition belongs to.",
				PlanModifiers: []planmodifier.String{
					bdFwRequiresReplace(),
				},
			},
			"revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The revision number of the build definition.",
				PlanModifiers: []planmodifier.Int64{
					bdFwUseStateForUnknownInt64(),
				},
			},
			"path": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: `The folder path of the build definition (e.g. "\\MyFolder"). Defaults to "\".`,
				Default:     bdFwStaticString(`\`),
				Validators: []validator.String{
					bdFwPathValidator{},
				},
			},
			"agent_pool_name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the agent pool to use for builds.",
				Default:     bdFwStaticString("Azure Pipelines"),
			},
			"agent_specification": schema.StringAttribute{
				Optional:    true,
				Description: "The agent specification (image) to use for the build.",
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
				Description: "If true (default), the first run of the pipeline is skipped after creation. Set to false to trigger an immediate pipeline run on Create. (Promoted from features block — see docs/build-gap-matrix.md.)",
				Default:     bdFwStaticBool(true),
			},
			"variable": schema.SetNestedAttribute{
				Optional:    true,
				Description: "A set of variable blocks to set on the build definition.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Required:    true,
							Description: "The name of the variable.",
							Validators: []validator.String{
								bdFwStringNotWhitespace{},
							},
						},
						"value": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Description: "The value of the variable.",
							Default:     bdFwStaticString(""),
						},
						"secret_value": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Sensitive:   true,
							Description: "The secret value of the variable (when is_secret is true).",
							Default:     bdFwStaticString(""),
						},
						"is_secret": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Description: "Whether the variable is secret.",
							Default:     bdFwStaticBool(false),
						},
						"allow_override": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Description: "Whether the variable can be overridden at queue time.",
							Default:     bdFwStaticBool(true),
						},
					},
				},
			},
			"repository": schema.ListNestedAttribute{
				Required:    true,
				Description: "The repository block describing the source repository for the pipeline.",
				NestedObject: schema.NestedAttributeObject{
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
							Description: "The type of repository (GitHub, TfsGit, Bitbucket, GitHubEnterprise, Git).",
							Validators: []validator.String{
								bdFwStringOneOf{values: []string{
									"GitHub", "TfsGit", "Bitbucket", "GitHubEnterprise", "Git",
								}},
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
							Optional:    true,
							Computed:    true,
							Description: "The URL of the repository. Conflicts with github_enterprise_url.",
							PlanModifiers: []planmodifier.String{
								bdFwUseStateForUnknown(),
							},
						},
						"report_build_status": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Description: "Whether to report the build status to the repository host.",
							Default:     bdFwStaticBool(true),
						},
					},
				},
			},
			"ci_trigger": schema.ListNestedAttribute{
				Optional:    true,
				Description: "A block for configuring the continuous integration trigger.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"use_yaml": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Description: "Whether to use the YAML-defined trigger. Conflicts with override.",
							Default:     bdFwStaticBool(false),
						},
						"override": schema.ListNestedAttribute{
							Optional:     true,
							Description:  "Override block for CI trigger settings (conflicts with use_yaml).",
							NestedObject: ciOverrideNestedObj,
						},
					},
				},
			},
			"pull_request_trigger": schema.ListNestedAttribute{
				Optional:    true,
				Description: "A block for configuring the pull request trigger.",
				NestedObject: schema.NestedAttributeObject{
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
							Description: "The initial branch to use for PR triggers.",
							Default:     bdFwStaticString("Managed by Terraform"),
						},
						"comment_required": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Description: "Whether a comment is required to trigger the PR build. Valid values: ``, `All`, `NonTeamMembers`.",
							Default:     bdFwStaticString(""),
							Validators: []validator.String{
								bdFwStringOneOf{values: []string{"", "All", "NonTeamMembers"}},
							},
						},
						"override": schema.ListNestedAttribute{
							Optional:     true,
							Description:  "Override block for PR trigger settings (conflicts with use_yaml).",
							NestedObject: prOverrideNestedObj,
						},
						"forks": schema.ListNestedAttribute{
							Required:    true,
							Description: "Forks settings for the pull request trigger.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"enabled": schema.BoolAttribute{
										Required:    true,
										Description: "Whether fork-based pull request builds are enabled.",
									},
									"share_secrets": schema.BoolAttribute{
										Required:    true,
										Description: "Whether secrets are shared with fork builds.",
									},
								},
							},
						},
					},
				},
			},
		},
	}
}
