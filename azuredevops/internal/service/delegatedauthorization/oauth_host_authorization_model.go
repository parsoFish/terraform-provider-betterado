package delegatedauthorization

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthhostauthorization"
)

// oauthHostAuthorizationUUIDPattern matches the text form of a UUID.
var oauthHostAuthorizationUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Bounds on waiting for the host authorization list to show an authorization
// the service has just granted. Variables so a test can shorten them.
var (
	oauthHostAuthorizationPollInterval = 2 * time.Second
	oauthHostAuthorizationPollTimeout  = 60 * time.Second
)

// oauthHostAuthorizationModel is the state of the resource and the shape of
// the data source.
type oauthHostAuthorizationModel struct {
	ID             types.String `tfsdk:"id"`
	RegistrationID types.String `tfsdk:"registration_id"`
	HostID         types.String `tfsdk:"host_id"`
	IsValid        types.Bool   `tfsdk:"is_valid"`
}

// oauthHostAuthorizationFromAPI builds the model of a host authorization. The
// registration id the service omits is kept from the fallback.
func oauthHostAuthorizationFromAPI(item delegatedauthorization.HostAuthorization, fallbackRegistrationID types.String) (oauthHostAuthorizationModel, error) {
	if item.Id == nil {
		return oauthHostAuthorizationModel{}, errors.New("the host authorization carries no id")
	}
	model := oauthHostAuthorizationModel{
		ID:             types.StringValue(item.Id.String()),
		RegistrationID: fallbackRegistrationID,
		HostID:         types.StringNull(),
		IsValid:        types.BoolNull(),
	}
	if item.RegistrationId != nil {
		model.RegistrationID = types.StringValue(item.RegistrationId.String())
	}
	if item.HostId != nil {
		model.HostID = types.StringValue(item.HostId.String())
	}
	if item.IsValid != nil {
		model.IsValid = types.BoolValue(*item.IsValid)
	}
	return model, nil
}

// oauthHostAuthorizationFind lists the host authorizations of the organisation
// and returns the one the match accepts; nil when there is none.
func oauthHostAuthorizationFind(ctx context.Context, c oauthhostauthorization.Client, match func(delegatedauthorization.HostAuthorization) bool) (*delegatedauthorization.HostAuthorization, error) {
	hostID, err := c.HostID(ctx)
	if err != nil {
		return nil, err
	}
	items, err := c.ListHostAuthorizations(ctx, hostID)
	if err != nil {
		return nil, fmt.Errorf("listing the host authorizations: %w", err)
	}
	for i := range items {
		if match(items[i]) {
			return &items[i], nil
		}
	}
	return nil, nil
}

// oauthHostAuthorizationByID matches a host authorization by its id.
func oauthHostAuthorizationByID(id uuid.UUID) func(delegatedauthorization.HostAuthorization) bool {
	return func(item delegatedauthorization.HostAuthorization) bool {
		return item.Id != nil && *item.Id == id
	}
}

// oauthHostAuthorizationByRegistration matches a host authorization by the
// registration it authorizes.
func oauthHostAuthorizationByRegistration(id uuid.UUID) func(delegatedauthorization.HostAuthorization) bool {
	return func(item delegatedauthorization.HostAuthorization) bool {
		return item.RegistrationId != nil && *item.RegistrationId == id
	}
}

// oauthHostAuthorizationAwait polls the list until it shows the authorization,
// because a read taken straight after the grant can still miss it.
func oauthHostAuthorizationAwait(ctx context.Context, c oauthhostauthorization.Client, id uuid.UUID) (*delegatedauthorization.HostAuthorization, error) {
	ctx, cancel := context.WithTimeout(ctx, oauthHostAuthorizationPollTimeout)
	defer cancel()
	for {
		item, err := oauthHostAuthorizationFind(ctx, c, oauthHostAuthorizationByID(id))
		if err != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("timed out after %s waiting for host authorization %s to be listed", oauthHostAuthorizationPollTimeout, id)
			}
			return nil, err
		}
		if item != nil {
			return item, nil
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("timed out after %s waiting for host authorization %s to be listed", oauthHostAuthorizationPollTimeout, id)
		case <-time.After(oauthHostAuthorizationPollInterval):
		}
	}
}

// oauthHostAuthorizationDecisionError reports why the service refused to
// authorize the organisation, or nil when it granted the authorization.
func oauthHostAuthorizationDecisionError(decision *delegatedauthorization.HostAuthorizationDecision) error {
	if decision == nil {
		return errors.New("the service returned no authorization decision")
	}
	refusal := ""
	if decision.HostAuthorizationError != nil {
		refusal = string(*decision.HostAuthorizationError)
	}
	flagged := decision.HasError != nil && *decision.HasError
	if flagged || (refusal != "" && refusal != string(delegatedauthorization.HostAuthorizationErrorValues.None)) {
		if refusal == "" {
			refusal = "unknown"
		}
		return fmt.Errorf("the service refused the authorization: %s", refusal)
	}
	if decision.HostAuthorizationId == nil {
		return errors.New("the service granted no host authorization id")
	}
	return nil
}
