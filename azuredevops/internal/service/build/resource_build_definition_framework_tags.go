package build

// resource_build_definition_framework_tags.go — the tags of betterado_build_definition.
//
// The service ignores the tags member of a definition write: tags live behind their own route
// (build/definitions/{id}/tags), which adds and removes by name. After every write the tags the
// write itself reported are compared with the configured ones and the difference is applied;
// the list the tag route returns is the state.

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
)

// bdFwTagDiff returns the tags to add and to remove so that current becomes desired. Tag names
// compare case-insensitively, as the service treats them.
func bdFwTagDiff(current, desired []string) (add, remove []string) {
	has := func(list []string, tag string) bool {
		for _, t := range list {
			if strings.EqualFold(t, tag) {
				return true
			}
		}
		return false
	}
	for _, tag := range desired {
		if !has(current, tag) {
			add = append(add, tag)
		}
	}
	for _, tag := range current {
		if !has(desired, tag) {
			remove = append(remove, tag)
		}
	}
	sort.Strings(add)
	sort.Strings(remove)
	return add, remove
}

// bdFwDesiredTags reads the configured tags.
func bdFwDesiredTags(ctx context.Context, tags types.Set) ([]string, error) {
	if !bdFwKnown(tags) {
		return nil, nil
	}
	var out []string
	if diags := tags.ElementsAs(ctx, &out, false); diags.HasError() {
		return nil, fmt.Errorf("reading tags: %s", diags)
	}
	return out, nil
}

// syncBdFwTags brings the tags of a just-written definition to the desired ones and returns the
// tags the definition has afterwards. current is what the write response reported.
func syncBdFwTags(ctx context.Context, c build.Client, projectID string, defID int, current *[]string, desired []string) ([]string, error) {
	have := []string{}
	if current != nil {
		have = *current
	}
	add, remove := bdFwTagDiff(have, desired)
	if len(add) == 0 && len(remove) == 0 {
		return have, nil
	}
	params := build.UpdateTagParameters{}
	if len(add) > 0 {
		params.TagsToAdd = &add
	}
	if len(remove) > 0 {
		params.TagsToRemove = &remove
	}
	after, err := c.UpdateDefinitionTags(ctx, build.UpdateDefinitionTagsArgs{
		UpdateParameters: &params, Project: &projectID, DefinitionId: &defID,
	})
	if err != nil {
		return nil, fmt.Errorf("updating the tags of build definition %d: %w", defID, err)
	}
	if after == nil {
		return nil, fmt.Errorf("the service returned no tag list for build definition %d", defID)
	}
	return *after, nil
}
