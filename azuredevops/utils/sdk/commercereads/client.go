// Package commercereads holds the read-only Commerce routes the vendored
// azure-devops-go-api commerce package has models for but no client: the
// commerce package, the meter routes and the offer subscription route. It lives
// outside "internal" because azdosdkmocks depends on it.
package commercereads

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/commerce"
)

// ResourceAreaId is the Commerce resource area.
var ResourceAreaId, _ = uuid.Parse("365d9dcd-4492-4ae3-b5ba-ad0ff4ab74b3") //nolint:errcheck

const (
	offerSubscriptionLocationID = "e8950ce5-80bc-421f-b093-033c18fd3d79"
	commercePackageLocationID   = "e8135f49-a1dc-4135-80f4-120bbfc2acf0"
	metersLocationID            = "afb09d56-7740-4eb0-867f-792021fab7c9"

	apiVersion = "7.1-preview.1"
	// The meters list answers HTTP 500 under 7.1-preview.1 and works under
	// 7.1-preview.2 (see the SDK fork's commerce client). The named meter and
	// the other routes were verified live under preview.1 and stay on it.
	metersListAPIVersion = "7.1-preview.2"
)

// MeterUsage is what the named meter route answers: the quantities and state of
// one resource, keyed by its name.
type MeterUsage struct {
	Name                       *string           `json:"name,omitempty"`
	CommittedQuantity          *int              `json:"committedQuantity,omitempty"`
	IncludedQuantity           *int              `json:"includedQuantity,omitempty"`
	MaximumQuantity            *int              `json:"maximumQuantity,omitempty"`
	IsUseable                  *bool             `json:"isUseable,omitempty"`
	IsPaidBillingEnabled       *bool             `json:"isPaidBillingEnabled,omitempty"`
	DisabledReason             *string           `json:"disabledReason,omitempty"`
	DisabledResourceActionLink *string           `json:"disabledResourceActionLink,omitempty"`
	ResetDate                  *azuredevops.Time `json:"resetDate,omitempty"`
}

// Client is the set of read-only routes served by this package.
type Client interface {
	// GetCommercePackage returns the offer meter catalogue and the account's offer subscriptions.
	GetCommercePackage(context.Context) (*commerce.ICommercePackage, error)
	// GetMeter returns the usage of one resource by name.
	GetMeter(context.Context, GetMeterArgs) (*MeterUsage, error)
	// ListMeters lists the meters route (requested under 7.1-preview.2, the version that answers).
	ListMeters(context.Context) (*[]commerce.OfferMeter, error)
	// GetOfferSubscription returns the offer subscription of one resource by name.
	GetOfferSubscription(context.Context, GetOfferSubscriptionArgs) (*commerce.OfferSubscription, error)
}

// ClientImpl talks to the Commerce service.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient resolves the Commerce host and returns a Client.
func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	client, err := connection.GetClientByResourceAreaId(ctx, ResourceAreaId)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{Client: *client}, nil
}

// GetMeterArgs are the arguments of GetMeter.
type GetMeterArgs struct {
	// (required) Name of the resource, for example Build.
	ResourceName *string
}

// GetOfferSubscriptionArgs are the arguments of GetOfferSubscription.
type GetOfferSubscriptionArgs struct {
	// (required) Name of the resource, for example Build.
	ResourceName *string
}

func (client *ClientImpl) send(ctx context.Context, location, version string, routeValues map[string]string) (*http.Response, error) {
	locationID, err := uuid.Parse(location)
	if err != nil {
		return nil, err
	}
	return client.Client.Send(ctx, http.MethodGet, locationID, version, routeValues, nil, nil, "", "application/json", nil)
}

func resourceNameRoute(name *string, argName string) (map[string]string, error) {
	if name == nil || *name == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: argName}
	}
	return map[string]string{"resourceName": *name}, nil
}

func (client *ClientImpl) GetCommercePackage(ctx context.Context) (*commerce.ICommercePackage, error) {
	resp, err := client.send(ctx, commercePackageLocationID, apiVersion, nil)
	if err != nil {
		return nil, err
	}
	var out commerce.ICommercePackage
	err = client.Client.UnmarshalBody(resp, &out)
	return &out, err
}

func (client *ClientImpl) GetMeter(ctx context.Context, args GetMeterArgs) (*MeterUsage, error) {
	routeValues, err := resourceNameRoute(args.ResourceName, "args.ResourceName")
	if err != nil {
		return nil, err
	}
	resp, err := client.send(ctx, metersLocationID, apiVersion, routeValues)
	if err != nil {
		return nil, err
	}
	var out MeterUsage
	err = client.Client.UnmarshalBody(resp, &out)
	return &out, err
}

func (client *ClientImpl) ListMeters(ctx context.Context) (*[]commerce.OfferMeter, error) {
	resp, err := client.send(ctx, metersLocationID, metersListAPIVersion, nil)
	if err != nil {
		return nil, err
	}
	var out []commerce.OfferMeter
	err = client.Client.UnmarshalCollectionBody(resp, &out)
	return &out, err
}

func (client *ClientImpl) GetOfferSubscription(ctx context.Context, args GetOfferSubscriptionArgs) (*commerce.OfferSubscription, error) {
	routeValues, err := resourceNameRoute(args.ResourceName, "args.ResourceName")
	if err != nil {
		return nil, err
	}
	resp, err := client.send(ctx, offerSubscriptionLocationID, apiVersion, routeValues)
	if err != nil {
		return nil, err
	}
	var out commerce.OfferSubscription
	err = client.Client.UnmarshalBody(resp, &out)
	return &out, err
}
