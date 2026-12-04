package git

import (
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
)

// gitRepositoryFileMetadataAttrTypes is the object type of the computed
// content_metadata attribute (git.FileContentMetadata). vsLink is left out: it is a
// vsweb:// launch link whose value encodes the version the item was read at, so it
// differs between reads of the same file.
var gitRepositoryFileMetadataAttrTypes = map[string]attr.Type{
	"content_type": types.StringType,
	"encoding":     types.Int64Type,
	"extension":    types.StringType,
	"file_name":    types.StringType,
	"is_binary":    types.BoolType,
	"is_image":     types.BoolType,
}

// gitRepositoryFileFacts holds the read-only facts the resource and the data
// source both expose about one item and the commit it was read at.
type gitRepositoryFileFacts struct {
	CommitID           types.String
	ObjectID           types.String
	OriginalObjectID   types.String
	IsFolder           types.Bool
	IsSymlink          types.Bool
	GitObjectType      types.String
	ContentMetadata    types.Object
	LastChangeCommitID types.String

	AuthorName        types.String
	AuthorEmail       types.String
	AuthorDate        types.String
	AuthorImageURL    types.String
	CommitterName     types.String
	CommitterEmail    types.String
	CommitterDate     types.String
	CommitterImageURL types.String
	CommitMessage     types.String
}

// gitRepositoryFileItemFacts maps a GitItem (read with includeContentMetadata
// and latestProcessedChange) to the item-level facts. Absent fields are null.
func gitRepositoryFileItemFacts(item *git.GitItem) gitRepositoryFileFacts {
	f := gitRepositoryFileFacts{
		CommitID:           types.StringPointerValue(item.CommitId),
		ObjectID:           types.StringPointerValue(item.ObjectId),
		OriginalObjectID:   types.StringPointerValue(item.OriginalObjectId),
		IsFolder:           gitRepositoryFileFlag(item.IsFolder),
		IsSymlink:          gitRepositoryFileFlag(item.IsSymLink),
		GitObjectType:      types.StringNull(),
		ContentMetadata:    gitRepositoryFileMetadataObject(item.ContentMetadata),
		LastChangeCommitID: types.StringNull(),
	}
	if item.GitObjectType != nil {
		f.GitObjectType = types.StringValue(string(*item.GitObjectType))
	}
	if item.LatestProcessedChange != nil {
		f.LastChangeCommitID = types.StringPointerValue(item.LatestProcessedChange.CommitId)
	}
	return f
}

// withCommit returns a copy of f carrying the author, committer and message of
// commit. Fields the commit does not carry stay null.
func (f gitRepositoryFileFacts) withCommit(commit *git.GitCommitRef) gitRepositoryFileFacts {
	f.AuthorName, f.AuthorEmail, f.AuthorDate, f.AuthorImageURL = gitRepositoryFileUser(commit.Author)
	f.CommitterName, f.CommitterEmail, f.CommitterDate, f.CommitterImageURL = gitRepositoryFileUser(commit.Committer)
	f.CommitMessage = types.StringPointerValue(commit.Comment)
	return f
}

func gitRepositoryFileUser(u *git.GitUserDate) (name, email, date, image types.String) {
	name, email, date, image = types.StringNull(), types.StringNull(), types.StringNull(), types.StringNull()
	if u == nil {
		return
	}
	name = types.StringPointerValue(u.Name)
	email = types.StringPointerValue(u.Email)
	image = types.StringPointerValue(u.ImageUrl)
	if u.Date != nil {
		date = types.StringValue(u.Date.Time.UTC().Format(time.RFC3339))
	}
	return
}

func gitRepositoryFileMetadataObject(m *git.FileContentMetadata) types.Object {
	if m == nil {
		return types.ObjectNull(gitRepositoryFileMetadataAttrTypes)
	}
	encoding := types.Int64Null()
	if m.Encoding != nil {
		encoding = types.Int64Value(int64(*m.Encoding))
	}
	return types.ObjectValueMust(gitRepositoryFileMetadataAttrTypes, map[string]attr.Value{
		"content_type": types.StringPointerValue(m.ContentType),
		"encoding":     encoding,
		"extension":    types.StringPointerValue(m.Extension),
		"file_name":    types.StringPointerValue(m.FileName),
		"is_binary":    gitRepositoryFileFlag(m.IsBinary),
		"is_image":     gitRepositoryFileFlag(m.IsImage),
	})
}

// gitRepositoryFileIsBinary reports whether the service flagged the item as binary.
func gitRepositoryFileIsBinary(item *git.GitItem) bool {
	return item != nil && item.ContentMetadata != nil && item.ContentMetadata.IsBinary != nil && *item.ContentMetadata.IsBinary
}

// gitRepositoryFileFlag reads a boolean the service omits when it is false.
func gitRepositoryFileFlag(b *bool) types.Bool {
	return types.BoolValue(b != nil && *b)
}
