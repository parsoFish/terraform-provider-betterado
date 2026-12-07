//go:build all || delegatedauthorization

package delegatedauthorization

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthappregistration"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// oauthAppRegistrationValueField ties one optional string attribute to the
// request field it is sent in and to the model field it is read into, so a
// swap or a dropped field in expand, flatten or settle fails the test of that
// attribute by name. Every attribute carries a value distinct from the others.
type oauthAppRegistrationValueField struct {
	attribute string
	value     string
	sent      func(*delegatedauthorization.Registration) *string
	set       func(*delegatedauthorization.Registration, *string)
	plan      func(*oauthAppRegistrationModel, types.String)
	model     func(oauthAppRegistrationModel) types.String
}

func oauthAppRegistrationValueFields() []oauthAppRegistrationValueField {
	return []oauthAppRegistrationValueField{
		{
			"organization_name", "Contoso Engineering",
			func(r *delegatedauthorization.Registration) *string { return r.OrganizationName },
			func(r *delegatedauthorization.Registration, v *string) { r.OrganizationName = v },
			func(m *oauthAppRegistrationModel, v types.String) { m.OrganizationName = v },
			func(m oauthAppRegistrationModel) types.String { return m.OrganizationName },
		},
		{
			"organization_location", "https://org.contoso.example",
			func(r *delegatedauthorization.Registration) *string { return r.OrganizationLocation },
			func(r *delegatedauthorization.Registration, v *string) { r.OrganizationLocation = v },
			func(m *oauthAppRegistrationModel, v types.String) { m.OrganizationLocation = v },
			func(m oauthAppRegistrationModel) types.String { return m.OrganizationLocation },
		},
		{
			"registration_logo_secure_location", "https://org.contoso.example/logo.png",
			func(r *delegatedauthorization.Registration) *string { return r.RegistrationLogoSecureLocation },
			func(r *delegatedauthorization.Registration, v *string) { r.RegistrationLogoSecureLocation = v },
			func(m *oauthAppRegistrationModel, v types.String) { m.RegistrationLogoSecureLocation = v },
			func(m oauthAppRegistrationModel) types.String { return m.RegistrationLogoSecureLocation },
		},
		{
			"registration_privacy_statement_location", "https://org.contoso.example/privacy",
			func(r *delegatedauthorization.Registration) *string { return r.RegistrationPrivacyStatementLocation },
			func(r *delegatedauthorization.Registration, v *string) { r.RegistrationPrivacyStatementLocation = v },
			func(m *oauthAppRegistrationModel, v types.String) { m.RegistrationPrivacyStatementLocation = v },
			func(m oauthAppRegistrationModel) types.String { return m.RegistrationPrivacyStatementLocation },
		},
		{
			"registration_terms_of_service_location", "https://org.contoso.example/terms",
			func(r *delegatedauthorization.Registration) *string { return r.RegistrationTermsOfServiceLocation },
			func(r *delegatedauthorization.Registration, v *string) { r.RegistrationTermsOfServiceLocation = v },
			func(m *oauthAppRegistrationModel, v types.String) { m.RegistrationTermsOfServiceLocation = v },
			func(m oauthAppRegistrationModel) types.String { return m.RegistrationTermsOfServiceLocation },
		},
		{
			"public_key", "MIIBIjANBgkqhkiG9w0-test-public-key",
			func(r *delegatedauthorization.Registration) *string { return r.PublicKey },
			func(r *delegatedauthorization.Registration, v *string) { r.PublicKey = v },
			func(m *oauthAppRegistrationModel, v types.String) { m.PublicKey = v },
			func(m oauthAppRegistrationModel) types.String { return m.PublicKey },
		},
		{
			"issuer", "https://issuer.contoso.example",
			func(r *delegatedauthorization.Registration) *string { return r.Issuer },
			func(r *delegatedauthorization.Registration, v *string) { r.Issuer = v },
			func(m *oauthAppRegistrationModel, v types.String) { m.Issuer = v },
			func(m oauthAppRegistrationModel) types.String { return m.Issuer },
		},
		{
			"setup_uri", "https://setup.contoso.example/start",
			func(r *delegatedauthorization.Registration) *string { return r.SetupUri },
			func(r *delegatedauthorization.Registration, v *string) { r.SetupUri = v },
			func(m *oauthAppRegistrationModel, v types.String) { m.SetupURI = v },
			func(m oauthAppRegistrationModel) types.String { return m.SetupURI },
		},
	}
}

// oauthAppRegistrationValueAnswer is a service answer that sets every one of
// the fields under test.
func oauthAppRegistrationValueAnswer(name string) *delegatedauthorization.Registration {
	answer := oauthAppRegistrationTestAnswer(name)
	for _, f := range oauthAppRegistrationValueFields() {
		f.set(answer, converter.String(f.value))
	}
	return answer
}

// oauthAppRegistrationValuePlan plans every field under test with its value.
func oauthAppRegistrationValuePlan() oauthAppRegistrationModel {
	plan := oauthAppRegistrationTestPlan()
	for _, f := range oauthAppRegistrationValueFields() {
		f.plan(&plan, types.StringValue(f.value))
	}
	return plan
}

func oauthAppRegistrationValueEmptyState(t *testing.T) tfsdk.State {
	t.Helper()
	s := oauthAppRegistrationTestSchema(t)
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
}

