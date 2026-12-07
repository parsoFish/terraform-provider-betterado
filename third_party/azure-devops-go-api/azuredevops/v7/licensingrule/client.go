// --------------------------------------------------------------------------------------------
// Copyright (c) Microsoft Corporation. All rights reserved.
// Licensed under the MIT License.
// --------------------------------------------------------------------------------------------
// Hand-written to match the generated clients: the upstream Go SDK ships the LicensingRule
// models but no client. Routes are those of the live service (LicensingRule area).
// --------------------------------------------------------------------------------------------

package licensingrule

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

var ResourceAreaId, _ = uuid.Parse("4f9a6c65-a750-4de3-96d3-e4bccf3a39b0")

const licensingRuleApiVersion = "7.1-preview.1"

// Client reads the licensing rules of groups: the license and extensions the members of a group
// are given. The rules are written through the group entitlement (memberentitlementmanagement).
type Client interface {
	// [Preview API] Get the licensing rule of one group.
	GetGroupLicensingRule(context.Context, GetGroupLicensingRuleArgs) (*GroupLicensingRule, error)
	// [Preview API] Get the licensing rules of several groups in one call.
	LookupGroupLicensingRules(context.Context, LookupGroupLicensingRulesArgs) (*[]GroupLicensingRule, error)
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

// [Preview API] Get the licensing rule of one group.
func (client *ClientImpl) GetGroupLicensingRule(ctx context.Context, args GetGroupLicensingRuleArgs) (*GroupLicensingRule, error) {
	routeValues := make(map[string]string)
	if args.SubjectDescriptor == nil || *args.SubjectDescriptor == "" {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.SubjectDescriptor"}
	}
	routeValues["subjectDescriptor"] = *args.SubjectDescriptor

	locationId, _ := uuid.Parse("1dae9af4-c85d-411b-b0c1-a46afaea1986")
	resp, err := client.Client.Send(ctx, http.MethodGet, locationId, licensingRuleApiVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue GroupLicensingRule
	err = client.Client.UnmarshalBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the GetGroupLicensingRule function
type GetGroupLicensingRuleArgs struct {
	// (required) Descriptor of the group.
	SubjectDescriptor *string
}

// [Preview API] Get the licensing rules of several groups in one call. The request is a POST that
// only reads.
func (client *ClientImpl) LookupGroupLicensingRules(ctx context.Context, args LookupGroupLicensingRulesArgs) (*[]GroupLicensingRule, error) {
	if args.Lookup == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Lookup"}
	}
	body, marshalErr := json.Marshal(*args.Lookup)
	if marshalErr != nil {
		return nil, marshalErr
	}
	locationId, _ := uuid.Parse("6282b958-792b-4f26-b5c8-6d035e02289f")
	resp, err := client.Client.Send(ctx, http.MethodPost, locationId, licensingRuleApiVersion, nil, nil, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}

	var responseValue []GroupLicensingRule
	err = client.Client.UnmarshalCollectionBody(resp, &responseValue)
	return &responseValue, err
}

// Arguments for the LookupGroupLicensingRules function
type LookupGroupLicensingRulesArgs struct {
	// (required) The descriptors of the groups to look up.
	Lookup *GraphSubjectLookup
}
