package release

// resource_release_definition_phase_ext_framework.go — schema, expand and flatten helpers
// for the deploy phase attributes added on top of the base betterado_release_definition
// resource: the phase reference name, per-artifact download control, the legacy image id,
// the deployment group (machineGroupBasedDeployment) inputs, the parallel execution
// continue-on-error flag and the workflow task continue-on-error flag and check reference.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

const (
	releaseDefinitionPhaseTypeAgent        = "agentBasedDeployment"
	releaseDefinitionPhaseTypeServer       = "runOnServer"
	releaseDefinitionPhaseTypeMachineGroup = "machineGroupBasedDeployment"
)

// releaseDefinitionDownloadModes are the artifact download modes the service stores. "All" is the
// default for every artifact without an entry; the service drops an explicit "All" entry.
var releaseDefinitionDownloadModes = []string{"Skip", "Selective"}

// releaseDefinitionDownloadInputModel maps one ArtifactDownloadInputBase.
type releaseDefinitionDownloadInputModel struct {
	Alias                types.String `tfsdk:"alias"`
	ArtifactDownloadMode types.String `tfsdk:"artifact_download_mode"`
	ArtifactItems        types.List   `tfsdk:"artifact_items"`
	ArtifactType         types.String `tfsdk:"artifact_type"`
}

var releaseDefinitionDownloadInputAttrTypes = map[string]attr.Type{
	"alias":                  types.StringType,
	"artifact_download_mode": types.StringType,
	"artifact_items":         types.ListType{ElemType: types.StringType},
	"artifact_type":          types.StringType,
}

var releaseDefinitionArtifactsDownloadInputAttrTypes = map[string]attr.Type{
	"download_inputs": types.ListType{ElemType: types.ObjectType{AttrTypes: releaseDefinitionDownloadInputAttrTypes}},
}

var releaseDefinitionCheckConfigAttrTypes = map[string]attr.Type{
	"id":            types.StringType,
	"resource_name": types.StringType,
	"resource_type": types.StringType,
	"version":       types.StringType,
}

// releaseDefinitionArtifactsDownloadInputAttribute is deployment_input.artifacts_download_input.
func releaseDefinitionArtifactsDownloadInputAttribute() schema.Attribute {
	return schema.SingleNestedAttribute{
		Optional: true,
		Computed: true,
		MarkdownDescription: "Per-artifact download control of the phase (selective download). Artifacts without an entry " +
			"are downloaded in full. Not available on `runOnServer` phases; always `{download_inputs = []}` on agent phases without entries.",
		Attributes: map[string]schema.Attribute{
			"download_inputs": schema.ListNestedAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "One entry per artifact whose download is skipped or limited to selected items.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"alias": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "Alias of the artifact.",
						},
						"artifact_download_mode": schema.StringAttribute{
							Required: true,
							MarkdownDescription: "`Skip` (download nothing) or `Selective` (download only `artifact_items`). " +
								"Downloading everything is the default and is expressed by omitting the entry.",
							Validators: []validator.String{stringvalidator.OneOf(releaseDefinitionDownloadModes...)},
						},
						"artifact_items": schema.ListAttribute{
							Optional:            true,
							Computed:            true,
							ElementType:         types.StringType,
							MarkdownDescription: "Items to download when the mode is `Selective`.",
						},
						"artifact_type": schema.StringAttribute{
							Optional:            true,
							Computed:            true,
							MarkdownDescription: "Type of the artifact (e.g. `Build`).",
						},
					},
				},
			},
		},
	}
}

// releaseDefinitionCheckConfigAttribute is workflow_task.check_config.
func releaseDefinitionCheckConfigAttribute() schema.Attribute {
	return schema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: "Reference to the approvals-and-checks configuration that injected this task, when there is one (API 7.2). Null otherwise.",
		Attributes: map[string]schema.Attribute{
			"id":            schema.StringAttribute{Computed: true, MarkdownDescription: "Id of the check."},
			"resource_name": schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the protected resource."},
			"resource_type": schema.StringAttribute{Computed: true, MarkdownDescription: "Type of the protected resource."},
			"version":       schema.StringAttribute{Computed: true, MarkdownDescription: "Version of the check."},
		},
	}
}

