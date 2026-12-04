//go:build all || data_commerce_package || data_commerce_offer_meters || data_commerce_offer_subscription

package commerce

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/commerce"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

// commerceOfferTestConfig builds the Terraform config a data source receives
// from a model holding only the practitioner's inputs.
func commerceOfferTestConfig(t *testing.T, ds datasource.DataSource, input any) tfsdk.Config {
	t.Helper()
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "schema diagnostics: %v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(ctx).HasError(), "%v", schemaResp.Schema.ValidateImplementation(ctx))

	state := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}
	require.False(t, state.Set(ctx, input).HasError())
	return tfsdk.Config{Schema: schemaResp.Schema, Raw: state.Raw}
}

// commerceOfferTestRead configures the data source with clients, reads it with
// the given input model and decodes the resulting state into output.
func commerceOfferTestRead(t *testing.T, ds datasource.DataSource, clients *client.AggregatedClient, input, output any) datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	config := commerceOfferTestConfig(t, ds, input)

	var configureResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: clients}, &configureResp)
	require.False(t, configureResp.Diagnostics.HasError(), "configure diagnostics: %v", configureResp.Diagnostics)

	resp := datasource.ReadResponse{
		State: tfsdk.State{Schema: config.Schema, Raw: tftypes.NewValue(config.Schema.Type().TerraformType(ctx), nil)},
	}
	ds.Read(ctx, datasource.ReadRequest{Config: config}, &resp)
	if !resp.Diagnostics.HasError() && output != nil {
		require.False(t, resp.State.Get(ctx, output).HasError())
	}
	return resp
}

// commerceOfferTestConfigure checks that Configure accepts the aggregated
// client and rejects any other provider data.
func commerceOfferTestConfigure(t *testing.T, ds datasource.DataSourceWithConfigure) {
	t.Helper()
	ctx := context.Background()

	var nilResp datasource.ConfigureResponse
	ds.Configure(ctx, datasource.ConfigureRequest{ProviderData: nil}, &nilResp)
	require.False(t, nilResp.Diagnostics.HasError(), "nil provider data is the pre-configure call")

	var wrongResp datasource.ConfigureResponse
	ds.Configure(ctx, datasource.ConfigureRequest{ProviderData: "not a client"}, &wrongResp)
	require.True(t, wrongResp.Diagnostics.HasError(), "unexpected provider data must be reported")
}

func commerceOfferTestStr(s string) *string { return &s }
func commerceOfferTestInt(i int) *int       { return &i }
func commerceOfferTestBool(b bool) *bool    { return &b }

func commerceOfferTestTime(year int) *azuredevops.Time {
	return &azuredevops.Time{Time: time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)}
}

