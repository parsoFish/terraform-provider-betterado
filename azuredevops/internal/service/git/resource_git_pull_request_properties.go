package git

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// gitPullRequestSystemPropertyPrefix starts the keys of the properties the service keeps itself
// (`Microsoft.Git.PullRequest.IsDraft`, ...): they are neither read into nor written from the state.
const gitPullRequestSystemPropertyPrefix = "Microsoft."

// gitPullRequestPropertyPath is the JSON pointer of a property key (RFC 6901 escaping).
func gitPullRequestPropertyPath(key string) string {
	return "/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(key)
}

// gitPullRequestPropertyMap reads a properties map into Go strings.
func gitPullRequestPropertyMap(ctx context.Context, m types.Map) (map[string]string, diag.Diagnostics) {
	if !gitPullRequestKnown(m) {
		return nil, nil
	}
	out := make(map[string]string, len(m.Elements()))
	diags := m.ElementsAs(ctx, &out, false)
	return out, diags
}

// gitPullRequestPropertiesPatch is the JSON patch that turns the properties have into want: keys
// that are new are added, keys whose value differs are replaced and keys that are gone are removed.
func gitPullRequestPropertiesPatch(have, want map[string]string) []webapi.JsonPatchOperation {
	keys := make([]string, 0, len(have)+len(want))
	for k := range want {
		keys = append(keys, k)
	}
	for k := range have {
		if _, ok := want[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	ops := []webapi.JsonPatchOperation{}
	for _, k := range keys {
		wanted, inWant := want[k]
		stored, inHave := have[k]
		path := gitPullRequestPropertyPath(k)
		switch {
		case inWant && !inHave:
			ops = append(ops, webapi.JsonPatchOperation{Op: &webapi.OperationValues.Add, Path: &path, Value: wanted})
		case inWant && stored != wanted:
			ops = append(ops, webapi.JsonPatchOperation{Op: &webapi.OperationValues.Replace, Path: &path, Value: wanted})
		case !inWant:
			ops = append(ops, webapi.JsonPatchOperation{Op: &webapi.OperationValues.Remove, Path: &path})
		}
	}
	return ops
}

// gitPullRequestParseProperties reads the answer of the properties route: an object with a `value`
// that maps each key to `{"$type": ..., "$value": ...}`. The properties of the service itself are left out.
func gitPullRequestParseProperties(raw interface{}) (map[string]string, error) {
	out := map[string]string{}
	if raw == nil {
		return out, nil
	}
	body, ok := raw.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("unexpected properties answer of type %T", raw)
	}
	value, present := body["value"]
	if !present || value == nil {
		return out, nil
	}
	entries, ok := value.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("unexpected properties value of type %T", value)
	}
	for key, entry := range entries {
		if strings.HasPrefix(key, gitPullRequestSystemPropertyPrefix) {
			continue
		}
		typed, ok := entry.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("property %q has an unexpected shape %T", key, entry)
		}
		out[key] = fmt.Sprint(typed["$value"])
	}
	return out, nil
}

// getPullRequestProperties reads the properties of the pull request.
func (r *gitPullRequestResource) getPullRequestProperties(ctx context.Context, ref gitPullRequestRef) (map[string]string, error) {
	args := git.GetPullRequestPropertiesArgs{
		RepositoryId:  converter.String(ref.repo),
		PullRequestId: converter.Int(ref.id),
	}
	if ref.project != "" {
		args.Project = converter.String(ref.project)
	}
	raw, err := r.clients.GitReposClient.GetPullRequestProperties(ctx, args)
	if err != nil {
		return nil, fmt.Errorf("reading the properties of pull request %s: %w", ref, err)
	}
	props, err := gitPullRequestParseProperties(raw)
	if err != nil {
		return nil, fmt.Errorf("reading the properties of pull request %s: %w", ref, err)
	}
	return props, nil
}

// syncProperties writes the property changes through the properties route of the pull request.
func (r *gitPullRequestResource) syncProperties(ctx context.Context, ref gitPullRequestRef, have, want map[string]string) error {
	ops := gitPullRequestPropertiesPatch(have, want)
	if len(ops) == 0 {
		return nil
	}
	args := git.UpdatePullRequestPropertiesArgs{
		PatchDocument: &ops,
		RepositoryId:  converter.String(ref.repo),
		PullRequestId: converter.Int(ref.id),
	}
	if ref.project != "" {
		args.Project = converter.String(ref.project)
	}
	if _, err := r.clients.GitReposClient.UpdatePullRequestProperties(ctx, args); err != nil {
		return fmt.Errorf("writing the properties of pull request %s: %w", ref, err)
	}
	return nil
}

// gitPullRequestPropertyValue is the Terraform map of a properties read.
func gitPullRequestPropertyValue(props map[string]string) types.Map {
	elems := make(map[string]attr.Value, len(props))
	for k, v := range props {
		elems[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, elems)
}
