//go:build all || memberentitlementmanagement

package memberentitlementmanagement

// These tests run the resource through a real terraform plan/apply/refresh/
// import cycle against an in-memory fake of the entitlement service. Terraform
// core enforces what the unit tests cannot: that every planned value equals the
// applied one ("inconsistent result after apply"), that no computed value is
// left unknown, and that a second plan is empty. The live acceptance tests need
// an Entra-backed organization, so this is the check that runs everywhere.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	pschema "github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	tftest "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/accounts"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// speTestFakeService is an in-memory service principal entitlement service.
// Only the four service principal calls are implemented.
type speTestFakeService struct {
	memberentitlementmanagement.Client

	mu         sync.Mutex
	stored     *memberentitlementmanagement.ServicePrincipalEntitlement
	snapshot   *memberentitlementmanagement.ServicePrincipalEntitlement // what stale reads serve
	staleReads int
	// updateResponseHasObject controls whether Update returns the entitlement;
	// when false the provider has to poll.
	updateResponseHasObject bool
	updateCalls             int
}

func speTestClone(in *memberentitlementmanagement.ServicePrincipalEntitlement) *memberentitlementmanagement.ServicePrincipalEntitlement {
	if in == nil {
		return nil
	}
	raw, err := json.Marshal(in)
	if err != nil {
		panic(err)
	}
	var out memberentitlementmanagement.ServicePrincipalEntitlement
	if err := json.Unmarshal(raw, &out); err != nil {
		panic(err)
	}
	return &out
}

func (f *speTestFakeService) decorate(spe *memberentitlementmanagement.ServicePrincipalEntitlement) {
	display := "Basic"
	switch *spe.AccessLevel.AccountLicenseType {
	case licensing.AccountLicenseTypeValues.Stakeholder:
		display = "Stakeholder"
	case licensing.AccountLicenseTypeValues.Professional:
		display = "Basic + Test Plans"
	}
	status := accounts.AccountUserStatusValues.Active
	assignment := licensing.AssignmentSourceValues.None
	spe.AccessLevel.LicenseDisplayName = &display
	spe.AccessLevel.Status = &status
	spe.AccessLevel.AssignmentSource = &assignment
	if spe.AccessLevel.MsdnLicenseType == nil {
		none := licensing.MsdnLicenseTypeValues.None
		spe.AccessLevel.MsdnLicenseType = &none
	}
	if spe.AccessLevel.GitHubLicenseType == nil {
		none := licensing.GitHubLicenseTypeValues.None
		spe.AccessLevel.GitHubLicenseType = &none
	}
	for i := range *spe.ProjectEntitlements {
		pe := &(*spe.ProjectEntitlements)[i]
		pe.ProjectRef.Name = converter.String("Project " + pe.ProjectRef.Id.String()[:2])
		pe.Group.DisplayName = converter.String("Group " + string(*pe.Group.GroupType))
		inherited := memberentitlementmanagement.ProjectPermissionInheritedValues.NotInherited
		pe.ProjectPermissionInherited = &inherited
		assignment := licensing.AssignmentSourceValues.None
		pe.AssignmentSource = &assignment
		if pe.TeamRefs != nil {
			for j := range *pe.TeamRefs {
				(*pe.TeamRefs)[j].Name = converter.String("Team " + (*pe.TeamRefs)[j].Id.String()[:2])
			}
		}
	}
}

func (f *speTestFakeService) AddServicePrincipalEntitlement(_ context.Context, a memberentitlementmanagement.AddServicePrincipalEntitlementArgs) (*memberentitlementmanagement.ServicePrincipalEntitlementsPostResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	spe := speTestClone(a.ServicePrincipalEntitlement)
	spe.Id = &speTestEntitlementID
	if spe.ProjectEntitlements == nil {
		spe.ProjectEntitlements = &[]memberentitlementmanagement.ProjectEntitlement{}
	}
	spe.ServicePrincipal.DisplayName = converter.String("Fabrikam Deploy")
	spe.ServicePrincipal.Descriptor = converter.String("aad.spn")
	spe.ServicePrincipal.PrincipalName = converter.String("fabrikam-deploy")
	spe.ServicePrincipal.Origin = converter.String("aad")
	f.decorate(spe)
	f.stored = spe
	// An add always answers with the entitlement: its id is only known from it.
	return &memberentitlementmanagement.ServicePrincipalEntitlementsPostResponse{
		IsSuccess:                   converter.Bool(true),
		ServicePrincipalEntitlement: speTestClone(spe),
	}, nil
}

