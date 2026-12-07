package accounts

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/accounts"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/profile"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/organization"
)

// accountsOrganizationAccountType is the type of the account built from the
// organisation record: Collections/Me and connection data describe an
// Azure DevOps Services organisation, never a personal account.
const accountsOrganizationAccountType = "organization"

// Sources of the single account built from the organisation record.
const (
	accountsSourceCollection     = "the organization record (Organization/Collections/Me)"
	accountsSourceConnectionData = "the organization's connection data"
)

// accountsSources are the provider clients the accounts lookup reads through.
// Every call goes through the provider connection (credentials, user agent and
// transport policy); none opens its own HTTP client.
type accountsSources struct {
	organizationURL string
	global          accounts.Client
	globalProfile   profile.Client
	hosts           client.VSSPSHostClientFactory
	organization    organization.Client
	location        location.Client
}

// accountsSourcesFrom wires the sources from the aggregated provider client.
func accountsSourcesFrom(c *client.AggregatedClient) accountsSources {
	return accountsSources{
		organizationURL: c.OrganizationURL,
		global:          c.AccountsClient,
		globalProfile:   c.ProfileClient,
		hosts:           c.VSSPSHostClient,
		organization:    c.OrganizationClient,
		location:        c.LocationClient,
	}
}

// accountsOutcome is the result of a lookup.
type accountsOutcome struct {
	accounts []accountModel
	// fallback names where the single account came from when the accounts list
	// endpoint could not be read; empty when the list was read.
	fallback string
	// attempts are the failures met on the way, in order.
	attempts []string
}

// resolve lists the accounts of the signed-in identity, or of memberID when set.
// It reads the accounts list from the global and then the organisation VSSPS
// host. When neither serves it (an organisation-scoped token is refused there),
// it falls back to the organisation record of the connection, and says so; it
// never answers silently from a fallback and never answers for another member
// from the organisation record.
func (s accountsSources) resolve(ctx context.Context, memberID *uuid.UUID) (accountsOutcome, error) {
	var out accountsOutcome
	fail := func(step string, err error) {
		out.attempts = append(out.attempts, fmt.Sprintf("%s: %v", step, err))
	}

	org, orgErr := accountsOrganizationFromURL(s.organizationURL)
	var orgClients client.VSSPSHostClients
	if orgErr == nil && s.hosts != nil {
		orgClients = s.hosts(org.vsspsURL)
	}

	// The signed-in member, read when the caller named none, or to confirm that a
	// named member is the signed-in one before answering from the organisation record.
	var me *uuid.UUID
	meResolved := false
	currentMember := func() (*uuid.UUID, error) {
		if meResolved {
			if me == nil {
				return nil, errors.New("the signed-in member could not be resolved")
			}
			return me, nil
		}
		meResolved = true
		var errs []error
		for _, p := range []struct {
			name   string
			client profile.Client
		}{{"global profile", s.globalProfile}, {"organization profile", orgClients.Profile}} {
			if p.client == nil {
				continue
			}
			id, err := accountsProfileID(ctx, p.client)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", p.name, err))
				continue
			}
			me = &id
			return me, nil
		}
		return nil, fmt.Errorf("resolving the signed-in member: %w", errors.Join(errs...))
	}

	query := memberID
	if query == nil {
		id, err := currentMember()
		if err != nil {
			fail("resolving the signed-in member", err)
		} else {
			query = id
		}
	}

	lists := []struct {
		name   string
		client accounts.Client
	}{{"accounts list (global VSSPS host)", s.global}, {"accounts list (organization VSSPS host)", orgClients.Accounts}}
	for _, l := range lists {
		if l.client == nil {
			continue
		}
		listed, err := l.client.GetAccounts(ctx, accounts.GetAccountsArgs{MemberId: query})
		if err != nil {
			fail(l.name, err)
			continue
		}
		out.accounts = accountsFromSDK(listed)
		return out, nil
	}

	// The list is unavailable. The organisation record describes the account of
	// the signed-in identity only; refuse to stand in for another member.
	if memberID != nil {
		id, err := currentMember()
		if err != nil {
			fail("confirming member_id is the signed-in member", err)
			return out, accountsFailure(out)
		}
		if *id != *memberID {
			fail("member_id", errors.New("is not the signed-in member, and the accounts list of another member is not readable with this credential"))
			return out, accountsFailure(out)
		}
	}
	if orgErr != nil {
		fail("organization record", orgErr)
		return out, accountsFailure(out)
	}

	acct, err := s.accountFromCollection(ctx, org)
	if err == nil {
		out.accounts, out.fallback = []accountModel{acct}, accountsSourceCollection
		return out, nil
	}
	fail("organization record (Organization/Collections/Me)", err)

	acct, err = s.accountFromConnectionData(ctx, org)
	if err == nil {
		out.accounts, out.fallback = []accountModel{acct}, accountsSourceConnectionData
		return out, nil
	}
	fail("organization connection data", err)
	return out, accountsFailure(out)
}

