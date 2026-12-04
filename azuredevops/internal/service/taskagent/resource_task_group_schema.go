package taskagent

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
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
				Required: true,
				PlanModifiers: []planmodifier.String{
					requiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				Required: true,
			},
			"friendly_name": schema.StringAttribute{
				Required: true,
			},
			"description": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  defaultString(""),
			},
			"category": schema.StringAttribute{
				Required: true,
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
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
			},
			// ── Computed ──────────────────────────────────────────────────
			"revision": schema.Int64Attribute{
				Computed: true,
			},
			"definition_type": schema.StringAttribute{
				Computed: true,
			},
			// ── Nested: version ───────────────────────────────────────────
			"version": schema.ListNestedAttribute{
				Optional: true,
				Computed: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"major": schema.Int64Attribute{Required: true},
						"minor": schema.Int64Attribute{Required: true},
						"patch": schema.Int64Attribute{Required: true},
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
				Optional: true,
				Computed: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":  schema.StringAttribute{Required: true},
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
					},
				},
			},
			// ── Nested: task ──────────────────────────────────────────────
			"task": schema.ListNestedAttribute{
				Required: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"display_name": schema.StringAttribute{Required: true},
						"task_id":      schema.StringAttribute{Required: true},
						"task_version": schema.StringAttribute{Required: true},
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
