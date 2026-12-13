package git

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// gitTagNotFound reports that a repository, or the tag ref in it, does not exist (any more).
var gitTagNotFound = errors.New("git tag not found")

// gitTagZeroObjectID is the all-zero object id the service uses for "no object" in a ref update.
const gitTagZeroObjectID = "0000000000000000000000000000000000000000"

// gitTagSnapshot is one tag as the service reports it.
type gitTagSnapshot struct {
	// ObjectID is the tag object of an annotated tag, the commit of a lightweight tag.
	ObjectID string
	// PeeledObjectID is the commit the tag resolves to.
	PeeledObjectID string
	// Annotated is the annotated tag object; nil for a lightweight tag.
	Annotated *git.GitAnnotatedTag
}

// gitTagProjectID returns the ID of the project owning the repository (the annotated tag routes need one).
// A repository that is gone yields gitTagNotFound.
func gitTagProjectID(ctx context.Context, clients *client.AggregatedClient, repoID string) (string, error) {
	repo, err := clients.GitReposClient.GetRepository(ctx, git.GetRepositoryArgs{RepositoryId: converter.String(repoID)})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return "", gitTagNotFound
		}
		return "", fmt.Errorf("reading repository %q: %w", repoID, err)
	}
	if repo == nil || repo.Project == nil || repo.Project.Id == nil {
		return "", fmt.Errorf("repository %q was returned without its project", repoID)
	}
	return repo.Project.Id.String(), nil
}

// gitTagLookup reads the tag refs/tags/<name> of a repository. A missing repository or tag yields gitTagNotFound.
func gitTagLookup(ctx context.Context, clients *client.AggregatedClient, repoID, name string) (*gitTagSnapshot, error) {
	projectID, err := gitTagProjectID(ctx, clients, repoID)
	if err != nil {
		return nil, err
	}

	refName := REF_TAG_PREFIX + name
	refs, err := clients.GitReposClient.GetRefs(ctx, git.GetRefsArgs{
		RepositoryId: converter.String(repoID),
		Filter:       converter.String(strings.TrimPrefix(refName, "refs/")),
		PeelTags:     converter.Bool(true),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, gitTagNotFound
		}
		return nil, fmt.Errorf("getting refs matching %q: %w", refName, err)
	}
	if refs == nil {
		return nil, gitTagNotFound
	}

	// The filter is a prefix match, only the complete name is this tag.
	for _, ref := range refs.Value {
		if ref.Name == nil || *ref.Name != refName {
			continue
		}
		if ref.ObjectId == nil {
			return nil, fmt.Errorf("ref %q was returned without an object id", refName)
		}
		snap := &gitTagSnapshot{ObjectID: *ref.ObjectId, PeeledObjectID: *ref.ObjectId}
		if ref.PeeledObjectId == nil {
			return snap, nil
		}
		snap.PeeledObjectID = *ref.PeeledObjectId
		tag, err := clients.GitReposClient.GetAnnotatedTag(ctx, git.GetAnnotatedTagArgs{
			Project:      converter.String(projectID),
			RepositoryId: converter.String(repoID),
			ObjectId:     converter.String(snap.ObjectID),
		})
		if err != nil {
			return nil, fmt.Errorf("reading annotated tag object %q of %q: %w", snap.ObjectID, refName, err)
		}
		snap.Annotated = tag
		return snap, nil
	}
	return nil, gitTagNotFound
}

// gitTagFlattenInto writes a tag snapshot into the shared tag attributes. prevMessage is the message already
// known to Terraform (plan or state): the service may normalise trailing whitespace, which must not read as drift.
func gitTagFlattenInto(snap *gitTagSnapshot, prevMessage types.String) (annotated types.Object, objectID, peeledID, taggedDate types.String) {
	objectID = types.StringValue(snap.ObjectID)
	peeledID = types.StringValue(snap.PeeledObjectID)
	taggedDate = types.StringNull()
	annotated = types.ObjectNull(gitTagAnnotatedAttrTypes)
	if snap.Annotated == nil {
		return annotated, objectID, peeledID, taggedDate
	}

	tag := snap.Annotated
	message := types.StringNull()
	if tag.Message != nil {
		message = types.StringValue(*tag.Message)
		if !prevMessage.IsNull() && !prevMessage.IsUnknown() &&
			strings.TrimSpace(prevMessage.ValueString()) == strings.TrimSpace(*tag.Message) {
			message = prevMessage
		}
	}
	taggerName, taggerEmail := types.StringNull(), types.StringNull()
	if tag.TaggedBy != nil {
		if tag.TaggedBy.Name != nil {
			taggerName = types.StringValue(*tag.TaggedBy.Name)
		}
		if tag.TaggedBy.Email != nil {
			taggerEmail = types.StringValue(*tag.TaggedBy.Email)
		}
		if tag.TaggedBy.Date != nil {
			taggedDate = types.StringValue(tag.TaggedBy.Date.Time.UTC().Format(time.RFC3339Nano))
		}
	}
	annotated = types.ObjectValueMust(gitTagAnnotatedAttrTypes, map[string]attr.Value{
		"message":      message,
		"tagger_name":  taggerName,
		"tagger_email": taggerEmail,
	})
	return annotated, objectID, peeledID, taggedDate
}

// gitTagMessageOf returns the message of an annotated_tag object, null when there is none.
func gitTagMessageOf(annotated types.Object) types.String {
	if annotated.IsNull() || annotated.IsUnknown() {
		return types.StringNull()
	}
	if m, ok := annotated.Attributes()["message"].(types.String); ok {
		return m
	}
	return types.StringNull()
}
