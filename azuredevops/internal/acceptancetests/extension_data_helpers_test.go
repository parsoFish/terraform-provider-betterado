//go:build all || resource_extension_data_document || data_extension_data_document || data_extension_data_collection || data_extension_audit_log || data_extension_authorization || data_extension_policy || data_extension_requests

package acceptancetests

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtdata"
)

// extensionMgmtHost is an extension already installed in the organisation that a
// test reads from (audit log, authorization) or stores documents in.
type extensionMgmtHost struct {
	Publisher      string
	Extension      string
	RegistrationID string // empty for a built-in extension
}

// extensionMgmtDirectClient builds an AggregatedClient straight from the AZDO
// env vars: ProtoV6ProviderFactories does not hand the test a configured
// provider.
func extensionMgmtDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(context.Background(), azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")), os.Getenv("AZDO_ORG_SERVICE_URL"))
}

// extensionMgmtOrgName returns the organisation name from AZDO_ORG_SERVICE_URL.
func extensionMgmtOrgName() string {
	parts := strings.Split(strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), "/")
	return parts[len(parts)-1]
}

// extensionMgmtURL renders a GET url on the extension management host for evidence capture.
func extensionMgmtURL(route string) string {
	return fmt.Sprintf("https://extmgmt.dev.azure.com/%s/_apis/ExtensionManagement/%s?api-version=7.1-preview.1", extensionMgmtOrgName(), route)
}

// extensionMgmtFindHost picks an installed extension to work against: the first,
// by name, that is not published by Microsoft, preferring one that carries a
// registration id when needRegistration is set. It skips the test when the
// organisation has no such extension; it never installs one.
func extensionMgmtFindHost(t *testing.T, needRegistration bool) extensionMgmtHost {
	t.Helper()
	clients, err := extensionMgmtDirectClient()
	if err != nil {
		t.Fatalf("building the ADO client: %v", err)
	}
	installed, err := clients.ExtensionManagementClient.GetInstalledExtensions(context.Background(), extensionmanagement.GetInstalledExtensionsArgs{})
	if err != nil {
		t.Fatalf("listing installed extensions: %v", err)
	}
	var hosts []extensionMgmtHost
	if installed != nil {
		for _, e := range *installed {
			if e.PublisherId == nil || e.ExtensionId == nil {
				continue
			}
			h := extensionMgmtHost{Publisher: *e.PublisherId, Extension: *e.ExtensionId}
			if e.RegistrationId != nil {
				h.RegistrationID = e.RegistrationId.String()
			}
			if needRegistration && h.RegistrationID == "" {
				continue
			}
			if strings.EqualFold(h.Publisher, "ms") {
				continue
			}
			hosts = append(hosts, h)
		}
	}
	if len(hosts) == 0 {
		t.Skip("no installed third-party extension to test against (the organisation holds only built-in extensions)")
	}
	sort.Slice(hosts, func(i, j int) bool {
		return hosts[i].Publisher+"/"+hosts[i].Extension < hosts[j].Publisher+"/"+hosts[j].Extension
	})
	return hosts[0]
}

// extensionMgmtGetDocument reads one document straight from the API.
func extensionMgmtGetDocument(host extensionMgmtHost, scopeType, scopeValue, collection, documentID string) (extensionmgmtdata.Document, error) {
	clients, err := extensionMgmtDirectClient()
	if err != nil {
		return nil, err
	}
	return clients.ExtensionMgmtDataClient.GetDocument(context.Background(), &extensionmgmtdata.DocumentArgs{
		CollectionArgs: extensionmgmtdata.CollectionArgs{
			PublisherName: &host.Publisher, ExtensionName: &host.Extension,
			ScopeType: &scopeType, ScopeValue: &scopeValue, CollectionName: &collection,
		},
		DocumentID: &documentID,
	})
}

// extensionMgmtDocumentGone reports nil when the document is gone, an error while it is still served.
func extensionMgmtDocumentGone(attrs map[string]string) error {
	host := extensionMgmtHost{Publisher: attrs["publisher_name"], Extension: attrs["extension_name"]}
	doc, err := extensionMgmtGetDocument(host, attrs["scope_type"], attrs["scope_value"], attrs["collection_name"], attrs["document_id"])
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil
		}
		return fmt.Errorf("reading document %s: %w", attrs["document_id"], err)
	}
	return fmt.Errorf("document %s still exists after destroy: %s", attrs["document_id"], string(doc))
}

// extensionMgmtResourceAttrs returns the primary attributes of a resource in the Terraform state.
func extensionMgmtResourceAttrs(s *terraform.State, address string) (map[string]string, error) {
	rs, ok := s.RootModule().Resources[address]
	if !ok {
		return nil, fmt.Errorf("resource %s not found in state", address)
	}
	return rs.Primary.Attributes, nil
}
