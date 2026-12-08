package policybase

import (
	"context"
	"fmt"

	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
)

const attrRepositoryIDs = "repository_ids"

// RepositoryIDs is the layout of a repository policy: the type's fields are
// attributes of the resource itself, next to repository_ids, the list of
// repositories the policy applies to (empty for the whole project).
type RepositoryIDs struct {
	// DataDescription describes the data source's repository_ids attribute.
	DataDescription string
}

func (RepositoryIDs) resourceParts(s Spec) (map[string]rschema.Attribute, map[string]rschema.Block) {
	attrs := s.fieldAttributes()
	attrs[attrRepositoryIDs] = rschema.ListAttribute{
		ElementType: types.StringType,
		Optional:    true,
		Computed:    true,
		Default:     EmptyStringList("defaults to empty list (project-wide policy)"),
	}
	return attrs, nil
}

func (r RepositoryIDs) dataParts(s Spec) map[string]dschema.Attribute {
	attrs := s.fieldDataAttributes()
	attrs[attrRepositoryIDs] = dschema.ListAttribute{
		ElementType: types.StringType,
		Computed:    true,
		Description: r.DataDescription,
	}
	return attrs
}

func (RepositoryIDs) expandSettings(ctx context.Context, s Spec, in Values) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics
	scopes, d := expandRepositoryIDs(ctx, in.List(attrRepositoryIDs))
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}
	settings := map[string]any{}
	diags.Append(s.expandFields(ctx, in, settings)...)
	if diags.HasError() {
		return nil, diags
	}
	settings[attrScope] = scopes
	return settings, diags
}

func (RepositoryIDs) flattenSettings(ctx context.Context, s Spec, pc *policy.PolicyConfiguration, raw map[string]any, out Values) diag.Diagnostics {
	var diags diag.Diagnostics
	repoIDs, d := flattenRepositoryIDs(ctx, raw)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	out[attrRepositoryIDs] = repoIDs
	fields, d := s.flattenFields(ctx, pc, raw)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	for name, v := range fields {
		out[name] = v
	}
	return diags
}

// expandRepositoryIDs converts a list of repository ids into the policy
// settings' scope: one entry per repository, or a single entry with an empty
// repositoryId for a project-wide policy.
func expandRepositoryIDs(ctx context.Context, repoIDs types.List) ([]map[string]interface{}, diag.Diagnostics) {
	var diags diag.Diagnostics

	var ids []string
	diags.Append(repoIDs.ElementsAs(ctx, &ids, false)...)
	if diags.HasError() {
		return nil, diags
	}

	if len(ids) == 0 {
		return []map[string]interface{}{
			{"repositoryId": ""},
		}, diags
	}

	scopes := make([]map[string]interface{}, len(ids))
	for i, id := range ids {
		scopes[i] = map[string]interface{}{
			"repositoryId": id,
		}
	}
	return scopes, diags
}

// flattenRepositoryIDs reads the repository ids of the policy settings' scope.
// It always returns a known list: a null one would make Terraform report an
// inconsistent result after apply when the plan held an empty list.
func flattenRepositoryIDs(ctx context.Context, raw map[string]interface{}) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	ids := []string{}
	if scopesSlice, ok := raw[attrScope].([]interface{}); ok {
		for _, s := range scopesSlice {
			sm, ok := s.(map[string]interface{})
			if !ok {
				continue
			}
			if v, ok := sm["repositoryId"]; ok && v != nil {
				if id := fmt.Sprintf("%v", v); id != "" {
					ids = append(ids, id)
				}
			}
		}
	}
	listVal, d := types.ListValueFrom(ctx, types.StringType, ids)
	diags.Append(d...)
	return listVal, diags
}
