package release

import (
	"context"
	"fmt"
	"maps"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const releaseDefinitionVersionTypeKey = "defaultVersionType"

// releaseDefinitionIsStaleRevision reports whether err is the service's refusal of a save that carries an old revision
// (HTTP 400, "You are using an old copy of the release pipeline").
func releaseDefinitionIsStaleRevision(err error) bool {
	return err != nil && strings.Contains(err.Error(), "old copy")
}

// saveDefinition replaces the live definition with def, which was built from the plan. What a save would lose without
// the plan showing it (the ids of the stages, the default versions of the artifacts) is first taken over from the live
// definition.
//
// A revision newer than the one in state means that something saved the definition after Terraform read it. When that
// changed nothing Terraform can see, or only what the plan changes too, the save is repeated with the new revision;
// else it is refused, because the save would undo a change the plan did not show.
func (r *releaseDefinitionFrameworkResource) saveDefinition(ctx context.Context, def *releaseapi.ReleaseDefinition, projectID string, defID int, plan tfsdk.Plan, prior tfsdk.State, state *releaseDefinitionModel) (*releaseapi.ReleaseDefinition, diag.Diagnostics) {
	var diags diag.Diagnostics
	rc := r.client.ReleaseClient
	read := func() *releaseapi.ReleaseDefinition {
		live, err := rc.GetReleaseDefinition(ctx, releaseapi.GetReleaseDefinitionArgs{Project: &projectID, DefinitionId: &defID})
		if err != nil {
			diags.AddError("Update error", fmt.Sprintf("reading release definition (ID: %d) before saving it: %s", defID, err))
			return nil
		}
		return live
	}
	var dropped []string
	planned := def.Artifacts
	save := func(live *releaseapi.ReleaseDefinition) (*releaseapi.ReleaseDefinition, error) {
		def.Artifacts, dropped = releaseDefinitionKeepDefaultVersions(planned, live.Artifacts, state.Artifact)
		releaseDefinitionSetStageIDs(def.Environments, live.Environments, state.Stages)
		def.Environments = releaseDefinitionWithTriggerIDs(def.Environments, defID)
		return rc.UpdateReleaseDefinition(ctx, releaseapi.UpdateReleaseDefinitionArgs{ReleaseDefinition: def, Project: &projectID})
	}

	live := read()
	if live == nil {
		return nil, diags
	}
	updated, err := save(live)
	if releaseDefinitionIsStaleRevision(err) {
		if live = read(); live == nil {
			return nil, diags
		}
		changed, d := releaseDefinitionConflicts(ctx, live, projectID, plan, prior, state)
		diags.Append(d...)
		if diags.HasError() {
			return nil, diags
		}
		if len(changed) == 0 && releaseDefinitionSendsSecret(def) {
			changed = []string{"variables (Azure DevOps does not say whether a secret value changed)"}
		}
		if len(changed) > 0 {
			diags.AddError("Release definition changed since it was read",
				fmt.Sprintf("Release definition %d was saved by somebody else after Terraform read it: it is at revision %d, Terraform read revision %d. "+
					"It differs, or may differ, in: %s. Nothing was saved, because that would have undone the other change. "+
					"Run `terraform plan` again (without -refresh=false) to see it, then apply.",
					defID, converter.ToInt(live.Revision, 0), state.Revision.ValueInt64(), strings.Join(changed, ", ")))
			return nil, diags
		}
		def.Revision = live.Revision
		updated, err = save(live)
	}
	if err != nil {
		diags.AddError("Update error", fmt.Sprintf("updating release definition (ID: %d): %s", defID, err))
		return nil, diags
	}
	if len(dropped) > 0 {
		diags.AddWarning("Artifact default version was not kept",
			fmt.Sprintf("The source of these artifacts changed, so the default version chosen for the old source no longer applies and was not saved: %s. "+
				"To choose one, set the defaultVersion keys in `definition_reference`.", strings.Join(dropped, ", ")))
	}
	return updated, diags
}

// releaseDefinitionNotCompared are the attributes a newer revision may have changed without a conflict: what the service
// or every save changes, what the provider decides, and the tags, which are not saved with the definition.
var releaseDefinitionNotCompared = map[string]bool{
	"id": true, "project_id": true, "revision": true, "comment": true, "tags": true, "force_delete": true, "source": true, "is_deleted": true,
	"created_by": true, "created_on": true, "modified_by": true, "modified_on": true, "last_release_id": true,
}

// releaseDefinitionConflicts names the attributes in which the live definition has a change that neither the state nor
// the plan has.
func releaseDefinitionConflicts(ctx context.Context, live *releaseapi.ReleaseDefinition, projectID string, plan tfsdk.Plan, prior tfsdk.State, state *releaseDefinitionModel) ([]string, diag.Diagnostics) {
	model := *state
	diags := flattenReleaseDefinitionFramework(ctx, live, projectID, &model)
	now := tfsdk.State{Schema: prior.Schema, Raw: prior.Raw}
	diags.Append(now.Set(ctx, &model)...)
	if diags.HasError() {
		return nil, diags
	}
	var nowAttrs, priorAttrs, planAttrs map[string]tftypes.Value
	for raw, into := range map[*tftypes.Value]*map[string]tftypes.Value{&now.Raw: &nowAttrs, &prior.Raw: &priorAttrs, &plan.Raw: &planAttrs} {
		if err := raw.As(into); err != nil {
			diags.AddError("Update error", fmt.Sprintf("comparing the release definition with the one read before: %s", err))
			return nil, diags
		}
	}
	var changed []string
	for name, v := range nowAttrs {
		if !releaseDefinitionNotCompared[name] && releaseDefinitionInConflict(v, priorAttrs[name], planAttrs[name]) {
			changed = append(changed, name)
		}
	}
	sort.Strings(changed)
	return changed, diags
}

// releaseDefinitionInConflict reports whether now differs from prior anywhere but where it is what is planned. Lists are
// compared by element only while all three have the same length.
func releaseDefinitionInConflict(now, prior, plan tftypes.Value) bool {
	if now.Equal(prior) || (plan.IsFullyKnown() && now.Equal(plan)) {
		return false
	}
	if now.IsNull() || prior.IsNull() || plan.IsNull() || !plan.IsKnown() {
		return true
	}
	switch typ := now.Type(); {
	case typ.Is(tftypes.Object{}), typ.Is(tftypes.Map{}):
		var n, s, p map[string]tftypes.Value
		if now.As(&n) != nil || prior.As(&s) != nil || plan.As(&p) != nil {
			return true
		}
		for key := range s {
			_, inNow := n[key]
			_, inPlan := p[key]
			if !inNow && inPlan {
				return true // removed there, kept or changed here
			}
		}
		for key, v := range n {
			planned, inPlan := p[key]
			before, inPrior := s[key]
			switch {
			case key == "current_release_id": // of a stage: a deployment changes it
			case inPrior && !inPlan:
				if !v.Equal(before) {
					return true // changed there, removed here
				}
			case !inPrior && !inPlan:
				return true
			case !inPrior:
				if !planned.IsFullyKnown() || !v.Equal(planned) {
					return true
				}
			case releaseDefinitionInConflict(v, before, planned):
				return true
			}
		}
		return false
	case typ.Is(tftypes.List{}):
		var n, s, p []tftypes.Value
		if now.As(&n) != nil || prior.As(&s) != nil || plan.As(&p) != nil || len(n) != len(s) || len(n) != len(p) {
			return true
		}
		for i := range n {
			if releaseDefinitionInConflict(n[i], s[i], p[i]) {
				return true
			}
		}
		return false
	}
	return true
}

// releaseDefinitionSendsSecret reports whether def carries the value of a secret, at either scope.
func releaseDefinitionSendsSecret(def *releaseapi.ReleaseDefinition) bool {
	scopes := []*map[string]releaseapi.ConfigurationVariableValue{def.Variables}
	if def.Environments != nil {
		for _, env := range *def.Environments {
			scopes = append(scopes, env.Variables)
		}
	}
	for _, vars := range scopes {
		if vars == nil {
			continue
		}
		for _, v := range *vars {
			if converter.ToBool(v.IsSecret, false) && v.Value != nil {
				return true
			}
		}
	}
	return false
}

// releaseDefinitionKeepDefaultVersions returns the planned artifacts with the default version each has on the service,
// which Read shows only for an artifact whose configuration sets it. Without this a save drops it with nothing in the plan.
//
// A key is not taken over when the plan sets it, or when the state has it (the plan then shows its removal). None is taken
// over when the plan sets or removes the version type, since the others only have a meaning with their type, or
// when the artifact now points at another source: the aliases that lose a default version that way are returned.
func releaseDefinitionKeepDefaultVersions(planned, live *[]releaseapi.Artifact, state types.List) (*[]releaseapi.Artifact, []string) {
	if planned == nil || live == nil {
		return planned, nil
	}
	priorRefs := releaseDefinitionArtifactMaps(state, "definition_reference")
	var dropped []string
	result := make([]releaseapi.Artifact, len(*planned))
	for i, artifact := range *planned {
		result[i] = artifact
		current := releaseDefinitionLiveArtifact(artifact, *planned, *live)
		if current == nil || current.DefinitionReference == nil {
			continue
		}
		liveRefs := *current.DefinitionReference
		if !releaseDefinitionSameSource(artifact, *current) {
			if t := releaseDefinitionReferenceID(liveRefs, releaseDefinitionVersionTypeKey); t != "" && !strings.EqualFold(t, "latestType") {
				dropped = append(dropped, releaseDefinitionArtifactAlias(&artifact))
			}
			continue
		}

		refs := maps.Clone(*artifact.DefinitionReference) // not nil: it is the same source as current's
		prior := priorRefs[releaseDefinitionArtifactAlias(current)]
		_, typePlanned := refs[releaseDefinitionVersionTypeKey]
		_, typeInState := prior[releaseDefinitionVersionTypeKey]
		sameType := strings.EqualFold(releaseDefinitionReferenceID(refs, releaseDefinitionVersionTypeKey), releaseDefinitionReferenceID(liveRefs, releaseDefinitionVersionTypeKey))
		if (typePlanned && !sameType) || (!typePlanned && typeInState) {
			continue
		}
		for key, ref := range liveRefs {
			_, isPlanned := refs[key]
			_, inState := prior[key]
			if releaseDefinitionDefaultVersionKeys[key] && !isPlanned && !inState {
				refs[key] = ref
			}
		}
		result[i].DefinitionReference = &refs
	}
	return &result, dropped
}

// releaseDefinitionLiveArtifact finds the live artifact a planned one replaces: the one of the same alias, else, for a
// renamed alias, the only one with the same source whose alias is gone from the plan.
func releaseDefinitionLiveArtifact(artifact releaseapi.Artifact, planned, live []releaseapi.Artifact) *releaseapi.Artifact {
	plannedAliases := map[string]bool{}
	for _, p := range planned {
		plannedAliases[releaseDefinitionArtifactAlias(&p)] = true
	}
	var renamed []*releaseapi.Artifact
	for i := range live {
		alias := releaseDefinitionArtifactAlias(&live[i])
		if alias == releaseDefinitionArtifactAlias(&artifact) {
			return &live[i]
		}
		if !plannedAliases[alias] && releaseDefinitionSameSource(artifact, live[i]) {
			renamed = append(renamed, &live[i])
		}
	}
	if len(renamed) == 1 {
		return renamed[0]
	}
	return nil
}

// releaseDefinitionSameSource reports whether two artifacts are of one type and point at one definition and project.
func releaseDefinitionSameSource(a, b releaseapi.Artifact) bool {
	if !strings.EqualFold(converter.ToString(a.Type, ""), converter.ToString(b.Type, "")) {
		return false
	}
	if a.DefinitionReference == nil || b.DefinitionReference == nil {
		return a.DefinitionReference == b.DefinitionReference
	}
	for _, key := range []string{"definition", "project"} {
		if !strings.EqualFold(releaseDefinitionReferenceID(*a.DefinitionReference, key), releaseDefinitionReferenceID(*b.DefinitionReference, key)) {
			return false
		}
	}
	return true
}

func releaseDefinitionReferenceID(refs map[string]releaseapi.ArtifactSourceReference, key string) string {
	return converter.ToString(refs[key].Id, "")
}

// releaseDefinitionArtifactMaps reads one map attribute of each artifact, by alias.
func releaseDefinitionArtifactMaps(artifacts types.List, attribute string) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, v := range artifacts.Elements() {
		obj, ok := v.(types.Object)
		if !ok {
			continue
		}
		alias, okAlias := obj.Attributes()["alias"].(types.String)
		m, okMap := obj.Attributes()[attribute].(types.Map)
		if !okAlias || !okMap {
			continue
		}
		entries := map[string]string{}
		for key, e := range m.Elements() {
			if s, ok := e.(types.String); ok {
				entries[key] = s.ValueString()
			}
		}
		out[alias.ValueString()] = entries
	}
	return out
}
