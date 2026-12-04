package git

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// gitPullRequestLabelNames reads a label set into sorted names.
func gitPullRequestLabelNames(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	if !gitPullRequestKnown(set) {
		return nil, nil
	}
	var names []string
	diags := set.ElementsAs(ctx, &names, false)
	sort.Strings(names)
	return names, diags
}

// gitPullRequestLabelDiff returns the names to add and to remove to turn have into want.
func gitPullRequestLabelDiff(have, want []string) (add, remove []string) {
	inHave := make(map[string]bool, len(have))
	for _, n := range have {
		inHave[n] = true
	}
	inWant := make(map[string]bool, len(want))
	for _, n := range want {
		inWant[n] = true
		if !inHave[n] {
			add = append(add, n)
		}
	}
	for _, n := range have {
		if !inWant[n] {
			remove = append(remove, n)
		}
	}
	return add, remove
}

// syncLabels writes the label changes: labels have routes of their own and are not part of the
// pull request update.
func (r *gitPullRequestResource) syncLabels(ctx context.Context, ref gitPullRequestRef, have, want []string) error {
	add, remove := gitPullRequestLabelDiff(have, want)
	for _, name := range remove {
		args := git.DeletePullRequestLabelsArgs{
			RepositoryId:  converter.String(ref.repo),
			PullRequestId: converter.Int(ref.id),
			LabelIdOrName: converter.String(name),
		}
		if ref.project != "" {
			args.Project = converter.String(ref.project)
		}
		if err := r.clients.GitReposClient.DeletePullRequestLabels(ctx, args); err != nil {
			return fmt.Errorf("removing label %q from pull request %s: %w", name, ref, err)
		}
	}
	for _, name := range add {
		args := git.CreatePullRequestLabelArgs{
			Label:         &core.WebApiCreateTagRequestData{Name: converter.String(name)},
			RepositoryId:  converter.String(ref.repo),
			PullRequestId: converter.Int(ref.id),
		}
		if ref.project != "" {
			args.Project = converter.String(ref.project)
		}
		if _, err := r.clients.GitReposClient.CreatePullRequestLabel(ctx, args); err != nil {
			return fmt.Errorf("adding label %q to pull request %s: %w", name, ref, err)
		}
	}
	return nil
}
