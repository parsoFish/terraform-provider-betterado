// Package tenantpolicy: the client of the TenantPolicy routes of the
// organisation's vssps host, the policies the Microsoft Entra tenant sets for
// every organisation it backs.
//
// What the service answers, read live: Policies/{policyName} GET answers 200
// with the body null for a name that has no value, and PolicyInformation/
// {policyName} GET answers 400 ("Tenant Policy ... does not exsits") for a name
// the service does not know. Setting a policy needs a tenant administrator and
// has not been exercised against a live tenant.
//
// A tenant policy has the shape of an organisation policy, so the types are the
// ones of package organizationpolicy.
package tenantpolicy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/organizationpolicy"
)

const (
	// apiVersion is the version the routes are served under (preview only).
	apiVersion = "7.1-preview.1"

	policiesPath          = "/_apis/TenantPolicy/Policies/"
	policyInformationPath = "/_apis/TenantPolicy/PolicyInformation/"
)

type (
	// Policy is the state of one tenant policy.
	Policy = organizationpolicy.Policy
	// PolicyValue is the value of a tenant policy.
	PolicyValue = organizationpolicy.PolicyValue
	// PolicyInformation describes what a tenant policy controls.
	PolicyInformation = organizationpolicy.PolicyInformation
)

type Client interface {
	// Reads a tenant policy. It answers nil, with no error, for a policy that has no value.
	GetPolicy(context.Context, GetPolicyArgs) (*Policy, error)
	// Reads what a tenant policy controls. A name the service does not know is a 400 error.
	GetPolicyInformation(context.Context, GetPolicyInformationArgs) (*PolicyInformation, error)
	// Sets the tenant's value of a policy.
	UpdatePolicy(context.Context, UpdatePolicyArgs) error
}

type ClientImpl struct {
	Client azuredevops.Client
	// BaseUrl is the vssps base URL the requests go to, without a trailing slash.
	BaseUrl string
}

// NewClient binds a client to the vssps host of the connection's organisation.
func NewClient(connection *azuredevops.Connection) Client {
	client, baseUrl := connection.GetVsspsClient()
	return &ClientImpl{Client: *client, BaseUrl: baseUrl}
}

// Arguments for the GetPolicy function
type GetPolicyArgs struct {
	// (required) The policy name.
	PolicyName *string
}

func (client *ClientImpl) GetPolicy(ctx context.Context, args GetPolicyArgs) (*Policy, error) {
	if args.PolicyName == nil || strings.TrimSpace(*args.PolicyName) == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.PolicyName"}
	}
	raw, err := client.Client.SendJson(ctx, http.MethodGet, client.BaseUrl+policiesPath+url.PathEscape(*args.PolicyName), apiVersion, nil)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var policy Policy
	if err := json.Unmarshal(raw, &policy); err != nil {
		return nil, fmt.Errorf("decoding tenant policy %q: %w", *args.PolicyName, err)
	}
	return &policy, nil
}

// Arguments for the GetPolicyInformation function
type GetPolicyInformationArgs struct {
	// (required) The policy name.
	PolicyName *string
}

func (client *ClientImpl) GetPolicyInformation(ctx context.Context, args GetPolicyInformationArgs) (*PolicyInformation, error) {
	if args.PolicyName == nil || strings.TrimSpace(*args.PolicyName) == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.PolicyName"}
	}
	raw, err := client.Client.SendJson(ctx, http.MethodGet, client.BaseUrl+policyInformationPath+url.PathEscape(*args.PolicyName), apiVersion, nil)
	if err != nil {
		return nil, err
	}
	var information PolicyInformation
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &information); err != nil {
			return nil, fmt.Errorf("decoding the information of tenant policy %q: %w", *args.PolicyName, err)
		}
	}
	return &information, nil
}

// Arguments for the UpdatePolicy function
type UpdatePolicyArgs struct {
	// (required) The policy name.
	PolicyName *string
	// (required) The value to set.
	Value *bool
}

// The body {"policy":{"name":...,"value":...}} is the shape of the organisation
// policy call and has not been confirmed against a live tenant.
func (client *ClientImpl) UpdatePolicy(ctx context.Context, args UpdatePolicyArgs) error {
	if args.PolicyName == nil || strings.TrimSpace(*args.PolicyName) == "" {
		return &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.PolicyName"}
	}
	if args.Value == nil {
		return &azuredevops.ArgumentNilError{ArgumentName: "args.Value"}
	}
	body := map[string]interface{}{"policy": map[string]interface{}{"name": *args.PolicyName, "value": *args.Value}}
	_, err := client.Client.SendJson(ctx, http.MethodPatch, client.BaseUrl+policiesPath+url.PathEscape(*args.PolicyName), apiVersion, body)
	return err
}