// releaseDefinitionApplyDeploymentInputExtras writes the phase-type specific deployment input
// attributes onto the raw deploymentInput map. It fails when an attribute is configured on a
// phase type that cannot carry it.
func releaseDefinitionApplyDeploymentInputExtras(ctx context.Context, m deploymentInputModel, phaseType string, di map[string]interface{}) error {
	machineGroup := phaseType == releaseDefinitionPhaseTypeMachineGroup

	if !m.ImageID.IsNull() && !m.ImageID.IsUnknown() {
		if phaseType != releaseDefinitionPhaseTypeAgent {
			return fmt.Errorf("deployment_input.image_id applies to %s phases only, not %s", releaseDefinitionPhaseTypeAgent, phaseType)
		}
		di["imageId"] = int(m.ImageID.ValueInt64())
	}

	if !m.ArtifactsDownloadInput.IsNull() && !m.ArtifactsDownloadInput.IsUnknown() {
		if phaseType == releaseDefinitionPhaseTypeServer {
			return fmt.Errorf("deployment_input.artifacts_download_input does not apply to %s phases", releaseDefinitionPhaseTypeServer)
		}
		download, err := releaseDefinitionExpandArtifactsDownloadInput(ctx, m.ArtifactsDownloadInput)
		if err != nil {
			return err
		}
		di["artifactsDownloadInput"] = download
	}

	if !m.DeploymentHealthOption.IsNull() && !m.DeploymentHealthOption.IsUnknown() {
		if !machineGroup {
			return fmt.Errorf("deployment_input.deployment_health_option applies to %s phases only, not %s", releaseDefinitionPhaseTypeMachineGroup, phaseType)
		}
		di["deploymentHealthOption"] = m.DeploymentHealthOption.ValueString()
	}
	if !m.HealthPercent.IsNull() && !m.HealthPercent.IsUnknown() {
		if !machineGroup {
			return fmt.Errorf("deployment_input.health_percent applies to %s phases only, not %s", releaseDefinitionPhaseTypeMachineGroup, phaseType)
		}
		di["healthPercent"] = int(m.HealthPercent.ValueInt64())
	}
	if !m.Tags.IsNull() && !m.Tags.IsUnknown() {
		var tags []string
		if d := m.Tags.ElementsAs(ctx, &tags, false); d.HasError() {
			return fmt.Errorf("decoding deployment_input.tags: %s", d)
		}
		if len(tags) > 0 {
			if !machineGroup {
				return fmt.Errorf("deployment_input.tags applies to %s phases only, not %s", releaseDefinitionPhaseTypeMachineGroup, phaseType)
			}
			di["tags"] = tags
		}
	}
	return nil
}

// releaseDefinitionExpandArtifactsDownloadInput builds the raw artifactsDownloadInput.
func releaseDefinitionExpandArtifactsDownloadInput(ctx context.Context, obj types.Object) (map[string]interface{}, error) {
	var model struct {
		DownloadInputs types.List `tfsdk:"download_inputs"`
	}
	if d := obj.As(ctx, &model, basetypes.ObjectAsOptions{}); d.HasError() {
		return nil, fmt.Errorf("decoding artifacts_download_input: %s", d)
	}
	inputs := []interface{}{}
	if !model.DownloadInputs.IsNull() && !model.DownloadInputs.IsUnknown() {
		var entries []releaseDefinitionDownloadInputModel
		if d := model.DownloadInputs.ElementsAs(ctx, &entries, false); d.HasError() {
			return nil, fmt.Errorf("decoding artifacts_download_input.download_inputs: %s", d)
		}
		for _, e := range entries {
			entry := map[string]interface{}{
				"alias":                e.Alias.ValueString(),
				"artifactDownloadMode": e.ArtifactDownloadMode.ValueString(),
			}
			if !e.ArtifactType.IsNull() && !e.ArtifactType.IsUnknown() && e.ArtifactType.ValueString() != "" {
				entry["artifactType"] = e.ArtifactType.ValueString()
			}
			if !e.ArtifactItems.IsNull() && !e.ArtifactItems.IsUnknown() {
				var items []string
				if d := e.ArtifactItems.ElementsAs(ctx, &items, false); d.HasError() {
					return nil, fmt.Errorf("decoding artifacts_download_input artifact_items: %s", d)
				}
				entry["artifactItems"] = items
			}
			inputs = append(inputs, entry)
		}
	}
	return map[string]interface{}{"downloadInputs": inputs}, nil
}

