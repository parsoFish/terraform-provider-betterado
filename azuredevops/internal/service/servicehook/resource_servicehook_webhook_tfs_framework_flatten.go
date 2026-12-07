package servicehook

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
)

// tfsIdentityAttrTypes is the object type of created_by.
var tfsIdentityAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"display_name": types.StringType,
	"unique_name":  types.StringType,
}

// tfsComputedString turns an optional server-computed string into state: absent
// is null, never unknown (an unknown left in state after apply is an error).
func tfsComputedString(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

// tfsComputedTime formats an optional server-computed timestamp as RFC 3339,
// null when the service sent none.
func tfsComputedTime(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

// tfsIdentity flattens an IdentityRef into an identity attribute (created_by, modified_by, subscriber).
func tfsIdentity(id *webapi.IdentityRef) types.Object {
	if id == nil {
		return types.ObjectNull(tfsIdentityAttrTypes)
	}
	return types.ObjectValueMust(tfsIdentityAttrTypes, map[string]attr.Value{
		"id":           tfsComputedString(id.Id),
		"display_name": tfsComputedString(id.DisplayName),
		"unique_name":  tfsComputedString(id.UniqueName),
	})
}

// tfsLinksChanged reads the linksChanged filter back. A service that drops a
// boolean input set to false is indistinguishable from "not set", so a
// configured false (prior) is kept rather than turned into null.
func tfsLinksChanged(pi map[string]string, prior types.Bool) types.Bool {
	if v, ok := pi["linksChanged"]; ok {
		if b, err := strconv.ParseBool(v); err == nil {
			return types.BoolValue(b)
		}
	}
	if !prior.IsNull() && !prior.IsUnknown() && !prior.ValueBool() {
		return prior
	}
	return types.BoolNull()
}

// tfsDecodeHeaders decodes the newline-delimited "name:value" httpHeaders input.
// Values are returned exactly as stored.
func tfsDecodeHeaders(raw string) map[string]string {
	headers := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) == 2 {
			headers[strings.TrimSpace(parts[0])] = parts[1]
		}
	}
	return headers
}

