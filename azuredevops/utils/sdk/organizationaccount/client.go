package organizationaccount

import (
	"context"
	"fmt"
	"net/http"
	"regexp"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
)

// This API is not publicly released. The client is generated from the live
// route Organization/Organizations (only the "Me" alias is addressable on
// Azure DevOps Services):
// https://<orgName>.vssps.visualstudio.com/_apis/Organization/Organizations/Me

const (
	organizationMeURL        = "https://%s.vssps.visualstudio.com/_apis/Organization/Organizations/Me"
	organizationMeAPIVersion = "7.1-preview.1"
)

// organizationNamePattern is the shape of an Azure DevOps organization name. It
// is checked before the name is placed in a host name.
var organizationNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)

// Client reads the account-level organization.
type Client interface {
	GetOrganizationMe(ctx context.Context, organizationName string) (*Organization, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient returns a Client that sends requests over the connection.
func NewClient(_ context.Context, connection *azuredevops.Connection) Client {
	client := connection.GetClientByUrl(connection.BaseUrl)
	return &ClientImpl{
		Client: *client,
	}
}

// GetOrganizationMe returns the account-level organization record the credentials belong to.
func (c ClientImpl) GetOrganizationMe(ctx context.Context, organizationName string) (*Organization, error) {
	if !organizationNamePattern.MatchString(organizationName) {
		return nil, fmt.Errorf("invalid organization name %q", organizationName)
	}
	fullURL := fmt.Sprintf(organizationMeURL, organizationName)
	return c.getOrganization(ctx, fullURL)
}

func (c ClientImpl) getOrganization(ctx context.Context, fullURL string) (*Organization, error) {
	req, err := c.Client.CreateRequestMessage(ctx, http.MethodGet, fullURL, organizationMeAPIVersion, nil, "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Client.SendRequest(req)
	if err != nil {
		return nil, err
	}
	var responseValue Organization
	if err := c.Client.UnmarshalBody(resp, &responseValue); err != nil {
		return nil, err
	}
	return &responseValue, nil
}