// accountsFailure is the error for an outcome no step could answer.
func accountsFailure(out accountsOutcome) error {
	return fmt.Errorf("no source could answer:\n- %s", strings.Join(out.attempts, "\n- "))
}

// accountsProfileID reads the id of the signed-in member through a profile client.
func accountsProfileID(ctx context.Context, p profile.Client) (uuid.UUID, error) {
	me := "me"
	prof, err := p.GetProfile(ctx, profile.GetProfileArgs{Id: &me})
	if err != nil {
		return uuid.Nil, err
	}
	if prof == nil || prof.Id == nil {
		return uuid.Nil, errors.New("the profile carries no id")
	}
	return *prof.Id, nil
}

// accountFromCollection builds the organisation's account from Collections/Me.
func (s accountsSources) accountFromCollection(ctx context.Context, org accountsOrganization) (accountModel, error) {
	if s.organization == nil {
		return accountModel{}, errors.New("no organization client")
	}
	coll, err := s.organization.GetOrganization(ctx, org.name)
	if err != nil {
		return accountModel{}, err
	}
	if coll == nil || coll.Id == nil || *coll.Id == "" {
		return accountModel{}, errors.New("the organization record carries no id")
	}
	name := org.name
	if coll.Name != nil && *coll.Name != "" {
		name = *coll.Name
	}
	return s.organizationAccount(*coll.Id, name), nil
}

// accountFromConnectionData builds the organisation's account from the connection
// data of the organisation host, whose instance id is the organisation id.
func (s accountsSources) accountFromConnectionData(ctx context.Context, org accountsOrganization) (accountModel, error) {
	if s.location == nil {
		return accountModel{}, errors.New("no location client")
	}
	data, err := s.location.GetConnectionData(ctx, location.GetConnectionDataArgs{})
	if err != nil {
		return accountModel{}, err
	}
	if data == nil || data.InstanceId == nil {
		return accountModel{}, errors.New("the connection data carries no instance id")
	}
	return s.organizationAccount(data.InstanceId.String(), org.name), nil
}

// organizationAccount describes the organisation of the connection: its URI is
// the organisation URL the provider is configured with.
func (s accountsSources) organizationAccount(id, name string) accountModel {
	return accountModel{
		AccountID:        types.StringValue(id),
		AccountName:      types.StringValue(name),
		AccountURI:       types.StringValue(strings.TrimRight(s.organizationURL, "/") + "/"),
		AccountType:      types.StringValue(accountsOrganizationAccountType),
		OrganizationName: types.StringValue(name),
	}
}

// accountsFromSDK maps SDK accounts to the state model; a field the service
// omitted is null, not an empty string.
func accountsFromSDK(listed *[]accounts.Account) []accountModel {
	items := []accountModel{}
	if listed == nil {
		return items
	}
	for _, a := range *listed {
		item := accountModel{
			AccountID:        types.StringNull(),
			AccountName:      types.StringPointerValue(a.AccountName),
			AccountURI:       types.StringPointerValue(a.AccountUri),
			AccountType:      types.StringNull(),
			OrganizationName: types.StringPointerValue(a.OrganizationName),
		}
		if a.AccountId != nil {
			item.AccountID = types.StringValue(a.AccountId.String())
		}
		if a.AccountType != nil {
			item.AccountType = types.StringValue(string(*a.AccountType))
		}
		items = append(items, item)
	}
	return items
}
