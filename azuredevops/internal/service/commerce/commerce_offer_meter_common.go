// Package commerce holds the read-only Commerce data sources: the commerce
// package (offer meter catalogue and offer subscriptions), the meters and the
// offer subscription of one resource.
package commerce

import (
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/commerce"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// This file holds the offer meter helpers the three Commerce data sources
// share. Every name carries the commerceOffer prefix.

// commerceOfferClient resolves the aggregated client a data source was
// configured with, or reports why it could not.
func commerceOfferClient(req datasource.ConfigureRequest, d *diag.Diagnostics) *client.AggregatedClient {
	if req.ProviderData == nil {
		return nil
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		d.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return nil
	}
	return agg
}

// commerceOfferTime renders an API timestamp as RFC 3339, or null when absent.
func commerceOfferTime(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

// commerceOfferInt64 widens an optional int to a state value.
func commerceOfferInt64(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// commerceOfferEnum renders an optional string-typed enum.
func commerceOfferEnum[T ~string](v *T) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(string(*v))
}

// commerceOfferPlanModel is a named fixed quantity plan of an offer meter.
type commerceOfferPlanModel struct {
	IsPublic      types.Bool   `tfsdk:"is_public"`
	MeterID       types.Int64  `tfsdk:"meter_id"`
	OfferID       types.String `tfsdk:"offer_id"`
	OfferName     types.String `tfsdk:"offer_name"`
	PlanID        types.String `tfsdk:"plan_id"`
	PlanName      types.String `tfsdk:"plan_name"`
	PlanVersion   types.String `tfsdk:"plan_version"`
	Publisher     types.String `tfsdk:"publisher"`
	PublisherName types.String `tfsdk:"publisher_name"`
	Quantity      types.Int64  `tfsdk:"quantity"`
}

// commerceOfferMeterModel is an offer meter definition.
type commerceOfferMeterModel struct {
	MeterID                    types.Int64              `tfsdk:"meter_id"`
	PlatformMeterID            types.String             `tfsdk:"platform_meter_id"`
	GalleryID                  types.String             `tfsdk:"gallery_id"`
	Name                       types.String             `tfsdk:"name"`
	RenewalFrequency           types.String             `tfsdk:"renewal_frequency"`
	BillingMode                types.String             `tfsdk:"billing_mode"`
	Category                   types.String             `tfsdk:"category"`
	OfferScope                 types.String             `tfsdk:"offer_scope"`
	BillingState               types.String             `tfsdk:"billing_state"`
	Status                     types.String             `tfsdk:"status"`
	Unit                       types.String             `tfsdk:"unit"`
	AssignmentModel            types.String             `tfsdk:"assignment_model"`
	BillingStartDate           types.String             `tfsdk:"billing_start_date"`
	TrialDays                  types.Int64              `tfsdk:"trial_days"`
	PreviewGraceDays           types.Int64              `tfsdk:"preview_grace_days"`
	IncludedQuantity           types.Int64              `tfsdk:"included_quantity"`
	CurrentQuantity            types.Int64              `tfsdk:"current_quantity"`
	CommittedQuantity          types.Int64              `tfsdk:"committed_quantity"`
	MaximumQuantity            types.Int64              `tfsdk:"maximum_quantity"`
	AbsoluteMaximumQuantity    types.Int64              `tfsdk:"absolute_maximum_quantity"`
	TrialCycles                types.Int64              `tfsdk:"trial_cycles"`
	AutoAssignOnAccess         types.Bool               `tfsdk:"auto_assign_on_access"`
	BillingEntity              types.String             `tfsdk:"billing_entity"`
	MinimumRequiredAccessLevel types.String             `tfsdk:"minimum_required_access_level"`
	IncludedInLicenseLevel     types.String             `tfsdk:"included_in_license_level"`
	IsFirstParty               types.Bool               `tfsdk:"is_first_party"`
	FixedQuantityPlans         []commerceOfferPlanModel `tfsdk:"fixed_quantity_plans"`
}

// commerceOfferMeterAttributes is the schema of an offer meter definition,
// every attribute Computed.
func commerceOfferMeterAttributes() map[string]schema.Attribute {
	str := func(desc string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: desc} }
	num := func(desc string) schema.Attribute { return schema.Int64Attribute{Computed: true, Description: desc} }
	flag := func(desc string) schema.Attribute { return schema.BoolAttribute{Computed: true, Description: desc} }
	return map[string]schema.Attribute{
		"meter_id":                      num("Id of the meter."),
		"platform_meter_id":             str("Id that identifies the meter in the commerce platform."),
		"gallery_id":                    str("Gallery id of the offer."),
		"name":                          str("Name of the resource."),
		"renewal_frequency":             str("How often the meter renews, for example monthly."),
		"billing_mode":                  str("Billing mode of the resource."),
		"category":                      str("Category of the meter, for example extension."),
		"offer_scope":                   str("Scope of the offer, for example account."),
		"billing_state":                 str("State of the billing, for example paid."),
		"status":                        str("Status of the meter, for example active."),
		"unit":                          str("Measuring unit of the meter, for example Seat."),
		"assignment_model":              str("How users are assigned the resource: explicit or implicit."),
		"billing_start_date":            str("When billing starts (RFC 3339)."),
		"trial_days":                    num("Length of the trial in days."),
		"preview_grace_days":            num("Length of the preview grace period in days."),
		"included_quantity":             num("Quantity included for free."),
		"current_quantity":              num("Quantity in use."),
		"committed_quantity":            num("Quantity committed by the user."),
		"maximum_quantity":              num("Maximum quantity for the resource."),
		"absolute_maximum_quantity":     num("Absolute maximum quantity for the resource."),
		"trial_cycles":                  num("Number of trial cycles."),
		"auto_assign_on_access":         flag("Whether users are assigned this licence on first access."),
		"billing_entity":                str("Who bills the meter, for example selfManaged."),
		"minimum_required_access_level": str("Minimum access level a user needs for the meter."),
		"included_in_license_level":     str("Minimum licence level the offer is free for."),
		"is_first_party":                flag("Whether the meter is first party."),
		"fixed_quantity_plans": schema.ListNestedAttribute{
			Computed:    true,
			Description: "Named plans that vary only in the number of users they include; empty when the meter has none.",
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"is_public":      flag("Whether the plan is visible to all users."),
				"meter_id":       num("Id of the meter the plan belongs to."),
				"offer_id":       str("Offer id as defined by the publisher."),
				"offer_name":     str("Offer name as defined by the publisher."),
				"plan_id":        str("Id of the plan."),
				"plan_name":      str("Plan name as defined by the publisher."),
				"plan_version":   str("Version of the plan."),
				"publisher":      str("Publisher of the plan."),
				"publisher_name": str("Name of the publisher."),
				"quantity":       num("Number of users the plan includes."),
			}},
		},
	}
}

