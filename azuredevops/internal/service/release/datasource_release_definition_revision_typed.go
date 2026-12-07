package release

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
)

// The typed view of a revision: the service answers the revision as plain-text JSON, which
// is decoded into the SDK's release definition and flattened into these attributes.

type releaseRevisionStageModel struct {
	ID        types.Int64  `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	Rank      types.Int64  `tfsdk:"rank"`
	OwnerID   types.String `tfsdk:"owner_id"`
	OwnerName types.String `tfsdk:"owner_name"`
}

type releaseRevisionArtifactModel struct {
	Alias               types.String `tfsdk:"alias"`
	Type                types.String `tfsdk:"type"`
	IsPrimary           types.Bool   `tfsdk:"is_primary"`
	IsRetained          types.Bool   `tfsdk:"is_retained"`
	DefinitionReference types.Map    `tfsdk:"definition_reference"`
}

type releaseRevisionVariableModel struct {
	Name          types.String `tfsdk:"name"`
	Value         types.String `tfsdk:"value"`
	IsSecret      types.Bool   `tfsdk:"is_secret"`
	AllowOverride types.Bool   `tfsdk:"allow_override"`
}

type releaseRevisionTriggerModel struct {
	TriggerType         types.String `tfsdk:"trigger_type"`
	ArtifactAlias       types.String `tfsdk:"artifact_alias"`
	ScheduleTimeZoneID  types.String `tfsdk:"schedule_time_zone_id"`
	ScheduleStartHours  types.Int64  `tfsdk:"schedule_start_hours"`
	ScheduleStartMinute types.Int64  `tfsdk:"schedule_start_minutes"`
}

// releaseRevisionTypedModel is the typed part of the data source's state.
type releaseRevisionTypedModel struct {
	Name              types.String                   `tfsdk:"name"`
	Path              types.String                   `tfsdk:"path"`
	Description       types.String                   `tfsdk:"description"`
	ReleaseNameFormat types.String                   `tfsdk:"release_name_format"`
	Source            types.String                   `tfsdk:"source"`
	CreatedOn         types.String                   `tfsdk:"created_on"`
	CreatedByName     types.String                   `tfsdk:"created_by_name"`
	ModifiedOn        types.String                   `tfsdk:"modified_on"`
	ModifiedByName    types.String                   `tfsdk:"modified_by_name"`
	Comment           types.String                   `tfsdk:"comment"`
	Tags              []string                       `tfsdk:"tags"`
	VariableGroups    []int64                        `tfsdk:"variable_groups"`
	Stages            []releaseRevisionStageModel    `tfsdk:"stages"`
	Artifacts         []releaseRevisionArtifactModel `tfsdk:"artifacts"`
	Variables         []releaseRevisionVariableModel `tfsdk:"variables"`
	Triggers          []releaseRevisionTriggerModel  `tfsdk:"triggers"`
}

// releaseRevisionTypedAttributes are the computed attributes added next to json_content.
func releaseRevisionTypedAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"name":                schema.StringAttribute{Computed: true, Description: "The name of the release definition at this revision."},
		"path":                schema.StringAttribute{Computed: true, Description: "The folder path of the release definition at this revision."},
		"description":         schema.StringAttribute{Computed: true, Description: "The description at this revision."},
		"release_name_format": schema.StringAttribute{Computed: true, Description: "The release name format at this revision."},
		"source":              schema.StringAttribute{Computed: true, Description: "How the definition was created (restApi, userInterface, ibiza, portalExtensionApi)."},
		"created_on":          schema.StringAttribute{Computed: true, Description: "When the definition was created (RFC3339)."},
		"created_by_name":     schema.StringAttribute{Computed: true, Description: "The display name of the identity that created the definition."},
		"modified_on":         schema.StringAttribute{Computed: true, Description: "When this revision was made (RFC3339)."},
		"modified_by_name":    schema.StringAttribute{Computed: true, Description: "The display name of the identity that made this revision."},
		"comment":             schema.StringAttribute{Computed: true, Description: "The comment recorded with this revision."},
		"tags":                schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The tags of the definition at this revision."},
		"variable_groups":     schema.ListAttribute{Computed: true, ElementType: types.Int64Type, Description: "The IDs of the variable groups linked at definition level."},
		"stages": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The stages (environments) at this revision.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"id":         schema.Int64Attribute{Computed: true, Description: "The stage ID."},
				"name":       schema.StringAttribute{Computed: true, Description: "The stage name."},
				"rank":       schema.Int64Attribute{Computed: true, Description: "The stage rank."},
				"owner_id":   schema.StringAttribute{Computed: true, Description: "The ID of the stage owner."},
				"owner_name": schema.StringAttribute{Computed: true, Description: "The display name of the stage owner."},
			}},
		},
		"artifacts": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The artifacts at this revision.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"alias":                schema.StringAttribute{Computed: true, Description: "The artifact alias."},
				"type":                 schema.StringAttribute{Computed: true, Description: "The artifact type, for example Build."},
				"is_primary":           schema.BoolAttribute{Computed: true, Description: "Whether the artifact is the primary one."},
				"is_retained":          schema.BoolAttribute{Computed: true, Description: "Whether the artifact is retained by the release."},
				"definition_reference": schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "The artifact source, as reference name to ID (for example project and definition)."},
			}},
		},
		"variables": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The definition-level variables at this revision, sorted by name. The value of a secret variable is not returned by the service and is null.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"name":           schema.StringAttribute{Computed: true, Description: "The variable name."},
				"value":          schema.StringAttribute{Computed: true, Description: "The variable value; null for a secret."},
				"is_secret":      schema.BoolAttribute{Computed: true, Description: "Whether the variable is a secret; false when the service does not say."},
				"allow_override": schema.BoolAttribute{Computed: true, Description: "Whether the value can be overridden when a release is created."},
			}},
		},
		"triggers": schema.ListNestedAttribute{
			Computed:    true,
			Description: "The release triggers at this revision.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"trigger_type":           schema.StringAttribute{Computed: true, Description: "The trigger type: artifactSource, schedule, sourceRepo, containerImage, package or pullRequest."},
				"artifact_alias":         schema.StringAttribute{Computed: true, Description: "The artifact alias of an artifact trigger."},
				"schedule_time_zone_id":  schema.StringAttribute{Computed: true, Description: "The time zone of a schedule trigger."},
				"schedule_start_hours":   schema.Int64Attribute{Computed: true, Description: "The start hour of a schedule trigger."},
				"schedule_start_minutes": schema.Int64Attribute{Computed: true, Description: "The start minute of a schedule trigger."},
			}},
		},
	}
}

// decodeReleaseRevision decodes the plain-text JSON of a revision.
func decodeReleaseRevision(raw []byte) (*releaseapi.ReleaseDefinition, error) {
	var def releaseapi.ReleaseDefinition
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), &def); err != nil {
		return nil, fmt.Errorf("decoding the revision JSON: %w", err)
	}
	return &def, nil
}

// flattenReleaseRevision builds the typed state of a revision.
func flattenReleaseRevision(def *releaseapi.ReleaseDefinition) (releaseRevisionTypedModel, error) {
	m := releaseRevisionTypedModel{
		Name:              releaseReadsStringPtr(def.Name),
		Path:              releaseReadsStringPtr(def.Path),
		Description:       releaseReadsStringPtr(def.Description),
		ReleaseNameFormat: releaseReadsStringPtr(def.ReleaseNameFormat),
		Source:            types.StringNull(),
		CreatedOn:         releaseReadsTime(def.CreatedOn),
		ModifiedOn:        releaseReadsTime(def.ModifiedOn),
		Comment:           releaseReadsStringPtr(def.Comment),
		Tags:              make([]string, 0),
		VariableGroups:    make([]int64, 0),
		Stages:            make([]releaseRevisionStageModel, 0),
		Artifacts:         make([]releaseRevisionArtifactModel, 0),
		Variables:         make([]releaseRevisionVariableModel, 0),
		Triggers:          make([]releaseRevisionTriggerModel, 0),
	}
	if def.Source != nil {
		m.Source = types.StringValue(string(*def.Source))
	}
	_, m.CreatedByName = releaseReadsIdentity(def.CreatedBy)
	_, m.ModifiedByName = releaseReadsIdentity(def.ModifiedBy)
	if def.Tags != nil {
		m.Tags = append(m.Tags, *def.Tags...)
	}
	if def.VariableGroups != nil {
		for _, g := range *def.VariableGroups {
			m.VariableGroups = append(m.VariableGroups, int64(g))
		}
	}
	if def.Environments != nil {
		for _, e := range *def.Environments {
			stage := releaseRevisionStageModel{ID: releaseReadsInt64(e.Id), Name: releaseReadsStringPtr(e.Name), Rank: releaseReadsInt64(e.Rank)}
			stage.OwnerID, stage.OwnerName = releaseReadsIdentity(e.Owner)
			m.Stages = append(m.Stages, stage)
		}
	}
	if def.Artifacts != nil {
		for _, a := range *def.Artifacts {
			ref := make(map[string]attr.Value)
			if a.DefinitionReference != nil {
				for k, v := range *a.DefinitionReference {
					ref[k] = releaseReadsStringPtr(v.Id)
				}
			}
			refValue, diags := types.MapValue(types.StringType, ref)
			if diags.HasError() {
				return m, fmt.Errorf("building the definition reference of artifact: %v", diags)
			}
			m.Artifacts = append(m.Artifacts, releaseRevisionArtifactModel{
				Alias:               releaseReadsStringPtr(a.Alias),
				Type:                releaseReadsStringPtr(a.Type),
				IsPrimary:           releaseReadsBoolPtr(a.IsPrimary),
				IsRetained:          releaseReadsBoolPtr(a.IsRetained),
				DefinitionReference: refValue,
			})
		}
	}
	if def.Variables != nil {
		names := make([]string, 0, len(*def.Variables))
		for name := range *def.Variables {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			v := (*def.Variables)[name]
			// The service leaves isSecret out for a plain variable.
			isSecret := v.IsSecret != nil && *v.IsSecret
			m.Variables = append(m.Variables, releaseRevisionVariableModel{
				Name:          types.StringValue(name),
				Value:         releaseReadsStringPtr(v.Value),
				IsSecret:      types.BoolValue(isSecret),
				AllowOverride: releaseReadsBoolPtr(v.AllowOverride),
			})
		}
	}
	if def.Triggers != nil {
		for _, raw := range *def.Triggers {
			m.Triggers = append(m.Triggers, flattenReleaseRevisionTrigger(raw))
		}
	}
	return m, nil
}

// flattenReleaseRevisionTrigger reads the fields of a trigger the service returns as a free-form object.
func flattenReleaseRevisionTrigger(raw interface{}) releaseRevisionTriggerModel {
	t := releaseRevisionTriggerModel{
		TriggerType:         types.StringNull(),
		ArtifactAlias:       types.StringNull(),
		ScheduleTimeZoneID:  types.StringNull(),
		ScheduleStartHours:  types.Int64Null(),
		ScheduleStartMinute: types.Int64Null(),
	}
	obj, ok := raw.(map[string]interface{})
	if !ok {
		return t
	}
	if v, ok := obj["triggerType"].(string); ok {
		t.TriggerType = types.StringValue(v)
	}
	if v, ok := obj["artifactAlias"].(string); ok {
		t.ArtifactAlias = types.StringValue(v)
	}
	if sched, ok := obj["schedule"].(map[string]interface{}); ok {
		if v, ok := sched["timeZoneId"].(string); ok {
			t.ScheduleTimeZoneID = types.StringValue(v)
		}
		if v, ok := sched["startHours"].(float64); ok {
			t.ScheduleStartHours = types.Int64Value(int64(v))
		}
		if v, ok := sched["startMinutes"].(float64); ok {
			t.ScheduleStartMinute = types.Int64Value(int64(v))
		}
	}
	return t
}
