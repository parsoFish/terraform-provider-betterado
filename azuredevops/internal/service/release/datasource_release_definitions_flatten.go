package release

import (
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
)

// releaseDefinitionEnvironmentItem is one stage of a listed release definition.
type releaseDefinitionEnvironmentItem struct {
	ID   types.Int64  `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
	Rank types.Int64  `tfsdk:"rank"`
}

// releaseDefinitionArtifactItem is one artifact source of a listed release definition.
type releaseDefinitionArtifactItem struct {
	Alias     types.String `tfsdk:"alias"`
	Type      types.String `tfsdk:"type"`
	IsPrimary types.Bool   `tfsdk:"is_primary"`
	SourceID  types.String `tfsdk:"source_id"`
}

// releaseDefinitionTriggerItem is one trigger of a listed release definition.
type releaseDefinitionTriggerItem struct {
	TriggerType types.String `tfsdk:"trigger_type"`
}

// releaseDefinitionVariableItem is one variable of a listed release definition.
type releaseDefinitionVariableItem struct {
	Value         types.String `tfsdk:"value"`
	IsSecret      types.Bool   `tfsdk:"is_secret"`
	AllowOverride types.Bool   `tfsdk:"allow_override"`
}

// releaseDefinitionItem represents a single item in the release_definitions list.
type releaseDefinitionItem struct {
	ID                types.String                             `tfsdk:"id"`
	Name              types.String                             `tfsdk:"name"`
	Path              types.String                             `tfsdk:"path"`
	Revision          types.Int64                              `tfsdk:"revision"`
	Description       types.String                             `tfsdk:"description"`
	ReleaseNameFormat types.String                             `tfsdk:"release_name_format"`
	CreatedBy         types.String                             `tfsdk:"created_by"`
	CreatedOn         types.String                             `tfsdk:"created_on"`
	ModifiedBy        types.String                             `tfsdk:"modified_by"`
	ModifiedOn        types.String                             `tfsdk:"modified_on"`
	IsDeleted         types.Bool                               `tfsdk:"is_deleted"`
	IsDisabled        types.Bool                               `tfsdk:"is_disabled"`
	Source            types.String                             `tfsdk:"source"`
	Tags              []string                                 `tfsdk:"tags"`
	LastReleaseID     types.Int64                              `tfsdk:"last_release_id"`
	Environments      []releaseDefinitionEnvironmentItem       `tfsdk:"environments"`
	Artifacts         []releaseDefinitionArtifactItem          `tfsdk:"artifacts"`
	Triggers          []releaseDefinitionTriggerItem           `tfsdk:"triggers"`
	Variables         map[string]releaseDefinitionVariableItem `tfsdk:"variables"`
}

// releaseDefinitionsIdentityName is the display name of an identity reference, null when absent.
func releaseDefinitionsIdentityName(ref *webapi.IdentityRef) types.String {
	if ref == nil {
		return types.StringNull()
	}
	return types.StringPointerValue(ref.DisplayName)
}

// releaseDefinitionsTime renders a service timestamp as RFC 3339, null when absent.
func releaseDefinitionsTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

func releaseDefinitionsInt64(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// releaseDefinitionsTriggerType reads the discriminator of a trigger, which the SDK serves as an untyped map.
func releaseDefinitionsTriggerType(trigger interface{}) (string, error) {
	m, ok := trigger.(map[string]interface{})
	if !ok {
		return "", fmt.Errorf("unexpected trigger payload of type %T", trigger)
	}
	triggerType, _ := m["triggerType"].(string)
	return triggerType, nil
}

// flattenReleaseDefinitionItem maps one listed release definition to its state item. Nested
// collections the service did not return (because they were not expanded) stay null.
func flattenReleaseDefinitionItem(def releaseapi.ReleaseDefinition) (releaseDefinitionItem, error) {
	item := releaseDefinitionItem{
		ID:                types.StringValue(""),
		Name:              types.StringValue(""),
		Path:              types.StringValue(""),
		Revision:          releaseDefinitionsInt64(def.Revision),
		Description:       types.StringPointerValue(def.Description),
		ReleaseNameFormat: types.StringPointerValue(def.ReleaseNameFormat),
		CreatedBy:         releaseDefinitionsIdentityName(def.CreatedBy),
		CreatedOn:         releaseDefinitionsTime(def.CreatedOn),
		ModifiedBy:        releaseDefinitionsIdentityName(def.ModifiedBy),
		ModifiedOn:        releaseDefinitionsTime(def.ModifiedOn),
		IsDeleted:         types.BoolPointerValue(def.IsDeleted),
		IsDisabled:        types.BoolPointerValue(def.IsDisabled),
		Source:            types.StringNull(),
		LastReleaseID:     types.Int64Null(),
	}
	if def.Id != nil {
		item.ID = types.StringValue(strconv.Itoa(*def.Id))
	}
	if def.Name != nil {
		item.Name = types.StringValue(*def.Name)
	}
	if def.Path != nil {
		item.Path = types.StringValue(*def.Path)
	}
	if def.Source != nil {
		item.Source = types.StringValue(string(*def.Source))
	}
	if def.LastRelease != nil {
		item.LastReleaseID = releaseDefinitionsInt64(def.LastRelease.Id)
	}
	if def.Tags != nil {
		item.Tags = append([]string{}, *def.Tags...)
		sort.Strings(item.Tags)
	}
	if def.Environments != nil {
		item.Environments = make([]releaseDefinitionEnvironmentItem, 0, len(*def.Environments))
		for _, env := range *def.Environments {
			item.Environments = append(item.Environments, releaseDefinitionEnvironmentItem{
				ID:   releaseDefinitionsInt64(env.Id),
				Name: types.StringPointerValue(env.Name),
				Rank: releaseDefinitionsInt64(env.Rank),
			})
		}
	}
	if def.Artifacts != nil {
		item.Artifacts = make([]releaseDefinitionArtifactItem, 0, len(*def.Artifacts))
		for _, art := range *def.Artifacts {
			item.Artifacts = append(item.Artifacts, releaseDefinitionArtifactItem{
				Alias:     types.StringPointerValue(art.Alias),
				Type:      types.StringPointerValue(art.Type),
				IsPrimary: types.BoolPointerValue(art.IsPrimary),
				SourceID:  types.StringPointerValue(art.SourceId),
			})
		}
	}
	if def.Triggers != nil {
		item.Triggers = make([]releaseDefinitionTriggerItem, 0, len(*def.Triggers))
		for _, trigger := range *def.Triggers {
			triggerType, err := releaseDefinitionsTriggerType(trigger)
			if err != nil {
				return releaseDefinitionItem{}, fmt.Errorf("release definition %s: %w", item.ID.ValueString(), err)
			}
			item.Triggers = append(item.Triggers, releaseDefinitionTriggerItem{TriggerType: types.StringValue(triggerType)})
		}
	}
	if def.Variables != nil {
		item.Variables = make(map[string]releaseDefinitionVariableItem, len(*def.Variables))
		for name, v := range *def.Variables {
			item.Variables[name] = releaseDefinitionVariableItem{
				Value:         types.StringPointerValue(v.Value),
				IsSecret:      types.BoolPointerValue(v.IsSecret),
				AllowOverride: types.BoolPointerValue(v.AllowOverride),
			}
		}
	}
	return item, nil
}
