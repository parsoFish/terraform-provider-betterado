package approvalsandchecks

// task_check_schema.go — the attributes every typed task check resource (Azure Function,
// Azure Monitor) shares, for the resource schema and for the data source schema.

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// taskCheckTypedResourceAttributes returns the attributes shared by the typed task check
// resources; the caller adds its own.
func taskCheckTypedResourceAttributes() map[string]schema.Attribute {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:      true,
			Description:   "The id of the check configuration.",
			PlanModifiers: []planmodifier.String{checkUseStateForUnknown()},
		},
		"project_id": schema.StringAttribute{
			Required:      true,
			Description:   "The id of the project that holds the resource.",
			PlanModifiers: []planmodifier.String{checkRequiresReplace()},
		},
		"target_resource_id": schema.StringAttribute{
			Required:      true,
			Description:   "The id of the resource the check is configured on.",
			PlanModifiers: []planmodifier.String{checkRequiresReplace()},
			Validators:    nonEmpty,
		},
		"target_resource_type": schema.StringAttribute{
			Required:      true,
			Description:   "The type of the resource the check is configured on, for example `endpoint`, `environment`, `variablegroup`, `queue`, `securefile` or `repository`.",
			PlanModifiers: []planmodifier.String{checkRequiresReplace()},
			Validators:    nonEmpty,
		},
		"display_name": schema.StringAttribute{
			Required:    true,
			Description: "The name shown for the check.",
			Validators:  nonEmpty,
		},
		"variable_group_name": schema.StringAttribute{
			Optional:    true,
			Description: "The name of a variable group whose variables the check can use.",
		},
		"retry_interval": schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Default:     staticCheckInt64(0),
			Description: "The minutes between evaluations while the check has not passed. Defaults to `0`.",
			Validators:  []validator.Int64{int64validator.AtLeast(0)},
		},
		"timeout": schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Default:     staticCheckInt64(taskCheckDefaultTimeoutMinutes),
			Description: "The minutes after which the check fails when it has not passed. Defaults to `1440`.",
			Validators:  []validator.Int64{int64validator.AtLeast(1)},
		},
		"version": schema.Int64Attribute{
			Computed:      true,
			Description:   "The version of the check configuration; the service increments it on every write.",
			PlanModifiers: []planmodifier.Int64{checkVersionPlanModifierFn()},
		},
	}
}

// taskCheckTypedDataSourceAttributes returns the data source attributes shared by the typed
// task checks: the lookup keys (`id`, `project_id`) and the common computed attributes.
func taskCheckTypedDataSourceAttributes() map[string]dsschema.Attribute {
	return map[string]dsschema.Attribute{
		"id":                   dsschema.StringAttribute{Required: true, Description: "The id of the check configuration."},
		"project_id":           dsschema.StringAttribute{Required: true, Description: "The id of the project that holds the resource."},
		"target_resource_id":   dsschema.StringAttribute{Computed: true, Description: "The id of the resource the check is configured on."},
		"target_resource_type": dsschema.StringAttribute{Computed: true, Description: "The type of the resource the check is configured on."},
		"display_name":         dsschema.StringAttribute{Computed: true, Description: "The name shown for the check."},
		"variable_group_name":  dsschema.StringAttribute{Computed: true, Description: "The name of the linked variable group, when one is set."},
		"retry_interval":       dsschema.Int64Attribute{Computed: true, Description: "The minutes between evaluations while the check has not passed."},
		"timeout":              dsschema.Int64Attribute{Computed: true, Description: "The minutes after which the check fails when it has not passed."},
		"version":              dsschema.Int64Attribute{Computed: true, Description: "The version of the check configuration."},
	}
}