// releaseDefinitionFlattenArtifactsDownloadInput maps the raw artifactsDownloadInput; null when absent.
func releaseDefinitionFlattenArtifactsDownloadInput(raw interface{}) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	null := types.ObjectNull(releaseDefinitionArtifactsDownloadInputAttrTypes)
	m, ok := raw.(map[string]interface{})
	if !ok {
		return null, nil
	}
	entries := []attr.Value{}
	if list, ok := m["downloadInputs"].([]interface{}); ok {
		for _, item := range list {
			im, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			alias, _ := im["alias"].(string)
			mode, _ := im["artifactDownloadMode"].(string)
			artifactType := types.StringNull()
			if v, ok := im["artifactType"].(string); ok && v != "" {
				artifactType = types.StringValue(v)
			}
			items := []attr.Value{}
			if v, ok := im["artifactItems"].([]interface{}); ok {
				for _, it := range v {
					if s, ok := it.(string); ok {
						items = append(items, types.StringValue(s))
					}
				}
			}
			itemList, d := types.ListValue(types.StringType, items)
			diags.Append(d...)
			entry, d := types.ObjectValue(releaseDefinitionDownloadInputAttrTypes, map[string]attr.Value{
				"alias":                  types.StringValue(alias),
				"artifact_download_mode": types.StringValue(mode),
				"artifact_items":         itemList,
				"artifact_type":          artifactType,
			})
			diags.Append(d...)
			entries = append(entries, entry)
		}
	}
	entryList, d := types.ListValue(types.ObjectType{AttrTypes: releaseDefinitionDownloadInputAttrTypes}, entries)
	diags.Append(d...)
	obj, d := types.ObjectValue(releaseDefinitionArtifactsDownloadInputAttrTypes, map[string]attr.Value{"download_inputs": entryList})
	diags.Append(d...)
	return obj, diags
}

// releaseDefinitionFlattenDeploymentInputExtras returns the extra deployment_input attribute values
// of a raw deploymentInput map. Values the service does not return are null.
func releaseDefinitionFlattenDeploymentInputExtras(diMap map[string]interface{}) (map[string]attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	imageID := types.Int64Null()
	if v, ok := diMap["imageId"].(float64); ok {
		imageID = types.Int64Value(int64(v))
	}
	healthOption := types.StringNull()
	if v, ok := diMap["deploymentHealthOption"].(string); ok && v != "" {
		healthOption = types.StringValue(v)
	}
	healthPercent := types.Int64Null()
	if v, ok := diMap["healthPercent"].(float64); ok {
		healthPercent = types.Int64Value(int64(v))
	}
	tags := types.ListNull(types.StringType)
	if v, ok := diMap["tags"].([]interface{}); ok {
		vals := make([]attr.Value, 0, len(v))
		for _, tag := range v {
			if s, ok := tag.(string); ok {
				vals = append(vals, types.StringValue(s))
			}
		}
		list, d := types.ListValue(types.StringType, vals)
		diags.Append(d...)
		tags = list
	}
	download, d := releaseDefinitionFlattenArtifactsDownloadInput(diMap["artifactsDownloadInput"])
	diags.Append(d...)
	return map[string]attr.Value{
		"image_id":                 imageID,
		"artifacts_download_input": download,
		"deployment_health_option": healthOption,
		"health_percent":           healthPercent,
		"tags":                     tags,
	}, diags
}

// releaseDefinitionFlattenCheckConfig maps a workflow task's checkConfig; null when absent.
func releaseDefinitionFlattenCheckConfig(raw interface{}) (types.Object, diag.Diagnostics) {
	null := types.ObjectNull(releaseDefinitionCheckConfigAttrTypes)
	m, ok := raw.(map[string]interface{})
	if !ok {
		return null, nil
	}
	str := func(key string) types.String {
		if v, ok := m[key].(string); ok {
			return types.StringValue(v)
		}
		return types.StringNull()
	}
	return types.ObjectValue(releaseDefinitionCheckConfigAttrTypes, map[string]attr.Value{
		"id":            str("id"),
		"resource_name": str("resourceName"),
		"resource_type": str("resourceType"),
		"version":       str("version"),
	})
}