func (f *speTestFakeService) GetServicePrincipalEntitlement(_ context.Context, _ memberentitlementmanagement.GetServicePrincipalEntitlementArgs) (*memberentitlementmanagement.ServicePrincipalEntitlement, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stored == nil {
		return nil, speTestNotFound()
	}
	if f.staleReads > 0 && f.snapshot != nil {
		f.staleReads--
		return speTestClone(f.snapshot), nil
	}
	return speTestClone(f.stored), nil
}

func (f *speTestFakeService) UpdateServicePrincipalEntitlement(_ context.Context, a memberentitlementmanagement.UpdateServicePrincipalEntitlementArgs) (*memberentitlementmanagement.ServicePrincipalEntitlementsPatchResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updateCalls++
	f.snapshot = speTestClone(f.stored)
	for _, op := range *a.Document {
		switch *op.Path {
		case "/accessLevel":
			raw, _ := json.Marshal(op.Value)
			var v servicePrincipalEntitlementAccessLevelValue
			if err := json.Unmarshal(raw, &v); err != nil {
				return nil, err
			}
			alt := licensing.AccountLicenseType(v.AccountLicenseType)
			ls := licensing.LicensingSource(v.LicensingSource)
			f.stored.AccessLevel.AccountLicenseType = &alt
			f.stored.AccessLevel.LicensingSource = &ls
			if v.MsdnLicenseType != "" {
				m := licensing.MsdnLicenseType(v.MsdnLicenseType)
				f.stored.AccessLevel.MsdnLicenseType = &m
			}
		case "/projectEntitlements":
			if *op.Op != webapi.OperationValues.Add {
				return nil, fmt.Errorf("unsupported op %s on projectEntitlements", *op.Op)
			}
			raw, _ := json.Marshal(op.Value)
			var pe memberentitlementmanagement.ProjectEntitlement
			if err := json.Unmarshal(raw, &pe); err != nil {
				return nil, err
			}
			replaced := false
			for i, have := range *f.stored.ProjectEntitlements {
				if *have.ProjectRef.Id == *pe.ProjectRef.Id {
					(*f.stored.ProjectEntitlements)[i] = pe
					replaced = true
				}
			}
			if !replaced {
				list := append(*f.stored.ProjectEntitlements, pe)
				f.stored.ProjectEntitlements = &list
			}
		default:
			return nil, fmt.Errorf("unsupported path %s", *op.Path)
		}
	}
	f.decorate(f.stored)
	resp := &memberentitlementmanagement.ServicePrincipalEntitlementsPatchResponse{IsSuccess: converter.Bool(true)}
	if f.updateResponseHasObject {
		resp.ServicePrincipalEntitlement = speTestClone(f.stored)
	}
	return resp, nil
}

func (f *speTestFakeService) DeleteServicePrincipalEntitlement(_ context.Context, _ memberentitlementmanagement.DeleteServicePrincipalEntitlementArgs) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stored = nil
	return nil
}

func (f *speTestFakeService) isGone() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stored == nil
}

type speTestPlanProvider struct{ service *speTestFakeService }

func (p *speTestPlanProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "betterado"
}

func (p *speTestPlanProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = pschema.Schema{}
}

func (p *speTestPlanProvider) Configure(_ context.Context, _ provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	agg := &client.AggregatedClient{MemberEntitleManagementClient: p.service}
	resp.ResourceData = agg
	resp.DataSourceData = agg
}

func (p *speTestPlanProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{NewServicePrincipalEntitlementResource}
}

