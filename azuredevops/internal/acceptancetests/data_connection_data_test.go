//go:build (all || data_connection_data) && !exclude_data_connection_data

package acceptancetests

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

const connectionDataNode = "data.betterado_connection_data.test"

// TestAccConnectionData_ReadsTheConnection reads the connection data of the
// organization (read-only) and compares every attribute with a direct read of
// the same endpoint taken at run time. The identity values are never asserted
// literally: they are compared with what the service returns for the caller.
func TestAccConnectionData_ReadsTheConnection(t *testing.T) {
	servicesConfig := `data "betterado_connection_data" "test" {
  connect_options = "IncludeServices"
}
`
	lastAccessConfig := `data "betterado_connection_data" "test" {
  connect_options  = "IncludeLastUserAccess"
  last_change_id64 = 1
}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: servicesConfig,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(connectionDataNode, "connect_options", "IncludeServices"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "id"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "instance_id"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "deployment_id"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "deployment_type"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "authenticated_user.id"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "authenticated_user.descriptor"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "authenticated_user.is_active"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "authenticated_user.meta_type_id"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "authenticated_user.provider_display_name"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "authenticated_user.resource_version"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "authenticated_user.subject_descriptor"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "authenticated_user.properties.%"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "authorized_user.id"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "authorized_user.descriptor"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "authorized_user.provider_display_name"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "authorized_user.resource_version"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "authorized_user.subject_descriptor"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "authorized_user.properties.%"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "location_service_data.default_access_mapping_moniker"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "location_service_data.last_change_id64"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "location_service_data.service_owner"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "location_service_data.service_definitions.#"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "location_service_data.service_definitions.0.id"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "location_service_data.service_definitions.0.service_type"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "location_service_data.access_mappings.0.access_point"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "location_service_data.access_mappings.0.display_name"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "location_service_data.access_mappings.0.moniker"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "location_service_data.access_mappings.0.service_owner"),
					connectionDataMatchesLive(webapi.ConnectOptions("IncludeServices")),
				),
			},
			{
				// Idempotency: the same config plans no change.
				Config:             servicesConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// Update: other options and a non-default change id.
				Config: lastAccessConfig,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(connectionDataNode, "connect_options", "IncludeLastUserAccess"),
					resource.TestCheckResourceAttr(connectionDataNode, "last_change_id64", "1"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "last_user_access"),
					resource.TestCheckNoResourceAttr(connectionDataNode, "location_service_data.access_mappings.#"),
					resource.TestCheckNoResourceAttr(connectionDataNode, "location_service_data.service_definitions.#"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "location_service_data.default_access_mapping_moniker"),
					connectionDataMatchesLive(webapi.ConnectOptions("IncludeLastUserAccess")),
				),
			},
			{
				Config:             lastAccessConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestAccConnectionData_DefaultOptions reads with no input attribute set.
func TestAccConnectionData_DefaultOptions(t *testing.T) {
	config := `data "betterado_connection_data" "test" {}
`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(connectionDataNode, "instance_id"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "authenticated_user.id"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "authenticated_user.subject_descriptor"),
					resource.TestCheckResourceAttrSet(connectionDataNode, "location_service_data.service_owner"),
					resource.TestCheckNoResourceAttr(connectionDataNode, "connect_options"),
					connectionDataMatchesLive(""),
				),
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccConnectionData_RejectsUnknownConnectOptions(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `data "betterado_connection_data" "test" {
  connect_options = "Everything"
}
`,
				ExpectError: regexp.MustCompile(`connect_options`),
			},
		},
	})
}

// connectionDataMatchesLive reads the connection data directly with the same
// options and compares the state with it. Values the service omits must be
// absent from state; last_user_access changes with every call, so only its
// presence is compared.
func connectionDataMatchesLive(options webapi.ConnectOptions) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[connectionDataNode]
		if !ok {
			return fmt.Errorf("%s not found in state", connectionDataNode)
		}
		clients, err := testutils.GetDirectClient()
		if err != nil {
			return fmt.Errorf("building a direct client: %w", err)
		}
		args := location.GetConnectionDataArgs{}
		if options != "" {
			args.ConnectOptions = &options
		}
		live, err := clients.LocationClient.GetConnectionData(context.Background(), args)
		if err != nil {
			return fmt.Errorf("reading connection data directly: %w", err)
		}

		want := connectionDataExpectedAttributes(live)
		got := rs.Primary.Attributes
		for key, value := range want {
			if got[key] != value {
				if connectionDataIsPersonal(key) {
					return fmt.Errorf("%s: state differs from the service (values withheld: they identify a person)", key)
				}
				return fmt.Errorf("%s: state has %q, the service returns %q", key, got[key], value)
			}
		}
		for _, key := range connectionDataNullableKeys() {
			if _, expected := want[key]; expected {
				continue
			}
			if v, present := got[key]; present {
				if connectionDataIsPersonal(key) {
					return fmt.Errorf("%s: the service omits it but state has a value (withheld)", key)
				}
				return fmt.Errorf("%s: the service omits it but state has %q", key, v)
			}
		}
		if (live.LastUserAccess != nil) != (got["last_user_access"] != "") {
			return fmt.Errorf("last_user_access: service returns it=%v, state has %q", live.LastUserAccess != nil, got["last_user_access"])
		}

		// The last change id moves whenever the location service changes, so only
		// its presence is compared.
		serviceHasChangeID := live.LocationServiceData != nil && live.LocationServiceData.LastChangeId64 != nil
		if _, stateHasChangeID := got["location_service_data.last_change_id64"]; serviceHasChangeID != stateHasChangeID {
			return fmt.Errorf("location_service_data.last_change_id64: service returns it=%v, state has it=%v", serviceHasChangeID, stateHasChangeID)
		}
		if err := connectionDataCheckServiceDefinitions(got, live); err != nil {
			return err
		}

		// Redacted capture: no identity, tenant or organization value.
		monikers := []string{}
		if live.LocationServiceData != nil && live.LocationServiceData.AccessMappings != nil {
			for _, m := range *live.LocationServiceData.AccessMappings {
				if m.Moniker != nil {
					monikers = append(monikers, *m.Moniker)
				}
			}
		}
		deployment := ""
		if live.DeploymentType != nil {
			deployment = string(*live.DeploymentType)
		}
		orgURL := strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
		_ = testutils.CaptureLiveEvidence("acceptance-data-connection-data",
			orgURL+"/_apis/connectionData?api-version=7.1-preview.1",
			map[string]interface{}{"deploymentType": deployment, "accessMappingMonikers": monikers})
		return nil
	}
}

func connectionDataNullableKeys() []string {
	keys := []string{
		"web_application_relative_directory", "location_service_data.access_mappings.#",
		"location_service_data.default_access_mapping_moniker",
		"location_service_data.service_owner", "location_service_data.service_definitions.#",
	}
	for _, user := range []string{"authenticated_user", "authorized_user"} {
		for _, f := range []string{
			"custom_display_name", "is_container", "master_id", "member_ids.#", "member_of.#", "members.#",
			"properties.%", "provider_display_name", "resource_version", "social_descriptor", "subject_descriptor", "unique_user_id",
		} {
			keys = append(keys, user+"."+f)
		}
	}
	return keys
}

// connectionDataExpectedAttributes flattens the service response the way the
// state flattens it, leaving out what the service omits.
func connectionDataExpectedAttributes(live *location.ConnectionData) map[string]string {
	want := map[string]string{}
	if live.InstanceId != nil {
		want["instance_id"] = live.InstanceId.String()
		want["id"] = live.InstanceId.String()
	}
	if live.DeploymentId != nil {
		want["deployment_id"] = live.DeploymentId.String()
	}
	if live.DeploymentType != nil {
		want["deployment_type"] = string(*live.DeploymentType)
	}
	if live.WebApplicationRelativeDirectory != nil {
		want["web_application_relative_directory"] = *live.WebApplicationRelativeDirectory
	}
	identities := []struct {
		prefix string
		id     *identity.Identity
	}{{"authenticated_user", live.AuthenticatedUser}, {"authorized_user", live.AuthorizedUser}}
	for _, entry := range identities {
		prefix, id := entry.prefix, entry.id
		if id == nil {
			continue
		}
		if id.Id != nil {
			want[prefix+".id"] = id.Id.String()
		}
		if id.Descriptor != nil {
			want[prefix+".descriptor"] = *id.Descriptor
		}
		if id.CustomDisplayName != nil {
			want[prefix+".custom_display_name"] = *id.CustomDisplayName
		}
		if id.IsActive != nil {
			want[prefix+".is_active"] = fmt.Sprint(*id.IsActive)
		}
		if id.IsContainer != nil {
			want[prefix+".is_container"] = fmt.Sprint(*id.IsContainer)
		}
		if id.MasterId != nil {
			want[prefix+".master_id"] = id.MasterId.String()
		}
		if id.MetaTypeId != nil {
			want[prefix+".meta_type_id"] = fmt.Sprint(*id.MetaTypeId)
		}
		if id.MemberIds != nil {
			want[prefix+".member_ids.#"] = fmt.Sprint(len(*id.MemberIds))
		}
		if id.MemberOf != nil {
			want[prefix+".member_of.#"] = fmt.Sprint(len(*id.MemberOf))
		}
		if id.Members != nil {
			want[prefix+".members.#"] = fmt.Sprint(len(*id.Members))
		}
		if id.ProviderDisplayName != nil {
			want[prefix+".provider_display_name"] = *id.ProviderDisplayName
		}
		if id.ResourceVersion != nil {
			want[prefix+".resource_version"] = fmt.Sprint(*id.ResourceVersion)
		}
		if id.SocialDescriptor != nil {
			want[prefix+".social_descriptor"] = *id.SocialDescriptor
		}
		if id.SubjectDescriptor != nil {
			want[prefix+".subject_descriptor"] = *id.SubjectDescriptor
		}
		if id.UniqueUserId != nil {
			want[prefix+".unique_user_id"] = fmt.Sprint(*id.UniqueUserId)
		}
		if bag, ok := id.Properties.(map[string]interface{}); ok {
			want[prefix+".properties.%"] = fmt.Sprint(len(bag))
			for name, value := range bag {
				want[prefix+".properties."+name] = connectionDataPropertyText(value)
			}
		}
	}
	if data := live.LocationServiceData; data != nil {
		if data.DefaultAccessMappingMoniker != nil {
			want["location_service_data.default_access_mapping_moniker"] = *data.DefaultAccessMappingMoniker
		}
		if data.ServiceOwner != nil {
			want["location_service_data.service_owner"] = data.ServiceOwner.String()
		}
		if data.ServiceDefinitions != nil {
			want["location_service_data.service_definitions.#"] = fmt.Sprint(len(*data.ServiceDefinitions))
		}
	}
	if live.LocationServiceData != nil && live.LocationServiceData.AccessMappings != nil {
		mappings := *live.LocationServiceData.AccessMappings
		want["location_service_data.access_mappings.#"] = fmt.Sprint(len(mappings))
		for i, m := range mappings {
			p := fmt.Sprintf("location_service_data.access_mappings.%d.", i)
			if m.AccessPoint != nil {
				want[p+"access_point"] = *m.AccessPoint
			}
			if m.DisplayName != nil {
				want[p+"display_name"] = *m.DisplayName
			}
			if m.Moniker != nil {
				want[p+"moniker"] = *m.Moniker
			}
			if m.ServiceOwner != nil {
				want[p+"service_owner"] = m.ServiceOwner.String()
			}
			if m.VirtualDirectory != nil {
				want[p+"virtual_directory"] = *m.VirtualDirectory
			}
		}
	}
	return want
}

// connectionDataIsPersonal reports whether a state key holds a value that
// identifies the signed-in person, so a failure message must not print it.
func connectionDataIsPersonal(key string) bool {
	return strings.HasPrefix(key, "authenticated_user.") || strings.HasPrefix(key, "authorized_user.")
}

// connectionDataPropertyText unwraps one value of an identity property bag the
// way the provider does: the "$value" of the wrapper, a string as is, anything
// else as its JSON text.
func connectionDataPropertyText(value interface{}) string {
	if wrapped, ok := value.(map[string]interface{}); ok {
		if inner, has := wrapped["$value"]; has {
			value = inner
		}
	}
	if text, ok := value.(string); ok {
		return text
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

// connectionDataCheckServiceDefinitions compares every service definition in
// state with the one the service returns under the same id. The last change id
// is not compared: it moves whenever the location service changes.
func connectionDataCheckServiceDefinitions(got map[string]string, live *location.ConnectionData) error {
	if live.LocationServiceData == nil || live.LocationServiceData.ServiceDefinitions == nil {
		return nil
	}
	byID := map[string]location.ServiceDefinition{}
	for _, def := range *live.LocationServiceData.ServiceDefinitions {
		if def.ServiceType == nil || def.Identifier == nil {
			continue
		}
		byID[*def.ServiceType+"/"+def.Identifier.String()] = def
	}
	count := len(*live.LocationServiceData.ServiceDefinitions)
	if len(byID) != count {
		return fmt.Errorf("service_definitions: %d of %d returned definitions lack a type or identifier", count-len(byID), count)
	}
	for i := 0; i < count; i++ {
		prefix := fmt.Sprintf("location_service_data.service_definitions.%d.", i)
		def, found := byID[got[prefix+"id"]]
		if !found {
			return fmt.Errorf("service_definitions.%d: id %q is not among the definitions the service returns", i, got[prefix+"id"])
		}
		display := ""
		if def.DisplayName != nil {
			display = *def.DisplayName
		}
		if got[prefix+"display_name"] != display {
			return fmt.Errorf("service_definitions.%d (%s): display_name is %q, the service returns %q", i, got[prefix+"id"], got[prefix+"display_name"], display)
		}
	}
	return nil
}
