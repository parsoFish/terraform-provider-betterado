// Package organizationpolicy: the client of the OrganizationPolicy routes, the
// organisation's policies (third-party OAuth access, SSH access, public
// projects, ...). The area is served on every host of the organisation; the
// requests go to the organisation's own base URL by explicit URL.
//
// What the service answers, read live:
//
//   - Policies/{policyName} GET answers 200 only when the query carries
//     defaultValue; without it the answer is 405 with "Allow: PATCH". For a name
//     the service does not know it answers the default, flagged with
//     isValueUndefined.
//   - PolicyInformation/{policyName} GET answers 200 for any name; description
//     and moreInfoLink are absent for a name the service does not know.
//   - PoliciesBatch answers 404 ("No HTTP resource was found") to GET whatever
//     the query, so it has no method here.
//
// The client only reads: every policy governs how people or tokens get in, so
// no write route is wrapped.
package organizationpolicy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

const (
	// apiVersion is the version the routes are served under (preview only).
	apiVersion = "7.1-preview.1"

	policiesPath          = "/_apis/OrganizationPolicy/Policies/"
	policyInformationPath = "/_apis/OrganizationPolicy/PolicyInformation/"
)

// PolicyValue is the value of a policy. The service sends it as a string
// ("True", "false") and takes it as a boolean; it is kept as the text it was
// sent as and written as a boolean when it is one.
type PolicyValue string

// UnmarshalJSON accepts a string, a boolean or a number, and null.
func (v *PolicyValue) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	if text == "null" {
		*v = ""
		return nil
	}
	var asString string
	if err := json.Unmarshal(data, &asString); err == nil {
		*v = PolicyValue(asString)
		return nil
	}
	var asBool bool
	if err := json.Unmarshal(data, &asBool); err == nil {
		*v = PolicyValue(strconv.FormatBool(asBool))
		return nil
	}
	var asNumber json.Number
	if err := json.Unmarshal(data, &asNumber); err == nil {
		*v = PolicyValue(asNumber.String())
		return nil
	}
	return fmt.Errorf("a policy value is a string, a boolean or a number, got %s", text)
}

// MarshalJSON writes "true" and "false" (any case) as booleans, anything else as a string.
func (v PolicyValue) MarshalJSON() ([]byte, error) {
	if value, ok := v.Bool(); ok {
		return json.Marshal(value)
	}
	return json.Marshal(string(v))
}

// Bool reports the value as a boolean; ok is false when it is not one.
func (v PolicyValue) Bool() (value bool, ok bool) {
	switch {
	case strings.EqualFold(string(v), "true"):
		return true, true
	case strings.EqualFold(string(v), "false"):
		return false, true
	}
	return false, false
}

// Policy is the state of one policy of the organisation.
type Policy struct {
	Name *string `json:"name,omitempty"`
	// The value set for the organisation.
	Value *PolicyValue `json:"value,omitempty"`
	// The value the service enforces after the policy of the parent scope is applied.
	EffectiveValue *PolicyValue `json:"effectiveValue,omitempty"`
	// True while the organisation has set no value of its own and follows the default.
	IsValueUndefined *bool `json:"isValueUndefined,omitempty"`
	// The policy as the parent scope sets it.
	ParentPolicy *Policy `json:"parentPolicy,omitempty"`
}

// PolicyInformation describes what a policy controls.
type PolicyInformation struct {
	Name         *string `json:"name,omitempty"`
	Description  *string `json:"description,omitempty"`
	MoreInfoLink *string `json:"moreInfoLink,omitempty"`
}

type Client interface {
	// Reads a policy. A name the service does not know answers the default value.
	GetPolicy(context.Context, GetPolicyArgs) (*Policy, error)
	// Reads what a policy controls.
	GetPolicyInformation(context.Context, GetPolicyInformationArgs) (*PolicyInformation, error)
	// Sets the organisation's value of a policy.
}

type ClientImpl struct {
	Client azuredevops.Client
	// BaseUrl is the organisation URL the requests go to, without a trailing slash.
	BaseUrl string
}

// NewClient binds a client to the organisation of the connection.
func NewClient(connection *azuredevops.Connection) Client {
	return &ClientImpl{Client: *connection.GetClientByUrl(connection.BaseUrl), BaseUrl: strings.TrimRight(connection.BaseUrl, "/")}
}

// Arguments for the GetPolicy function
type GetPolicyArgs struct {
	// (required) The policy name, for example Policy.DisallowOAuthAuthentication.
	PolicyName *string
	// (optional) The value the service answers for a policy with none of its own. Defaults to false.
	DefaultValue *bool
}

func (client *ClientImpl) GetPolicy(ctx context.Context, args GetPolicyArgs) (*Policy, error) {
	if args.PolicyName == nil || strings.TrimSpace(*args.PolicyName) == "" {
		return nil, &azuredevops.ArgumentNilOrEmptyError{ArgumentName: "args.PolicyName"}
	}
	defaultValue := false
	if args.DefaultValue != nil {
		defaultValue = *args.DefaultValue
	}
	target := client.BaseUrl + policiesPath + url.PathEscape(*args.PolicyName) + "?" + url.Values{"defaultValue": {strconv.FormatBool(defaultValue)}}.Encode()
	raw, err := client.Client.SendJson(ctx, http.MethodGet, target, apiVersion, nil)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, fmt.Errorf("the service answered with no policy %q", *args.PolicyName)
	}
	var policy Policy
	if err := json.Unmarshal(raw, &policy); err != nil {
		return nil, fmt.Errorf("decoding policy %q: %w", *args.PolicyName, err)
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
			return nil, fmt.Errorf("decoding the information of policy %q: %w", *args.PolicyName, err)
		}
	}
	return &information, nil
}