func (r *servicehookWebhookTfsResource) flattenSubscription(ctx context.Context, sub *servicehooks.Subscription, model *servicehookWebhookTfsModel) error {
	if sub == nil {
		return nil
	}

	// Server-computed values: always resolved, null when the service sent none.
	model.ActionDescription = tfsComputedString(sub.ActionDescription)
	model.EventDescription = tfsComputedString(sub.EventDescription)
	model.CreatedBy = tfsIdentity(sub.CreatedBy)
	model.CreatedDate = tfsComputedTime(sub.CreatedDate)
	model.ModifiedDate = tfsComputedTime(sub.ModifiedDate)
	model.LastProbationRetryDate = tfsComputedTime(sub.LastProbationRetryDate)
	model.ModifiedBy = tfsIdentity(sub.ModifiedBy)
	model.Subscriber = tfsIdentity(sub.Subscriber)
	model.ProbationRetries = types.Int64Null()
	if sub.ProbationRetries != nil {
		model.ProbationRetries = types.Int64Value(int64(*sub.ProbationRetries))
	}
	model.Status = types.StringNull()
	if sub.Status != nil {
		model.Status = types.StringValue(string(*sub.Status))
	}

	if sub.ConsumerInputs != nil {
		ci := *sub.ConsumerInputs
		model.URL = types.StringValue(ci["url"])

		if v, err := strconv.ParseBool(ci["acceptUntrustedCerts"]); err == nil {
			model.AcceptUntrustedCerts = types.BoolValue(v)
		}
		if v, ok := ci["resourceDetailsToSend"]; ok {
			model.ResourceDetailsToSend = types.StringValue(v)
		}
		if v, ok := ci["messagesToSend"]; ok {
			model.MessagesToSend = types.StringValue(v)
		}
		if v, ok := ci["detailedMessagesToSend"]; ok {
			model.DetailedMessagesToSend = types.StringValue(v)
		}
		// An input the service no longer holds is the attribute's default (""),
		// not the stale previous value.
		model.BasicAuthUsername = types.StringValue(ci["basicAuthUsername"])
		model.BusinessJustification = tfsOptionalString(ci["businessJustification"])

		headers := tfsDecodeHeaders(ci["httpHeaders"])
		switch {
		case len(headers) > 0:
			mapVal, diags := types.MapValueFrom(ctx, types.StringType, headers)
			if diags.HasError() {
				return fmt.Errorf("building http_headers map: %s", diags)
			}
			model.HttpHeaders = mapVal
		case !model.HttpHeaders.IsNull() && !model.HttpHeaders.IsUnknown() && len(model.HttpHeaders.Elements()) == 0:
			// A configured empty map stays empty.
		default:
			model.HttpHeaders = types.MapNull(types.StringType)
		}
	}

	if sub.ResourceVersion != nil {
		model.ResourceVersion = types.StringValue(*sub.ResourceVersion)
	}

	if sub.PublisherInputs != nil {
		pi := *sub.PublisherInputs
		model.ProjectID = types.StringValue(pi["projectId"])
		model.TeamID = tfsOptionalString(pi["teamId"])
		model.SubscriberID = tfsOptionalString(pi["subscriberId"])
		model.TfsSubscriptionID = tfsOptionalString(pi["tfsSubscriptionId"])

		// What the plan or state said about links_changed, before the blocks are rebuilt.
		var priorCreatedLinks, priorUpdatedLinks types.Bool = types.BoolNull(), types.BoolNull()
		if len(model.WorkItemCreated) > 0 {
			priorCreatedLinks = model.WorkItemCreated[0].LinksChanged
		}
		if len(model.WorkItemUpdated) > 0 {
			priorUpdatedLinks = model.WorkItemUpdated[0].LinksChanged
		}

		// Clear all event type blocks then set only the active one.
		model.BuildCompleted = []buildCompletedModel{}
		model.GitPullRequestCommented = []gitPullRequestCommentedModel{}
		model.GitPullRequestCreated = []gitPullRequestCreatedModel{}
		model.GitPullRequestMergeAttempted = []gitPullRequestMergeAttemptedModel{}
		model.GitPullRequestUpdated = []gitPullRequestUpdatedModel{}
		model.GitPush = []gitPushModel{}
		model.RepositoryCreated = []repositoryCreatedModel{}
		model.RepositoryDeleted = []repositoryDeletedModel{}
		model.RepositoryForked = []repositoryForkedModel{}
		model.RepositoryRenamed = []repositoryRenamedModel{}
		model.RepositoryStatusChanged = []repositoryStatusChangedModel{}
		model.ServiceConnectionCreated = []serviceConnectionCreatedModel{}
		model.ServiceConnectionUpdated = []serviceConnectionUpdatedModel{}
		model.TfvcCheckin = []tfvcCheckinModel{}
		model.WorkItemCommented = []workItemCommentedModel{}
		model.WorkItemCreated = []workItemCreatedModel{}
		model.WorkItemDeleted = []workItemDeletedModel{}
		model.WorkItemRestored = []workItemRestoredModel{}
		model.WorkItemUpdated = []workItemUpdatedModel{}

		if sub.EventType == nil {
			return nil
		}

		// The events without inputs of their own filter on the top-level
		// project; their nested project_id mirrors it.
		nestedProjectID := model.ProjectID

		switch *sub.EventType {
		case "build.complete":
			model.BuildCompleted = []buildCompletedModel{{
				DefinitionName: tfsOptionalString(pi["definitionName"]),
				BuildStatus:    tfsOptionalString(pi["buildStatus"]),
			}}

		case "ms.vss-code.git-pullrequest-comment-event":
			model.GitPullRequestCommented = []gitPullRequestCommentedModel{{
				RepositoryID: tfsOptionalString(pi["repository"]),
				Branch:       tfsOptionalString(pi["branch"]),
			}}

		case "git.pullrequest.created":
			model.GitPullRequestCreated = []gitPullRequestCreatedModel{{
				RepositoryID:                 tfsOptionalString(pi["repository"]),
				PullRequestCreatedBy:         tfsOptionalString(pi["pullrequestCreatedBy"]),
				PullRequestReviewersContains: tfsOptionalString(pi["pullrequestReviewersContains"]),
				Branch:                       tfsOptionalString(pi["branch"]),
			}}

		case "git.pullrequest.merged":
			model.GitPullRequestMergeAttempted = []gitPullRequestMergeAttemptedModel{{
				RepositoryID:                 tfsOptionalString(pi["repository"]),
				PullRequestCreatedBy:         tfsOptionalString(pi["pullrequestCreatedBy"]),
				PullRequestReviewersContains: tfsOptionalString(pi["pullrequestReviewersContains"]),
				Branch:                       tfsOptionalString(pi["branch"]),
				MergeResult:                  tfsOptionalString(pi["mergeResult"]),
			}}

		case "git.pullrequest.updated":
			model.GitPullRequestUpdated = []gitPullRequestUpdatedModel{{
				NotificationType:             tfsOptionalString(pi["notificationType"]),
				RepositoryID:                 tfsOptionalString(pi["repository"]),
				PullRequestCreatedBy:         tfsOptionalString(pi["pullrequestCreatedBy"]),
				PullRequestReviewersContains: tfsOptionalString(pi["pullrequestReviewersContains"]),
				Branch:                       tfsOptionalString(pi["branch"]),
			}}

		case "git.push":
			model.GitPush = []gitPushModel{{
				Branch:       tfsOptionalString(pi["branch"]),
				PushedBy:     tfsOptionalString(pi["pushedBy"]),
				RepositoryID: tfsOptionalString(pi["repository"]),
			}}

		case "git.repo.created":
			model.RepositoryCreated = []repositoryCreatedModel{{
				ProjectID: nestedProjectID,
			}}

		case "git.repo.deleted":
			model.RepositoryDeleted = []repositoryDeletedModel{{
				RepositoryID: tfsOptionalString(pi["repository"]),
			}}

		case "git.repo.forked":
			model.RepositoryForked = []repositoryForkedModel{{
				RepositoryID: tfsOptionalString(pi["repository"]),
			}}

		case "git.repo.renamed":
			model.RepositoryRenamed = []repositoryRenamedModel{{
				RepositoryID: tfsOptionalString(pi["repository"]),
			}}

		case "git.repo.statuschanged":
			model.RepositoryStatusChanged = []repositoryStatusChangedModel{{
				RepositoryID: tfsOptionalString(pi["repository"]),
			}}

		case "ms.vss-endpoint.endpoint-created":
			model.ServiceConnectionCreated = []serviceConnectionCreatedModel{{
				ProjectID: nestedProjectID,
			}}

		case "ms.vss-endpoint.endpoint-updated":
			model.ServiceConnectionUpdated = []serviceConnectionUpdatedModel{{
				ProjectID: nestedProjectID,
			}}

		case "tfvc.checkin":
			model.TfvcCheckin = []tfvcCheckinModel{{
				Path: types.StringValue(pi["path"]), // Required field — always set
			}}

		case "workitem.commented":
			model.WorkItemCommented = []workItemCommentedModel{{
				AreaPath:       tfsOptionalString(pi["areaPath"]),
				CommentPattern: tfsOptionalString(pi["commentPattern"]),
				WorkItemType:   tfsOptionalString(pi["workItemType"]),
				Tag:            tfsOptionalString(pi["tag"]),
			}}

		case "workitem.created":
			model.WorkItemCreated = []workItemCreatedModel{{
				AreaPath:     tfsOptionalString(pi["areaPath"]),
				WorkItemType: tfsOptionalString(pi["workItemType"]),
				LinksChanged: tfsLinksChanged(pi, priorCreatedLinks),
				Tag:          tfsOptionalString(pi["tag"]),
			}}

		case "workitem.deleted":
			model.WorkItemDeleted = []workItemDeletedModel{{
				AreaPath:     tfsOptionalString(pi["areaPath"]),
				WorkItemType: tfsOptionalString(pi["workItemType"]),
				Tag:          tfsOptionalString(pi["tag"]),
			}}

		case "workitem.restored":
			model.WorkItemRestored = []workItemRestoredModel{{
				AreaPath:     tfsOptionalString(pi["areaPath"]),
				WorkItemType: tfsOptionalString(pi["workItemType"]),
				Tag:          tfsOptionalString(pi["tag"]),
			}}

		case "workitem.updated":
			model.WorkItemUpdated = []workItemUpdatedModel{{
				AreaPath:      tfsOptionalString(pi["areaPath"]),
				ChangedFields: tfsOptionalString(pi["changedFields"]),
				WorkItemType:  tfsOptionalString(pi["workItemType"]),
				LinksChanged:  tfsLinksChanged(pi, priorUpdatedLinks),
				Tag:           tfsOptionalString(pi["tag"]),
			}}
		}
	}

	return nil
}

// tfsOptionalString converts an API string value to a types.String:
// empty string → null (preserves plan-time null for unset Optional attributes,
// preventing "Provider produced inconsistent result after apply" drift).
func tfsOptionalString(v string) types.String {
	if v == "" {
		return types.StringNull()
	}
	return types.StringValue(v)
}
