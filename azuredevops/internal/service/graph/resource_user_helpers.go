package graph

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// userConvergeTimeout bounds how long a write waits for the Graph service to
// serve the storage key of a user it has just created, and userConvergeInterval
// is the pause between lookups. They are variables so unit tests do not wait.
var (
	userConvergeTimeout  = 60 * time.Second
	userConvergeInterval = 2 * time.Second
)

// storageKey looks up the storage key of the user. After a write (waitForUser)
// the service may not serve the new user yet, so a 404 is retried until
// userConvergeTimeout; any other error, and a 404 on a plain read, is returned.
// A nil key means the service sent none.
func (r *userResource) storageKey(ctx context.Context, descriptor string, waitForUser bool) (*string, error) {
	o := retry.Options{
		What:     fmt.Sprintf("user %s to be served", descriptor),
		Timeout:  userConvergeTimeout,
		Interval: userConvergeInterval,
	}
	if waitForUser {
		o.Retryable = utils.ResponseWasNotFound
	}
	key, err := retry.UntilValue(ctx, o, func(ctx context.Context) (*string, bool, error) {
		result, err := r.client.GraphClient.GetStorageKey(ctx, graph.GetStorageKeyArgs{
			SubjectDescriptor: converter.String(descriptor),
		})
		if err != nil {
			return nil, false, err
		}
		if result == nil || result.Value == nil {
			return nil, true, nil
		}
		key := result.Value.String()
		return &key, true, nil
	})
	var timeout *retry.TimeoutError
	switch {
	case err == nil:
	case errors.As(err, &timeout) && !timeout.ByContext:
		return nil, fmt.Errorf("user %s was still not served %s after it was created (%w); the user exists, run terraform apply again once the service has settled", descriptor, timeout.Timeout, timeout.LastError)
	case ctx.Err() != nil:
		return nil, fmt.Errorf("the apply was cancelled (%v) while waiting for the service to serve user %s", ctx.Err(), descriptor)
	default:
		return nil, fmt.Errorf("reading the storage key of user %s: %w", descriptor, err)
	}
	return key, nil
}

// userModelFromAPI builds the state of a user from what the service returned.
// A create-mode attribute the configuration (current) already holds keeps the
// configured spelling when the service only differs in case. user_id, member_of
// and update_mapping are not part of the user and are carried over from current.
func userModelFromAPI(user *graph.GraphUser, current userResourceModel) userResourceModel {
	descriptor := types.StringPointerValue(user.Descriptor)
	return userResourceModel{
		ID:            descriptor,
		Descriptor:    descriptor,
		MailAddress:   userKeepCase(current.MailAddress, user.MailAddress),
		PrincipalName: userKeepCase(current.PrincipalName, user.PrincipalName),
		OriginID:      userKeepCase(current.OriginID, user.OriginId),
		Origin:        userKeepCase(current.Origin, user.Origin),
		UserID:        current.UserID,
		MemberOf:      current.MemberOf,
		UpdateMapping: current.UpdateMapping,
		DisplayName:   types.StringPointerValue(user.DisplayName),
		Domain:        types.StringPointerValue(user.Domain),
		SubjectKind:   types.StringPointerValue(user.SubjectKind),
	}
}

// userKeepCase returns the service's value, except that a configured value the
// service spells with different case (a mail address, a GUID, aad and AAD) is
// kept: replacing it would plan a new user over a difference of case.
func userKeepCase(current types.String, api *string) types.String {
	knownCurrent := !current.IsNull() && !current.IsUnknown()
	switch {
	case api == nil && knownCurrent:
		return current
	case api == nil:
		return types.StringNull()
	case knownCurrent && strings.EqualFold(current.ValueString(), *api):
		return current
	default:
		return types.StringValue(*api)
	}
}

// userStorageKeyFromPlan parses the caller-chosen user_id, if any.
func userStorageKeyFromPlan(plan userResourceModel) (*uuid.UUID, diag.Diagnostics) {
	var diags diag.Diagnostics
	raw := knownString(plan.UserID)
	if raw == nil {
		return nil, diags
	}
	key, err := uuid.Parse(*raw)
	if err != nil {
		diags.AddError("Invalid user_id", fmt.Sprintf("Parsing user_id: %+v", err))
		return nil, diags
	}
	return &key, diags
}

// userMemberOfFromPlan returns the group descriptors the user joins on creation.
func userMemberOfFromPlan(ctx context.Context, plan userResourceModel) (*[]string, diag.Diagnostics) {
	var diags diag.Diagnostics
	if plan.MemberOf.IsNull() || plan.MemberOf.IsUnknown() {
		return nil, diags
	}
	var parents []string
	diags.Append(plan.MemberOf.ElementsAs(ctx, &parents, false)...)
	if diags.HasError() || len(parents) == 0 {
		return nil, diags
	}
	return &parents, diags
}

// userReconcileMemberOf makes the user a direct member of exactly the planned
// groups, adding and removing only the difference from state.
func userReconcileMemberOf(ctx context.Context, c *client.AggregatedClient, descriptor string, plan, state types.Set) error {
	planned, err := userDescriptorsOf(ctx, plan, "planned")
	if err != nil {
		return err
	}
	prior, err := userDescriptorsOf(ctx, state, "prior")
	if err != nil {
		return err
	}
	plannedSet, priorSet := toStringSet(planned), toStringSet(prior)

	var toAdd, toRemove []graph.GraphMembership
	for _, parent := range planned {
		if !priorSet[parent] {
			toAdd = append(toAdd, parentMembership(parent, descriptor))
		}
	}
	for _, parent := range prior {
		if !plannedSet[parent] {
			toRemove = append(toRemove, parentMembership(parent, descriptor))
		}
	}
	return applyMembershipUpdate(ctx, c, &toAdd, &toRemove)
}

func userDescriptorsOf(ctx context.Context, set types.Set, what string) ([]string, error) {
	if set.IsNull() || set.IsUnknown() {
		return nil, nil
	}
	var out []string
	if diags := set.ElementsAs(ctx, &out, false); diags.HasError() {
		return nil, fmt.Errorf("reading %s member_of: %s", what, diags.Errors()[0].Detail())
	}
	return out, nil
}
