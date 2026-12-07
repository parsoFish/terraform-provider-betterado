// --------------------------------------------------------------------------------------------
// Copyright (c) Microsoft Corporation. All rights reserved.
// Licensed under the MIT License.
// --------------------------------------------------------------------------------------------
// Hand-written to match the generated clients: the upstream Go SDK ships the Commerce models
// but no client. Routes are those of the live service (Commerce area, served by vssps).
// Only the read routes are covered: purchases, usage events and the host helpers change billing.
// --------------------------------------------------------------------------------------------

package commerce

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

var ResourceAreaId, _ = uuid.Parse("365d9dcd-4492-4ae3-b5ba-ad0ff4ab74b3")

const (
	commercePackageApiVersion = "7.1-preview.1"
	// The meters list answers 500 under 7.1-preview.1; both meter routes work under preview.2.
	commerceMetersApiVersion = "7.1-preview.2"
)

// Client reads the commerce state of the organisation: the package of offer meters, the usage of
// each meter and an offer subscription. Every method is a read.
type Client interface {
	// [Preview API] Get the commerce package: the offer meters, the subscriptions bought for them and the configuration.
	GetCommercePackage(context.Context, GetCommercePackageArgs) (*ICommercePackage, error)
	// [Preview API] Get the usage of every meter of the organisation.
	GetMeters(context.Context, GetMetersArgs) (*[]ISubscriptionResource, error)
	// [Preview API] Get the usage of one meter.
	GetMeter(context.Context, GetMeterArgs) (*ISubscriptionResource, error)
	// [Preview API] Get the subscription of one offer. The service currently answers
	// 400 "Deprecated SPS API" for it in Azure DevOps Services.
	GetOfferSubscription(context.Context, GetOfferSubscriptionArgs) (*IOfferSubscription, error)
}

type ClientImpl struct {
	Client azuredevops.Client
}

func NewClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	client, err := connection.GetClientByResourceAreaId(ctx, ResourceAreaId)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{
		Client: *client,
	}, nil
}

// [Preview API] Get the commerce package: the offer meters, the subscriptions bought for them and the configuration.
func (client *ClientImpl) GetCommercePackage(ctx context.Context, args GetCommercePackageArgs) (*ICommercePackage, error) {
	locationId, _ := uuid.Parse("e8135f49-a1dc-4135-80f4-120bbfc2acf0")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, commercePackageApiVersion, nil, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue ICommercePackage
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the GetCommercePackage function
type GetCommercePackageArgs struct {
}

// [Preview API] Get the usage of every meter of the organisation.
func (client *ClientImpl) GetMeters(ctx context.Context, args GetMetersArgs) (*[]ISubscriptionResource, error) {
	locationId, _ := uuid.Parse("afb09d56-7740-4eb0-867f-792021fab7c9")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, commerceMetersApiVersion, nil, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue []ISubscriptionResource
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the GetMeters function
type GetMetersArgs struct {
}

// [Preview API] Get the usage of one meter.
func (client *ClientImpl) GetMeter(ctx context.Context, args GetMeterArgs) (*ISubscriptionResource, error) {
	routeValues := make(map[string]string)
	if args.ResourceName == nil || *args.ResourceName == "" {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ResourceName"}
	}
	routeValues["resourceName"] = string(*args.ResourceName)

	locationId, _ := uuid.Parse("afb09d56-7740-4eb0-867f-792021fab7c9")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, commerceMetersApiVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue ISubscriptionResource
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the GetMeter function
type GetMeterArgs struct {
	// (required) Name of the meter, for example "build".
	ResourceName *ResourceName
}

// [Preview API] Get the subscription of one offer.
func (client *ClientImpl) GetOfferSubscription(ctx context.Context, args GetOfferSubscriptionArgs) (*IOfferSubscription, error) {
	routeValues := make(map[string]string)
	if args.ResourceName == nil || *args.ResourceName == "" {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.ResourceName"}
	}
	routeValues["resourceName"] = string(*args.ResourceName)

	locationId, _ := uuid.Parse("e8950ce5-80bc-421f-b093-033c18fd3d79")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, commercePackageApiVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue IOfferSubscription
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the GetOfferSubscription function
type GetOfferSubscriptionArgs struct {
	// (required) Name of the offer meter.
	ResourceName *ResourceName
}
