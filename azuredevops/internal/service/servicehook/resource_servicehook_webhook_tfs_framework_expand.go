package servicehook

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// ── Expand / Flatten ──────────────────────────────────────────────────────────

// setBoolInput writes an Optional boolean filter as "true" / "false", and
// nothing when it is not configured.
func setBoolInput(inputs map[string]string, key string, v types.Bool) {
	if v.IsNull() || v.IsUnknown() {
		return
	}
	inputs[key] = strconv.FormatBool(v.ValueBool())
}

func (r *servicehookWebhookTfsResource) expandModel(ctx context.Context, model servicehookWebhookTfsModel) (*servicehooks.Subscription, error) {
	publisherInputs := map[string]string{
		"projectId": model.ProjectID.ValueString(),
	}

	if v := model.TeamID.ValueString(); v != "" {
		publisherInputs["teamId"] = v
	}
	if v := model.SubscriberID.ValueString(); v != "" {
		publisherInputs["subscriberId"] = v
	}

	var eventType string

	// Determine the active event type and populate publisherInputs.
	switch {
	case len(model.BuildCompleted) > 0:
		ev := model.BuildCompleted[0]
		eventType = "build.complete"
		if v := ev.DefinitionName.ValueString(); v != "" {
			publisherInputs["definitionName"] = v
		}
		if v := ev.BuildStatus.ValueString(); v != "" {
			publisherInputs["buildStatus"] = v
		}

	case len(model.GitPullRequestCommented) > 0:
		ev := model.GitPullRequestCommented[0]
		eventType = "ms.vss-code.git-pullrequest-comment-event"
		if v := ev.RepositoryID.ValueString(); v != "" {
			publisherInputs["repository"] = v
		}
		if v := ev.Branch.ValueString(); v != "" {
			publisherInputs["branch"] = v
		}

	case len(model.GitPullRequestCreated) > 0:
		ev := model.GitPullRequestCreated[0]
		eventType = "git.pullrequest.created"
		if v := ev.RepositoryID.ValueString(); v != "" {
			publisherInputs["repository"] = v
		}
		if v := ev.Branch.ValueString(); v != "" {
			publisherInputs["branch"] = v
		}
		if v := ev.PullRequestCreatedBy.ValueString(); v != "" {
			publisherInputs["pullrequestCreatedBy"] = v
		}
		if v := ev.PullRequestReviewersContains.ValueString(); v != "" {
			publisherInputs["pullrequestReviewersContains"] = v
		}

	case len(model.GitPullRequestMergeAttempted) > 0:
		ev := model.GitPullRequestMergeAttempted[0]
		eventType = "git.pullrequest.merged"
		if v := ev.RepositoryID.ValueString(); v != "" {
			publisherInputs["repository"] = v
		}
		if v := ev.Branch.ValueString(); v != "" {
			publisherInputs["branch"] = v
		}
		if v := ev.PullRequestCreatedBy.ValueString(); v != "" {
			publisherInputs["pullrequestCreatedBy"] = v
		}
		if v := ev.PullRequestReviewersContains.ValueString(); v != "" {
			publisherInputs["pullrequestReviewersContains"] = v
		}
		if v := ev.MergeResult.ValueString(); v != "" {
			publisherInputs["mergeResult"] = v
		}

	case len(model.GitPullRequestUpdated) > 0:
		ev := model.GitPullRequestUpdated[0]
		eventType = "git.pullrequest.updated"
		if v := ev.NotificationType.ValueString(); v != "" {
			publisherInputs["notificationType"] = v
		}
		if v := ev.RepositoryID.ValueString(); v != "" {
			publisherInputs["repository"] = v
		}
		if v := ev.Branch.ValueString(); v != "" {
			publisherInputs["branch"] = v
		}
		if v := ev.PullRequestCreatedBy.ValueString(); v != "" {
			publisherInputs["pullrequestCreatedBy"] = v
		}
		if v := ev.PullRequestReviewersContains.ValueString(); v != "" {
			publisherInputs["pullrequestReviewersContains"] = v
		}

	case len(model.GitPush) > 0:
		ev := model.GitPush[0]
		eventType = "git.push"
		if v := ev.Branch.ValueString(); v != "" {
			publisherInputs["branch"] = v
		}
		if v := ev.PushedBy.ValueString(); v != "" {
			publisherInputs["pushedBy"] = v
		}
		if v := ev.RepositoryID.ValueString(); v != "" {
			publisherInputs["repository"] = v
		}

	case len(model.RepositoryCreated) > 0:
		// The event declares no inputs: the project filter is the top-level
		// project_id, already in publisherInputs.
		eventType = "git.repo.created"

	case len(model.RepositoryDeleted) > 0:
		ev := model.RepositoryDeleted[0]
		eventType = "git.repo.deleted"
		if v := ev.RepositoryID.ValueString(); v != "" {
			publisherInputs["repository"] = v
		}

	case len(model.RepositoryForked) > 0:
		ev := model.RepositoryForked[0]
		eventType = "git.repo.forked"
		if v := ev.RepositoryID.ValueString(); v != "" {
			publisherInputs["repository"] = v
		}

	case len(model.RepositoryRenamed) > 0:
		ev := model.RepositoryRenamed[0]
		eventType = "git.repo.renamed"
		if v := ev.RepositoryID.ValueString(); v != "" {
			publisherInputs["repository"] = v
		}

	case len(model.RepositoryStatusChanged) > 0:
		ev := model.RepositoryStatusChanged[0]
		eventType = "git.repo.statuschanged"
		if v := ev.RepositoryID.ValueString(); v != "" {
			publisherInputs["repository"] = v
		}

	case len(model.ServiceConnectionCreated) > 0:
		// No inputs declared by the event: see RepositoryCreated.
		eventType = "ms.vss-endpoint.endpoint-created"

	case len(model.ServiceConnectionUpdated) > 0:
		// No inputs declared by the event: see RepositoryCreated.
		eventType = "ms.vss-endpoint.endpoint-updated"

	case len(model.TfvcCheckin) > 0:
		ev := model.TfvcCheckin[0]
		eventType = "tfvc.checkin"
		if v := ev.Path.ValueString(); v != "" {
			publisherInputs["path"] = v
		}

	case len(model.WorkItemCommented) > 0:
		ev := model.WorkItemCommented[0]
		eventType = "workitem.commented"
		if v := ev.WorkItemType.ValueString(); v != "" {
			publisherInputs["workItemType"] = v
		}
		if v := ev.AreaPath.ValueString(); v != "" {
			publisherInputs["areaPath"] = v
		}
		if v := ev.Tag.ValueString(); v != "" {
			publisherInputs["tag"] = v
		}
		if v := ev.CommentPattern.ValueString(); v != "" {
			publisherInputs["commentPattern"] = v
		}

	case len(model.WorkItemCreated) > 0:
		ev := model.WorkItemCreated[0]
		eventType = "workitem.created"
		if v := ev.WorkItemType.ValueString(); v != "" {
			publisherInputs["workItemType"] = v
		}
		if v := ev.AreaPath.ValueString(); v != "" {
			publisherInputs["areaPath"] = v
		}
		if v := ev.Tag.ValueString(); v != "" {
			publisherInputs["tag"] = v
		}
		setBoolInput(publisherInputs, "linksChanged", ev.LinksChanged)

	case len(model.WorkItemDeleted) > 0:
		ev := model.WorkItemDeleted[0]
		eventType = "workitem.deleted"
		if v := ev.WorkItemType.ValueString(); v != "" {
			publisherInputs["workItemType"] = v
		}
		if v := ev.AreaPath.ValueString(); v != "" {
			publisherInputs["areaPath"] = v
		}
		if v := ev.Tag.ValueString(); v != "" {
			publisherInputs["tag"] = v
		}

	case len(model.WorkItemRestored) > 0:
		ev := model.WorkItemRestored[0]
		eventType = "workitem.restored"
		if v := ev.WorkItemType.ValueString(); v != "" {
			publisherInputs["workItemType"] = v
		}
		if v := ev.AreaPath.ValueString(); v != "" {
			publisherInputs["areaPath"] = v
		}
		if v := ev.Tag.ValueString(); v != "" {
			publisherInputs["tag"] = v
		}

	case len(model.WorkItemUpdated) > 0:
		ev := model.WorkItemUpdated[0]
		eventType = "workitem.updated"
		if v := ev.WorkItemType.ValueString(); v != "" {
			publisherInputs["workItemType"] = v
		}
		if v := ev.AreaPath.ValueString(); v != "" {
			publisherInputs["areaPath"] = v
		}
		if v := ev.Tag.ValueString(); v != "" {
			publisherInputs["tag"] = v
		}
		if v := ev.ChangedFields.ValueString(); v != "" {
			publisherInputs["changedFields"] = v
		}
		setBoolInput(publisherInputs, "linksChanged", ev.LinksChanged)
	}

	consumerInputs := map[string]string{
		"url":                    model.URL.ValueString(),
		"acceptUntrustedCerts":   strconv.FormatBool(model.AcceptUntrustedCerts.ValueBool()),
		"resourceDetailsToSend":  model.ResourceDetailsToSend.ValueString(),
		"messagesToSend":         model.MessagesToSend.ValueString(),
		"detailedMessagesToSend": model.DetailedMessagesToSend.ValueString(),
	}

	if v := model.BusinessJustification.ValueString(); v != "" {
		consumerInputs["businessJustification"] = v
	}
	if v := model.BasicAuthUsername.ValueString(); v != "" {
		consumerInputs["basicAuthUsername"] = v
	}
	if v := model.BasicAuthPassword.ValueString(); v != "" {
		consumerInputs["basicAuthPassword"] = v
	}

	// Encode http_headers as newline-delimited key:value pairs.
	if !model.HttpHeaders.IsNull() && !model.HttpHeaders.IsUnknown() {
		headersMap := make(map[string]string)
		if diags := model.HttpHeaders.ElementsAs(ctx, &headersMap, false); diags.HasError() {
			return nil, fmt.Errorf("reading http_headers: %s", diags)
		}
		if len(headersMap) > 0 {
			keys := make([]string, 0, len(headersMap))
			for k := range headersMap {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			var sb strings.Builder
			for i, k := range keys {
				if i > 0 {
					sb.WriteString("\n")
				}
				sb.WriteString(k)
				sb.WriteString(":")
				sb.WriteString(headersMap[k])
			}
			consumerInputs["httpHeaders"] = sb.String()
		}
	}

	var status *servicehooks.SubscriptionStatus
	if v := model.Status.ValueString(); v != "" {
		s := servicehooks.SubscriptionStatus(v)
		status = &s
	}

	return &servicehooks.Subscription{
		Status:           status,
		ConsumerActionId: converter.String("httpRequest"),
		ConsumerId:       converter.String("webHooks"),
		ConsumerInputs:   &consumerInputs,
		EventType:        &eventType,
		PublisherId:      converter.String("tfs"),
		PublisherInputs:  &publisherInputs,
		ResourceVersion:  converter.String(model.ResourceVersion.ValueString()),
	}, nil
}