func (p *speTestPlanProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{NewServicePrincipalEntitlementDataSource}
}

func speTestPlanCase(t *testing.T, service *speTestFakeService, steps []tftest.TestStep) {
	t.Helper()
	if _, err := exec.LookPath("terraform"); err != nil && os.Getenv("TF_ACC_TERRAFORM_PATH") == "" {
		t.Fatal("terraform binary not found on PATH and TF_ACC_TERRAFORM_PATH is not set: these tests run it")
	}
	speTestFastPolling(t)
	tftest.UnitTest(t, tftest.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"betterado": providerserver.NewProtocol6WithError(&speTestPlanProvider{service: service}),
		},
		CheckDestroy: func(_ *terraform.State) error {
			if !service.isGone() {
				return fmt.Errorf("the entitlement still exists after destroy")
			}
			return nil
		},
		Steps: steps,
	})
}

// speTestHCL builds the configuration from interpreted strings: the body is
// spliced in, so the text is not a fixed HCL block.
func speTestHCL(body string) string {
	return strings.Join([]string{
		"resource \"betterado_service_principal_entitlement\" \"test\" {",
		"  origin_id = \"" + speTestOriginID + "\"",
		"  origin    = \"aad\"",
		body + "}",
		"",
		"data \"betterado_service_principal_entitlement\" \"test\" {",
		"  id = betterado_service_principal_entitlement.test.id",
		"}",
		"",
	}, "\n")
}

const speTestNode = "betterado_service_principal_entitlement.test"

func TestServicePrincipalEntitlementPlan_DefaultsRoundTripImportAndDataSource(t *testing.T) {
	service := &speTestFakeService{updateResponseHasObject: true}
	speTestPlanCase(t, service, []tftest.TestStep{
		{
			Config: speTestHCL(""),
			Check: tftest.ComposeAggregateTestCheckFunc(
				tftest.TestCheckResourceAttr(speTestNode, "account_license_type", "express"),
				tftest.TestCheckResourceAttr(speTestNode, "licensing_source", "account"),
				tftest.TestCheckResourceAttr(speTestNode, "msdn_license_type", "none"),
				tftest.TestCheckResourceAttr(speTestNode, "principal_name", "fabrikam-deploy"),
				tftest.TestCheckResourceAttr(speTestNode, "license_display_name", "Basic"),
				tftest.TestCheckResourceAttr(speTestNode, "license_status", "active"),
				tftest.TestCheckResourceAttr(speTestNode, "github_license_type", "none"),
				tftest.TestCheckResourceAttrPair("data.betterado_service_principal_entitlement.test", "github_license_type", speTestNode, "github_license_type"),
				tftest.TestCheckResourceAttr(speTestNode, "assignment_source", "none"),
				tftest.TestCheckResourceAttr(speTestNode, "is_deleted_in_origin", "false"),
				tftest.TestCheckResourceAttr(speTestNode, "subject_kind", "servicePrincipal"),
				tftest.TestCheckResourceAttr(speTestNode, "project_entitlements.#", "0"),
				tftest.TestCheckResourceAttr(speTestNode, "group_assignments.#", "0"),
				tftest.TestCheckResourceAttrPair("data.betterado_service_principal_entitlement.test", "principal_name", speTestNode, "principal_name"),
				tftest.TestCheckResourceAttrPair("data.betterado_service_principal_entitlement.test", "account_license_type", speTestNode, "account_license_type"),
			),
		},
		{Config: speTestHCL(""), PlanOnly: true, ExpectNonEmptyPlan: false},
		{ResourceName: speTestNode, ImportState: true, ImportStateVerify: true},
	})
}