// Every attribute goes out in its own request field on a create and on an
// update, and the state keeps what was planned.
func TestOAuthAppRegistration_ValueBearingAttributesAreSentInTheirOwnFieldAndKeptInState(t *testing.T) {
	for _, op := range []string{"create", "update"} {
		t.Run(op, func(t *testing.T) {
			var sent *delegatedauthorization.Registration
			fake := &oauthAppRegistrationFake{}
			answer := func(a *delegatedauthorization.Registration) (*delegatedauthorization.Registration, error) {
				sent = a
				return oauthAppRegistrationValueAnswer("app"), nil
			}
			fake.create = func(a oauthappregistration.CreateRegistrationArgs) (*delegatedauthorization.Registration, error) {
				return answer(a.Registration)
			}
			fake.update = func(a oauthappregistration.UpdateRegistrationArgs) (*delegatedauthorization.Registration, error) {
				return answer(a.Registration)
			}
			r := oauthAppRegistrationTestResource(t, fake)

			var got oauthAppRegistrationModel
			if op == "create" {
				resp := &resource.CreateResponse{State: oauthAppRegistrationValueEmptyState(t)}
				r.Create(context.Background(), resource.CreateRequest{Plan: oauthAppRegistrationTestPlanOf(t, oauthAppRegistrationValuePlan())}, resp)
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				got = oauthAppRegistrationTestModel(t, resp.State)
			} else {
				plan := oauthAppRegistrationTestUpdatePlan(t, "app")
				for _, f := range oauthAppRegistrationValueFields() {
					f.plan(&plan, types.StringValue(f.value))
				}
				prior := oauthAppRegistrationTestState(t, oauthAppRegistrationTestPriorState(t))
				resp := &resource.UpdateResponse{State: prior}
				r.Update(context.Background(), resource.UpdateRequest{Plan: oauthAppRegistrationTestPlanOf(t, plan), State: prior}, resp)
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				got = oauthAppRegistrationTestModel(t, resp.State)
			}

			require.NotNil(t, sent)
			for _, f := range oauthAppRegistrationValueFields() {
				if assert.NotNil(t, f.sent(sent), "%s is sent", f.attribute) {
					assert.Equal(t, f.value, *f.sent(sent), "%s is sent in its own field", f.attribute)
				}
				assert.Equal(t, f.value, f.model(got).ValueString(), "%s in state", f.attribute)
			}
		})
	}
}

// A value the plan left unknown is taken from the service's answer, on a
// create and on an update (the case of a value the service holds or defaults).
func TestOAuthAppRegistration_ValueBearingAttributesTheServiceAnswersAreAdoptedIntoState(t *testing.T) {
	for _, op := range []string{"create", "update"} {
		t.Run(op, func(t *testing.T) {
			fake := &oauthAppRegistrationFake{
				create: func(oauthappregistration.CreateRegistrationArgs) (*delegatedauthorization.Registration, error) {
					return oauthAppRegistrationValueAnswer("app"), nil
				},
				update: func(oauthappregistration.UpdateRegistrationArgs) (*delegatedauthorization.Registration, error) {
					return oauthAppRegistrationValueAnswer("app"), nil
				},
			}
			r := oauthAppRegistrationTestResource(t, fake)

			var got oauthAppRegistrationModel
			if op == "create" {
				resp := &resource.CreateResponse{State: oauthAppRegistrationValueEmptyState(t)}
				r.Create(context.Background(), resource.CreateRequest{Plan: oauthAppRegistrationTestPlanOf(t, oauthAppRegistrationTestPlan())}, resp)
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				got = oauthAppRegistrationTestModel(t, resp.State)
			} else {
				plan := oauthAppRegistrationTestUpdatePlan(t, "app")
				for _, f := range oauthAppRegistrationValueFields() {
					f.plan(&plan, types.StringUnknown())
				}
				prior := oauthAppRegistrationTestState(t, oauthAppRegistrationTestPriorState(t))
				resp := &resource.UpdateResponse{State: prior}
				r.Update(context.Background(), resource.UpdateRequest{Plan: oauthAppRegistrationTestPlanOf(t, plan), State: prior}, resp)
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				got = oauthAppRegistrationTestModel(t, resp.State)
			}
			for _, f := range oauthAppRegistrationValueFields() {
				assert.Equal(t, f.value, f.model(got).ValueString(), "%s adopted from the answer", f.attribute)
			}
		})
	}
}

// Read carries every attribute from the service into state, each in its own
// field, whatever the prior state held.
func TestOAuthAppRegistration_ReadRoundTripsEveryValueBearingAttribute(t *testing.T) {
	r := oauthAppRegistrationTestResource(t, &oauthAppRegistrationFake{get: func(oauthappregistration.GetRegistrationArgs) (*delegatedauthorization.Registration, error) {
		return oauthAppRegistrationValueAnswer("app"), nil
	}})
	// The prior state holds nothing for them (as after an import).
	resp := oauthAppRegistrationTestRead(t, r, oauthAppRegistrationTestPriorState(t))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	got := oauthAppRegistrationTestModel(t, resp.State)
	for _, f := range oauthAppRegistrationValueFields() {
		assert.Equal(t, f.value, f.model(got).ValueString(), "%s read back", f.attribute)
	}
}