// commerceOfferTestMeter is a fully populated API offer meter.
func commerceOfferTestMeter(name string) commerce.OfferMeter {
	platform := uuid.MustParse("daf52501-330a-4a7a-a88a-cf85ed40988f")
	trial, grace := byte(30), byte(7)
	renewal := commerce.MeterRenewalFrequecy("monthly")
	billingMode := commerce.ResourceBillingMode("committment") //nolint:misspell // the API spells it so
	category := commerce.MeterCategory("extension")
	scope := commerce.OfferScope("account")
	billingState := commerce.MeterBillingState("paid")
	status := commerce.MeterState("active")
	assignment := commerce.OfferMeterAssignmentModel("explicit")
	entity := commerce.BillingProvider("selfManaged")
	access := commerce.MinimumRequiredServiceLevel("express")
	included := commerce.MinimumRequiredServiceLevel("none")
	return commerce.OfferMeter{
		MeterId:                    commerceOfferTestInt(21),
		PlatformMeterId:            &platform,
		GalleryId:                  commerceOfferTestStr("ms.feed"),
		Name:                       &name,
		RenewalFrequency:           &renewal,
		BillingMode:                &billingMode,
		Category:                   &category,
		OfferScope:                 &scope,
		BillingState:               &billingState,
		Status:                     &status,
		Unit:                       commerceOfferTestStr("Seat"),
		AssignmentModel:            &assignment,
		BillingStartDate:           commerceOfferTestTime(2017),
		TrialDays:                  &trial,
		PreviewGraceDays:           &grace,
		IncludedQuantity:           commerceOfferTestInt(5),
		CurrentQuantity:            commerceOfferTestInt(4),
		CommittedQuantity:          commerceOfferTestInt(3),
		MaximumQuantity:            commerceOfferTestInt(10005),
		AbsoluteMaximumQuantity:    commerceOfferTestInt(2147483647),
		TrialCycles:                commerceOfferTestInt(2),
		AutoAssignOnAccess:         commerceOfferTestBool(true),
		BillingEntity:              &entity,
		MinimumRequiredAccessLevel: &access,
		IncludedInLicenseLevel:     &included,
		IsFirstParty:               commerceOfferTestBool(true),
		FixedQuantityPlans: &[]commerce.AzureOfferPlanDefinition{{
			IsPublic:      commerceOfferTestBool(true),
			MeterId:       commerceOfferTestInt(21),
			OfferId:       commerceOfferTestStr("offer"),
			OfferName:     commerceOfferTestStr("Offer"),
			PlanId:        commerceOfferTestStr("pub:offer:plan"),
			PlanName:      commerceOfferTestStr("Plan"),
			PlanVersion:   commerceOfferTestStr("1.0"),
			Publisher:     commerceOfferTestStr("pub"),
			PublisherName: commerceOfferTestStr("Publisher"),
			Quantity:      commerceOfferTestInt(25),
		}},
	}
}

// commerceOfferTestSubscription is a fully populated API offer subscription.
func commerceOfferTestSubscription(name string) commerce.OfferSubscription {
	meter := commerceOfferTestMeter(name)
	subscription := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	azureSubscription := uuid.MustParse("44444444-4444-4444-4444-444444444444")
	group := commerce.ResourceRenewalGroup("monthly")
	reason := commerce.ResourceStatusReason("none")
	state := commerce.SubscriptionStatus("active")
	return commerce.OfferSubscription{
		OfferMeter:                 &meter,
		OfferSubscriptionId:        &subscription,
		RenewalGroup:               &group,
		CommittedQuantity:          commerceOfferTestInt(5),
		IncludedQuantity:           commerceOfferTestInt(6),
		MaximumQuantity:            commerceOfferTestInt(7),
		IsUseable:                  commerceOfferTestBool(true),
		IsPaidBillingEnabled:       commerceOfferTestBool(false),
		DisabledReason:             &reason,
		DisabledResourceActionLink: commerceOfferTestStr("https://example.invalid/fix"),
		ResetDate:                  commerceOfferTestTime(2027),
		AzureSubscriptionId:        &azureSubscription,
		AzureSubscriptionName:      commerceOfferTestStr("Fabrikam sub"),
		AzureSubscriptionState:     &state,
		IsTrialOrPreview:           commerceOfferTestBool(true),
		IsPreview:                  commerceOfferTestBool(false),
		IsPurchaseCanceled:         commerceOfferTestBool(false),
		IsPurchasedDuringTrial:     commerceOfferTestBool(true),
		TrialExpiryDate:            commerceOfferTestTime(2026),
		StartDate:                  commerceOfferTestTime(2025),
		AutoAssignOnAccess:         commerceOfferTestBool(true),
	}
}