// memberentitlement-124 / -181 / -125 / -126
func TestServicePrincipalEntitlementPlan_MixedCaseConfigIsAcceptedAndStable(t *testing.T) {
	service := &speTestFakeService{updateResponseHasObject: true}
	speTestPlanCase(t, service, []tftest.TestStep{
		{
			Config: speTestHCL("  account_license_type = \"Basic\"\n  licensing_source     = \"ACCOUNT\"\n"),
			Check: tftest.ComposeAggregateTestCheckFunc(
				tftest.TestCheckResourceAttr(speTestNode, "account_license_type", "Basic"),
				tftest.TestCheckResourceAttr(speTestNode, "licensing_source", "ACCOUNT"),
			),
		},
		{Config: speTestHCL("  account_license_type = \"Basic\"\n  licensing_source     = \"ACCOUNT\"\n"), PlanOnly: true, ExpectNonEmptyPlan: false},
		{
			Config: speTestHCL("  account_license_type = \"STAKEHOLDER\"\n  licensing_source     = \"Account\"\n"),
			Check:  tftest.TestCheckResourceAttr(speTestNode, "account_license_type", "STAKEHOLDER"),
		},
		{Config: speTestHCL("  account_license_type = \"STAKEHOLDER\"\n  licensing_source     = \"Account\"\n"), PlanOnly: true, ExpectNonEmptyPlan: false},
	})
}

func TestServicePrincipalEntitlementPlan_InvalidEnumValuesFailAtPlan(t *testing.T) {
	service := &speTestFakeService{}
	speTestPlanCase(t, service, []tftest.TestStep{
		{
			Config:      speTestHCL("  account_license_type = \"gold\"\n"),
			ExpectError: regexp.MustCompile(`(?s)account_license_type.*(must be one of|value must be)`),
			PlanOnly:    true,
		},
		{
			Config:      speTestHCL("  licensing_source = \"github\"\n"),
			ExpectError: regexp.MustCompile(`(?s)licensing_source.*(must be one of|value must be)`),
			PlanOnly:    true,
		},
		{
			Config:      speTestHCL("  account_license_type = \"professional\"\n  msdn_license_type = \"premium\"\n"),
			ExpectError: regexp.MustCompile(`(?s)msdn_license_type can only be set`),
			PlanOnly:    true,
		},
	})
}

// A write the service acknowledges before it is served: the update response
// carries no object and the next reads return the old licence.
func TestServicePrincipalEntitlementPlan_UpdateWithStaleReadsConverges(t *testing.T) {
	service := &speTestFakeService{updateResponseHasObject: false}
	speTestPlanCase(t, service, []tftest.TestStep{
		{
			Config: speTestHCL("  account_license_type = \"express\"\n"),
			Check:  tftest.TestCheckResourceAttr(speTestNode, "account_license_type", "express"),
		},
		{
			PreConfig: func() { service.mu.Lock(); service.staleReads = 3; service.mu.Unlock() },
			Config:    speTestHCL("  account_license_type = \"stakeholder\"\n"),
			Check: tftest.ComposeAggregateTestCheckFunc(
				tftest.TestCheckResourceAttr(speTestNode, "account_license_type", "stakeholder"),
				tftest.TestCheckResourceAttr(speTestNode, "license_display_name", "Stakeholder"),
			),
		},
		{Config: speTestHCL("  account_license_type = \"stakeholder\"\n"), PlanOnly: true, ExpectNonEmptyPlan: false},
	})
}

func TestServicePrincipalEntitlementPlan_MsdnLicence(t *testing.T) {
	service := &speTestFakeService{updateResponseHasObject: true}
	cfg := "  account_license_type = \"professional\"\n  licensing_source = \"msdn\"\n  msdn_license_type = \"Enterprise\"\n"
	speTestPlanCase(t, service, []tftest.TestStep{
		{
			Config: speTestHCL(cfg),
			Check: tftest.ComposeAggregateTestCheckFunc(
				tftest.TestCheckResourceAttr(speTestNode, "licensing_source", "msdn"),
				tftest.TestCheckResourceAttr(speTestNode, "msdn_license_type", "Enterprise"),
			),
		},
		{Config: speTestHCL(cfg), PlanOnly: true, ExpectNonEmptyPlan: false},
	})
}

