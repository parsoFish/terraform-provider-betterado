package taskagent

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// ── Schema ────────────────────────────────────────────────────────────────────

func (r *TaskGroupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 1,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
				PlanModifiers: []planmodifier.String{
					useStateForUnknown(),
				},
			},
			// ── Top-level scalars ──────────────────────────────────────────
			"project_id": schema.StringAttribute{
				Required:   true,
				Validators: []validator.String{validate.UUIDStringCanonical()},
				PlanModifiers: []planmodifier.String{
					requiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				Required:   true,
				Validators: []validator.String{taskGroupNotBlank()},
			},
			"friendly_name": schema.StringAttribute{
				Required:   true,
				Validators: []validator.String{taskGroupNotBlank()},
			},
			"description": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  defaultString(""),
			},
			"category": schema.StringAttribute{
				Required:   true,
				Validators: []validator.String{taskGroupNotBlank()},
			},
			"author": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  defaultString(""),
			},
			"icon_url": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  defaultString(""),
			},
			"instance_name_format": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  defaultString(""),
			},
			"runs_on": schema.ListAttribute{
				ElementType:   types.StringType,
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			// ── Computed ──────────────────────────────────────────────────
			"revision": schema.Int64Attribute{
				Computed: true,
			},
			"definition_type": schema.StringAttribute{
				Computed: true,
			},
			"comment": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "The comment recorded with this revision of the task group. The service sends it with " +
					"an update; on create it is recorded by a second revision. Reads back empty when no comment was recorded.",
			},
			"delete_comment": schema.StringAttribute{
				Optional: true,
				Description: "The audit comment sent when the task group is deleted. The service does not keep it, " +
					"so it is not read back.",
			},
			"created_by": schema.StringAttribute{
				Computed:      true,
				Description:   "The display name of the identity that created the task group.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_on": schema.StringAttribute{
				Computed:      true,
				Description:   "The RFC 3339 timestamp at which the task group was created.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"modified_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that last modified the task group.",
			},
			"modified_on": schema.StringAttribute{
				Computed:    true,
				Description: "The RFC 3339 timestamp at which the task group was last modified.",
			},
			"deleted": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the service marks the task group as soft-deleted.",
			},
			"deprecated": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the task group is flagged as deprecated.",
			},
			"disabled": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the task group is flagged as disabled.",
			},
			"contents_uploaded": schema.BoolAttribute{
				Computed:    true,
				Description: "The service's contents-uploaded flag; false when the service omits it.",
			},
			"contribution_identifier": schema.StringAttribute{
				Computed:    true,
				Description: "The contribution identifier; empty when the service omits it.",
			},
			"contribution_version": schema.StringAttribute{
				Computed:    true,
				Description: "The contribution version; empty when the service omits it.",
			},
			"help_markdown": schema.StringAttribute{
				Computed:    true,
				Description: "The help text of the task group in markdown; empty when the service omits it.",
			},
			"help_url": schema.StringAttribute{
				Computed:    true,
				Description: "The help URL of the task group; empty when the service omits it.",
			},
			"host_type": schema.StringAttribute{
				Computed:    true,
				Description: "The host type of the task group; empty when the service omits it.",
			},
			"minimum_agent_version": schema.StringAttribute{
				Computed:    true,
				Description: "The minimum agent version the task group needs; empty when the service omits it.",
			},
			"agent_execution": schema.StringAttribute{
				Computed:    true,
				Description: "The agent execution block as a JSON document; empty when the service omits it.",
			},
			"execution": schema.StringAttribute{
				Computed:    true,
				Description: "The execution block as a JSON document; empty when the service omits it.",
			},
			"demands": schema.StringAttribute{
				Computed:    true,
				Description: "The agent demands the service derived from the tasks as a JSON document; empty when the service omits it.",
			},
			"groups": schema.StringAttribute{
				Computed:    true,
				Description: "The input groups as a JSON document; empty when the service omits it.",
			},
			"data_source_bindings": schema.StringAttribute{
				Computed:    true,
				Description: "The data source bindings as a JSON document; empty when the service omits it.",
			},
			"output_variables": schema.StringAttribute{
				Computed:    true,
				Description: "The output variables of the task group as a JSON document; empty when the service omits it.",
			},
			"owner": schema.StringAttribute{
				Computed:    true,
				Description: "The owner of the task group; empty when the service omits it.",
			},
			"package_location": schema.StringAttribute{
				Computed:    true,
				Description: "The package location of the task group; empty when the service omits it.",
			},
			"package_type": schema.StringAttribute{
				Computed:    true,
				Description: "The package type of the task group; empty when the service omits it.",
			},
			"parent_definition_id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "The id of the task group this one is a draft of; empty when it is not a draft. " +
					"Set it to create the group as a draft of that task group; changing it replaces the group.",
				Validators: []validator.String{validate.UUIDStringCanonical()},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIfConfigured(),
				},
			},
			"post_job_execution": schema.StringAttribute{
				Computed:    true,
				Description: "The post-job execution block as a JSON document; empty when the service omits it.",
			},
			"pre_job_execution": schema.StringAttribute{
				Computed:    true,
				Description: "The pre-job execution block as a JSON document; empty when the service omits it.",
			},
			"preview": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Description: "Whether the task group is held as a preview version; false when the service omits it. " +
					"Setting it to false publishes a preview version; it cannot be set to true.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"disable_prior_versions": schema.BoolAttribute{
				Optional: true,
				Description: "Whether publishing a preview (setting preview to false) disables the earlier versions of the " +
					"task group. Only sent with the publish; the service does not keep it, so it is not read back.",
			},
			"release_notes": schema.StringAttribute{
				Computed:    true,
				Description: "The release notes of the task group; empty when the service omits it.",
			},
			"restrictions": schema.StringAttribute{
				Computed:    true,
				Description: "The task restrictions as a JSON document; empty when the service omits it.",
			},
			"satisfies": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The capabilities the task group satisfies; empty when the service sends none.",
			},
			"server_owned": schema.BoolAttribute{
				Computed:    true,
				Description: "The service's server-owned flag; false when the service omits it.",
			},
			"show_environment_variables": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the task group shows environment variables; false when the service omits it.",
			},
			"source_definitions": schema.StringAttribute{
				Computed:    true,
				Description: "The source definitions as a JSON document; empty when the service omits it.",
			},
			"source_location": schema.StringAttribute{
				Computed:    true,
				Description: "The source location of the task group; empty when the service omits it.",
			},
			"visibility": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Where the task group is visible; empty when the service sends none.",
			},
			// ── Nested: version ───────────────────────────────────────────
			"version": schema.ListNestedAttribute{
				Optional:      true,
				Computed:      true,
				Validators:    []validator.List{listvalidator.SizeBetween(1, 1)},
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"major": schema.Int64Attribute{Required: true, Validators: []validator.Int64{int64validator.AtLeast(0)}},
						"minor": schema.Int64Attribute{Required: true, Validators: []validator.Int64{int64validator.AtLeast(0)}},
						"patch": schema.Int64Attribute{Required: true, Validators: []validator.Int64{int64validator.AtLeast(0)}},
						"is_test": schema.BoolAttribute{
							Optional: true,
							Computed: true,
							Default:  defaultBool(false),
						},
					},
				},
			},
			// ── Nested: input ─────────────────────────────────────────────
			"input": schema.ListNestedAttribute{
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Required:   true,
							Validators: []validator.String{taskGroupNotBlank()},
						},
						"label": schema.StringAttribute{Required: true},
						"type": schema.StringAttribute{
							Optional: true,
							Computed: true,
							Default:  defaultString("string"),
						},
						"default_value": schema.StringAttribute{
							Optional: true,
							Computed: true,
							Default:  defaultString(""),
						},
						"required": schema.BoolAttribute{
							Optional: true,
							Computed: true,
							Default:  defaultBool(false),
						},
						"help_markdown": schema.StringAttribute{
							Optional: true,
							Computed: true,
							Default:  defaultString(""),
						},
						"group_name": schema.StringAttribute{
							Optional: true,
							Computed: true,
							Default:  defaultString(""),
						},
						"options": schema.MapAttribute{
							ElementType: types.StringType,
							Optional:    true,
							Computed:    true,
						},
						"visible_rule": schema.StringAttribute{
							Optional: true,
							Computed: true,
							Default:  defaultString(""),
						},
						"properties": schema.MapAttribute{
							ElementType: types.StringType,
							Optional:    true,
							Computed:    true,
						},
						"aliases": schema.ListAttribute{
							ElementType: types.StringType,
							Optional:    true,
							Computed:    true,
						},
						"validation": schema.SingleNestedAttribute{
							Optional:    true,
							Description: "A validation rule for the input value.",
							Attributes: map[string]schema.Attribute{
								"expression": schema.StringAttribute{
									Required:    true,
									Description: "The conditional expression the input value must satisfy.",
									Validators:  []validator.String{taskGroupNotBlank()},
								},
								"message": schema.StringAttribute{
									Optional:    true,
									Computed:    true,
									Default:     defaultString(""),
									Description: "The message that explains how to correct a value that fails the expression.",
								},
							},
						},
					},
				},
			},
			// ── Nested: task ──────────────────────────────────────────────
			"task": schema.ListNestedAttribute{
				Required:   true,
				Validators: []validator.List{listvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"display_name": schema.StringAttribute{Required: true, Validators: []validator.String{taskGroupNotBlank()}},
						"task_id":      schema.StringAttribute{Required: true, Validators: []validator.String{validate.UUIDStringCanonical()}},
						"task_version": schema.StringAttribute{Required: true, Validators: []validator.String{taskGroupNotBlank()}},
						"task_definition_type": schema.StringAttribute{
							Optional: true,
							Computed: true,
							Default:  defaultString("task"),
						},
						"enabled": schema.BoolAttribute{
							Optional: true,
							Computed: true,
							Default:  defaultBool(true),
						},
						"always_run": schema.BoolAttribute{
							Optional: true,
							Computed: true,
							Default:  defaultBool(false),
						},
						"continue_on_error": schema.BoolAttribute{
							Optional: true,
							Computed: true,
							Default:  defaultBool(false),
						},
						"condition": schema.StringAttribute{
							Optional: true,
							Computed: true,
							Default:  defaultString("succeeded()"),
						},
						"timeout_in_minutes": schema.Int64Attribute{
							Optional: true,
							Computed: true,
							Default:  defaultInt64(0),
						},
						"retry_count_on_task_failure": schema.Int64Attribute{
							Optional: true,
							Computed: true,
							Default:  defaultInt64(0),
						},
						"inputs": schema.MapAttribute{
							ElementType: types.StringType,
							Optional:    true,
							Computed:    true,
						},
						"environment": schema.MapAttribute{
							ElementType: types.StringType,
							Optional:    true,
							Computed:    true,
						},
					},
				},
			},
		},
	}
}