// commerceOfferTestAssertMeter asserts the state of commerceOfferTestMeter.
func commerceOfferTestAssertMeter(t *testing.T, name string, m commerceOfferMeterModel) {
	t.Helper()
	require := require.New(t)
	require.Equal(int64(21), m.MeterID.ValueInt64())
	require.Equal("daf52501-330a-4a7a-a88a-cf85ed40988f", m.PlatformMeterID.ValueString())
	require.Equal("ms.feed", m.GalleryID.ValueString())
	require.Equal(name, m.Name.ValueString())
	require.Equal("monthly", m.RenewalFrequency.ValueString())
	require.Equal("committment", m.BillingMode.ValueString()) //nolint:misspell // the API spells it so
	require.Equal("extension", m.Category.ValueString())
	require.Equal("account", m.OfferScope.ValueString())
	require.Equal("paid", m.BillingState.ValueString())
	require.Equal("active", m.Status.ValueString())
	require.Equal("Seat", m.Unit.ValueString())
	require.Equal("explicit", m.AssignmentModel.ValueString())
	require.Equal("2017-01-01T00:00:00Z", m.BillingStartDate.ValueString())
	require.Equal(int64(30), m.TrialDays.ValueInt64())
	require.Equal(int64(7), m.PreviewGraceDays.ValueInt64())
	require.Equal(int64(5), m.IncludedQuantity.ValueInt64())
	require.Equal(int64(4), m.CurrentQuantity.ValueInt64())
	require.Equal(int64(3), m.CommittedQuantity.ValueInt64())
	require.Equal(int64(10005), m.MaximumQuantity.ValueInt64())
	require.Equal(int64(2147483647), m.AbsoluteMaximumQuantity.ValueInt64())
	require.Equal(int64(2), m.TrialCycles.ValueInt64())
	require.True(m.AutoAssignOnAccess.ValueBool())
	require.Equal("selfManaged", m.BillingEntity.ValueString())
	require.Equal("express", m.MinimumRequiredAccessLevel.ValueString())
	require.Equal("none", m.IncludedInLicenseLevel.ValueString())
	require.True(m.IsFirstParty.ValueBool())
	require.Len(m.FixedQuantityPlans, 1)
	plan := m.FixedQuantityPlans[0]
	require.True(plan.IsPublic.ValueBool())
	require.Equal(int64(21), plan.MeterID.ValueInt64())
	require.Equal("pub:offer:plan", plan.PlanID.ValueString())
	require.Equal("Publisher", plan.PublisherName.ValueString())
	require.Equal(int64(25), plan.Quantity.ValueInt64())
}

// commerceOfferTestAssertSubscription asserts the state of commerceOfferTestSubscription.
func commerceOfferTestAssertSubscription(t *testing.T, name string, s commerceOfferSubscriptionFields) {
	t.Helper()
	require := require.New(t)
	require.NotNil(s.OfferMeter)
	commerceOfferTestAssertMeter(t, name, *s.OfferMeter)
	require.Equal("33333333-3333-3333-3333-333333333333", s.OfferSubscriptionID.ValueString())
	require.Equal("monthly", s.RenewalGroup.ValueString())
	require.Equal(int64(5), s.CommittedQuantity.ValueInt64())
	require.Equal(int64(6), s.IncludedQuantity.ValueInt64())
	require.Equal(int64(7), s.MaximumQuantity.ValueInt64())
	require.True(s.IsUseable.ValueBool())
	require.False(s.IsPaidBillingEnabled.ValueBool())
	require.False(s.IsPaidBillingEnabled.IsNull())
	require.Equal("none", s.DisabledReason.ValueString())
	require.Equal("https://example.invalid/fix", s.DisabledResourceActionLink.ValueString())
	require.Equal("2027-01-01T00:00:00Z", s.ResetDate.ValueString())
	require.Equal("44444444-4444-4444-4444-444444444444", s.AzureSubscriptionID.ValueString())
	require.Equal("Fabrikam sub", s.AzureSubscriptionName.ValueString())
	require.Equal("active", s.AzureSubscriptionState.ValueString())
	require.True(s.IsTrialOrPreview.ValueBool())
	require.False(s.IsPreview.ValueBool())
	require.False(s.IsPurchaseCanceled.ValueBool())
	require.True(s.IsPurchasedDuringTrial.ValueBool())
	require.Equal("2026-01-01T00:00:00Z", s.TrialExpiryDate.ValueString())
	require.Equal("2025-01-01T00:00:00Z", s.StartDate.ValueString())
	require.True(s.AutoAssignOnAccess.ValueBool())
}

// commerceOfferTestEmptySubscription is an offer subscription the service filled with nothing.
var commerceOfferTestEmptySubscription = commerce.OfferSubscription{}