func speTestProjectsHCL(blocks ...string) string {
	return "  project_entitlements = [\n" + strings.Join(blocks, ",\n") + "\n  ]\n"
}

func speTestProjectHCL(projectID, groupType string, teams ...string) string {
	teamLine := ""
	if len(teams) > 0 {
		teamLine = fmt.Sprintf("    team_ids = [%q]\n", strings.Join(teams, `", "`))
	}
	return fmt.Sprintf("    {\n      project_id = %q\n      group_type = %q\n%s    }", projectID, groupType, teamLine)
}

func TestServicePrincipalEntitlementPlan_ProjectEntitlementsLifecycle(t *testing.T) {
	service := &speTestFakeService{updateResponseHasObject: true}
	one := speTestProjectsHCL(speTestProjectHCL(speTestProjectID.String(), "projectReader", speTestTeamID.String()))
	two := speTestProjectsHCL(
		speTestProjectHCL(speTestProjectID.String(), "projectContributor", speTestTeamID.String()),
		speTestProjectHCL(speTestSecondProject.String(), "projectReader"),
	)
	speTestPlanCase(t, service, []tftest.TestStep{
		{
			Config: speTestHCL(one),
			Check: tftest.ComposeAggregateTestCheckFunc(
				tftest.TestCheckResourceAttr(speTestNode, "project_entitlements.#", "1"),
				tftest.TestCheckResourceAttr(speTestNode, "project_entitlements.0.project_id", speTestProjectID.String()),
				tftest.TestCheckResourceAttr(speTestNode, "project_entitlements.0.group_type", "projectReader"),
				tftest.TestCheckResourceAttr(speTestNode, "project_entitlements.0.group_display_name", "Group projectReader"),
				tftest.TestCheckResourceAttr(speTestNode, "project_entitlements.0.project_name", "Project 22"),
				tftest.TestCheckResourceAttr(speTestNode, "project_entitlements.0.project_permission_inherited", "notInherited"),
				tftest.TestCheckResourceAttr(speTestNode, "project_entitlements.0.team_ids.#", "1"),
				tftest.TestCheckResourceAttr(speTestNode, "project_entitlements.0.team_names.#", "1"),
				tftest.TestCheckResourceAttr("data.betterado_service_principal_entitlement.test", "project_entitlements.#", "1"),
			),
		},
		{Config: speTestHCL(one), PlanOnly: true, ExpectNonEmptyPlan: false},
		{ResourceName: speTestNode, ImportState: true, ImportStateVerify: true},
		{
			// Add a project and change the first one's group: updated in place.
			Config: speTestHCL(two),
			Check: tftest.ComposeAggregateTestCheckFunc(
				tftest.TestCheckResourceAttr(speTestNode, "project_entitlements.#", "2"),
				tftest.TestCheckResourceAttr(speTestNode, "project_entitlements.0.group_type", "projectContributor"),
				tftest.TestCheckResourceAttr(speTestNode, "project_entitlements.1.project_id", speTestSecondProject.String()),
				func(*terraform.State) error {
					if service.updateCalls == 0 {
						return fmt.Errorf("the project change was not applied as an in-place update")
					}
					return nil
				},
			),
		},
		{Config: speTestHCL(two), PlanOnly: true, ExpectNonEmptyPlan: false},
		{
			// Removing a project recreates the entitlement.
			Config: speTestHCL(one),
			Check:  tftest.TestCheckResourceAttr(speTestNode, "project_entitlements.#", "1"),
		},
		{Config: speTestHCL(one), PlanOnly: true, ExpectNonEmptyPlan: false},
	})
}

func TestServicePrincipalEntitlementPlan_ImportOfMissingObjectFails(t *testing.T) {
	service := &speTestFakeService{}
	speTestPlanCase(t, service, []tftest.TestStep{
		{
			Config:        speTestHCL(""),
			ResourceName:  speTestNode,
			ImportState:   true,
			ImportStateId: speTestEntitlementID.String(),
			ExpectError:   regexp.MustCompile(`(?i)Cannot import non-existent remote object`),
		},
	})
}
