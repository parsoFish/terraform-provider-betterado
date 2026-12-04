package workitemtracking

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
)

// witTagMaxNameLength is the longest tag name Azure DevOps accepts.
const witTagMaxNameLength = 400

// witTagTimestampPrecision is the precision last_updated is kept at. The service
// returns the same tag with a millisecond timestamp on one read and with seven
// fractional digits on the next, so every read is truncated to the coarser one.
const witTagTimestampPrecision = time.Millisecond

// witTagFields are the attributes the tag resource and the tag data source share.
type witTagFields struct {
	ID          types.String
	Name        types.String
	LastUpdated types.String
}

// witTagFlatten converts a tag definition from the API.
func witTagFlatten(tag *workitemtracking.WorkItemTagDefinition) (witTagFields, error) {
	if tag == nil || tag.Id == nil || tag.Name == nil {
		return witTagFields{}, fmt.Errorf("the API returned a tag definition without an id or a name")
	}
	lastUpdated := types.StringNull()
	if tag.LastUpdated != nil {
		lastUpdated = types.StringValue(tag.LastUpdated.Time.UTC().Truncate(witTagTimestampPrecision).Format(time.RFC3339Nano))
	}
	return witTagFields{
		ID:          types.StringValue(tag.Id.String()),
		Name:        types.StringValue(*tag.Name),
		LastUpdated: lastUpdated,
	}, nil
}

// witTagReadIsStale reports whether an API answer is older than the state it
// would replace. The service answers a tag read from replicas that, for minutes
// after a rename, return the old name and the old timestamp at random: an answer
// whose last_updated is before the one in state is such a read, not a change made
// outside Terraform (which is always newer).
func witTagReadIsStale(prior types.String, tag *workitemtracking.WorkItemTagDefinition) bool {
	if prior.IsNull() || prior.IsUnknown() || tag == nil || tag.LastUpdated == nil {
		return false
	}
	priorTime, err := time.Parse(time.RFC3339Nano, prior.ValueString())
	if err != nil {
		return false
	}
	return tag.LastUpdated.Time.UTC().Truncate(witTagTimestampPrecision).Before(priorTime)
}

// witTagList returns every tag definition of the project.
func witTagList(ctx context.Context, c witTagLister, project string) ([]workitemtracking.WorkItemTagDefinition, error) {
	tags, err := c.GetTags(ctx, workitemtracking.GetTagsArgs{Project: &project})
	if err != nil {
		return nil, err
	}
	if tags == nil {
		return nil, nil
	}
	return *tags, nil
}

// witTagLister is the part of the work item tracking client the tag lookup needs.
type witTagLister interface {
	GetTags(context.Context, workitemtracking.GetTagsArgs) (*[]workitemtracking.WorkItemTagDefinition, error)
}

// witTagFind returns the definition whose name equals name, ignoring case
// (Azure DevOps tag names are case-insensitive), or nil.
func witTagFind(tags []workitemtracking.WorkItemTagDefinition, name string) *workitemtracking.WorkItemTagDefinition {
	for i := range tags {
		if tags[i].Name != nil && strings.EqualFold(*tags[i].Name, name) {
			return &tags[i]
		}
	}
	return nil
}

// witTagFindByID returns the definition with the given id, or nil.
func witTagFindByID(tags []workitemtracking.WorkItemTagDefinition, id uuid.UUID) *workitemtracking.WorkItemTagDefinition {
	for i := range tags {
		if tags[i].Id != nil && *tags[i].Id == id {
			return &tags[i]
		}
	}
	return nil
}
