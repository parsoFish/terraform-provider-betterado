package build

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// buildSettingsPolicyDoc describes the attributes of a retention policy once, for both schemas.
var buildSettingsPolicyDoc = struct{ branches, artifacts, artifactTypes, daysToKeep, minimumToKeep, deleteRecord, deleteTests string }{
	branches:      "The branch filters the policy applies to, for example `+refs/heads/*`.",
	artifacts:     "The build artifacts to delete when a build is retained out.",
	artifactTypes: "The artifact types to delete, for example `FilePath`, `SymbolStore`, `SymbolRequest` or `PipelineArtifact`.",
	daysToKeep:    "The number of days to keep builds.",
	minimumToKeep: "The minimum number of builds to keep.",
	deleteRecord:  "Whether the build record itself is deleted.",
	deleteTests:   "Whether the test results of the build are deleted.",
}

func buildSettingsResourcePolicyAttribute(description string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:      true,
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
		Attributes: map[string]schema.Attribute{
			"branches": schema.SetAttribute{
				Optional: true, Computed: true, ElementType: types.StringType,
				Description:   buildSettingsPolicyDoc.branches,
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
				Validators:    []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"artifacts": schema.SetAttribute{
				Optional: true, Computed: true, ElementType: types.StringType,
				Description:   buildSettingsPolicyDoc.artifacts,
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
				Validators:    []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"artifact_types_to_delete": schema.SetAttribute{
				Optional: true, Computed: true, ElementType: types.StringType,
				Description:   buildSettingsPolicyDoc.artifactTypes,
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
				Validators:    []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"days_to_keep": schema.Int64Attribute{
				Optional: true, Computed: true,
				Description:   buildSettingsPolicyDoc.daysToKeep,
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
				Validators:    []validator.Int64{int64validator.AtLeast(0)},
			},
			"minimum_to_keep": schema.Int64Attribute{
				Optional: true, Computed: true,
				Description:   buildSettingsPolicyDoc.minimumToKeep,
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
				Validators:    []validator.Int64{int64validator.AtLeast(0)},
			},
			"delete_build_record": schema.BoolAttribute{
				Optional: true, Computed: true,
				Description:   buildSettingsPolicyDoc.deleteRecord,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"delete_test_results": schema.BoolAttribute{
				Optional: true, Computed: true,
				Description:   buildSettingsPolicyDoc.deleteTests,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func buildSettingsDataSourcePolicyAttribute(description string) dsschema.SingleNestedAttribute {
	return dsschema.SingleNestedAttribute{
		Computed:    true,
		Description: description,
		Attributes: map[string]dsschema.Attribute{
			"branches":                 dsschema.SetAttribute{Computed: true, ElementType: types.StringType, Description: buildSettingsPolicyDoc.branches},
			"artifacts":                dsschema.SetAttribute{Computed: true, ElementType: types.StringType, Description: buildSettingsPolicyDoc.artifacts},
			"artifact_types_to_delete": dsschema.SetAttribute{Computed: true, ElementType: types.StringType, Description: buildSettingsPolicyDoc.artifactTypes},
			"days_to_keep":             dsschema.Int64Attribute{Computed: true, Description: buildSettingsPolicyDoc.daysToKeep},
			"minimum_to_keep":          dsschema.Int64Attribute{Computed: true, Description: buildSettingsPolicyDoc.minimumToKeep},
			"delete_build_record":      dsschema.BoolAttribute{Computed: true, Description: buildSettingsPolicyDoc.deleteRecord},
			"delete_test_results":      dsschema.BoolAttribute{Computed: true, Description: buildSettingsPolicyDoc.deleteTests},
		},
	}
}

const (
	buildSettingsDaysDescription = "The number of days a deleted build's record is kept before it is destroyed."
	buildSettingsDefaultDoc      = "The default retention policy a pipeline starts with."
	buildSettingsMaximumDoc      = "The maximum retention policy: the most a pipeline's own policy may keep."
)

func buildSettingsResourceIDAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Computed:      true,
		Description:   "The ID of the project the settings are scoped to, or `organization` when no project is set.",
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}