// commerceOfferMeterFlatten maps an API offer meter to the state model.
func commerceOfferMeterFlatten(in *commerce.OfferMeter) commerceOfferMeterModel {
	out := commerceOfferMeterModel{
		MeterID:                    commerceOfferInt64(in.MeterId),
		GalleryID:                  types.StringPointerValue(in.GalleryId),
		Name:                       types.StringPointerValue(in.Name),
		RenewalFrequency:           commerceOfferEnum(in.RenewalFrequency),
		BillingMode:                commerceOfferEnum(in.BillingMode),
		Category:                   commerceOfferEnum(in.Category),
		OfferScope:                 commerceOfferEnum(in.OfferScope),
		BillingState:               commerceOfferEnum(in.BillingState),
		Status:                     commerceOfferEnum(in.Status),
		Unit:                       types.StringPointerValue(in.Unit),
		AssignmentModel:            commerceOfferEnum(in.AssignmentModel),
		BillingStartDate:           commerceOfferTime(in.BillingStartDate),
		IncludedQuantity:           commerceOfferInt64(in.IncludedQuantity),
		CurrentQuantity:            commerceOfferInt64(in.CurrentQuantity),
		CommittedQuantity:          commerceOfferInt64(in.CommittedQuantity),
		MaximumQuantity:            commerceOfferInt64(in.MaximumQuantity),
		AbsoluteMaximumQuantity:    commerceOfferInt64(in.AbsoluteMaximumQuantity),
		TrialCycles:                commerceOfferInt64(in.TrialCycles),
		AutoAssignOnAccess:         types.BoolPointerValue(in.AutoAssignOnAccess),
		BillingEntity:              commerceOfferEnum(in.BillingEntity),
		MinimumRequiredAccessLevel: commerceOfferEnum(in.MinimumRequiredAccessLevel),
		IncludedInLicenseLevel:     commerceOfferEnum(in.IncludedInLicenseLevel),
		IsFirstParty:               types.BoolPointerValue(in.IsFirstParty),
		FixedQuantityPlans:         make([]commerceOfferPlanModel, 0),
		PlatformMeterID:            types.StringNull(),
		TrialDays:                  types.Int64Null(),
		PreviewGraceDays:           types.Int64Null(),
	}
	if in.PlatformMeterId != nil {
		out.PlatformMeterID = types.StringValue(in.PlatformMeterId.String())
	}
	if in.TrialDays != nil {
		out.TrialDays = types.Int64Value(int64(*in.TrialDays))
	}
	if in.PreviewGraceDays != nil {
		out.PreviewGraceDays = types.Int64Value(int64(*in.PreviewGraceDays))
	}
	if in.FixedQuantityPlans != nil {
		for _, p := range *in.FixedQuantityPlans {
			out.FixedQuantityPlans = append(out.FixedQuantityPlans, commerceOfferPlanModel{
				IsPublic:      types.BoolPointerValue(p.IsPublic),
				MeterID:       commerceOfferInt64(p.MeterId),
				OfferID:       types.StringPointerValue(p.OfferId),
				OfferName:     types.StringPointerValue(p.OfferName),
				PlanID:        types.StringPointerValue(p.PlanId),
				PlanName:      types.StringPointerValue(p.PlanName),
				PlanVersion:   types.StringPointerValue(p.PlanVersion),
				Publisher:     types.StringPointerValue(p.Publisher),
				PublisherName: types.StringPointerValue(p.PublisherName),
				Quantity:      commerceOfferInt64(p.Quantity),
			})
		}
	}
	return out
}

// commerceOfferMeterListFlatten maps a list of API offer meters; nil is empty.
func commerceOfferMeterListFlatten(in *[]commerce.OfferMeter) []commerceOfferMeterModel {
	out := make([]commerceOfferMeterModel, 0)
	if in == nil {
		return out
	}
	for i := range *in {
		out = append(out, commerceOfferMeterFlatten(&(*in)[i]))
	}
	return out
}
