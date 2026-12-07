// Package licensing holds the read-only Licensing data sources: the licence
// (account entitlement) of one user, and the licences of the whole account.
package licensing

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/licensingreads"
)

// This file holds what the two account entitlement data sources share. Every
// name carries the licensingAccountEntitlement prefix.

// licensingAccountEntitlementClient resolves the aggregated client a data
// source was configured with, or reports why it could not.
func licensingAccountEntitlementClient(req datasource.ConfigureRequest, d *diag.Diagnostics) *client.AggregatedClient {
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

// licensingAccountEntitlementUserModel is the identity a licence belongs to.
type licensingAccountEntitlementUserModel struct {
	DisplayName types.String `tfsdk:"display_name"`
	UniqueName  types.String `tfsdk:"unique_name"`
	Descriptor  types.String `tfsdk:"descriptor"`
	ImageURL    types.String `tfsdk:"image_url"`
}

// licensingAccountEntitlementRightsModel is the computed rights of a user.
type licensingAccountEntitlementRightsModel struct {
	Level  types.String `tfsdk:"level"`
	Reason types.String `tfsdk:"reason"`
}

// licensingAccountEntitlementFields are the attributes of one licence, flat in
// the single entitlement data source and one list element in the plural one.
type licensingAccountEntitlementFields struct {
	UserID               types.String                            `tfsdk:"user_id"`
	AccountID            types.String                            `tfsdk:"account_id"`
	License              types.String                            `tfsdk:"license"`
	AssignmentSource     types.String                            `tfsdk:"assignment_source"`
	Origin               types.String                            `tfsdk:"origin"`
	Status               types.String                            `tfsdk:"status"`
	AssignmentDate       types.String                            `tfsdk:"assignment_date"`
	LastAccessedDate     types.String                            `tfsdk:"last_accessed_date"`
	DateCreated          types.String                            `tfsdk:"date_created"`
	LastUpdated          types.String                            `tfsdk:"last_updated"`
	ExternalLastSyncDate types.String                            `tfsdk:"external_last_sync_date"`
	User                 *licensingAccountEntitlementUserModel   `tfsdk:"user"`
	Rights               *licensingAccountEntitlementRightsModel `tfsdk:"rights"`
}

// licensingAccountEntitlementComputedAttributes is the schema of one licence,
// every attribute Computed. The caller adds user_id with its own mode.
func licensingAccountEntitlementComputedAttributes() map[string]schema.Attribute {
	str := func(desc string) schema.Attribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	return map[string]schema.Attribute{
		"account_id":              str("Id of the account the licence belongs to."),
		"license":                 str("The licence, for example Account-Express."),
		"assignment_source":       str("How the licence was assigned, for example unknown or groupRule."),
		"origin":                  str("The licensing origin, for example none."),
		"status":                  str("Status of the user in the account, for example active or pending."),
		"assignment_date":         str("When the licence was assigned (RFC 3339)."),
		"last_accessed_date":      str("When the user last signed in to the account (RFC 3339); 0001-01-01 when never."),
		"date_created":            str("When the user was created in the account (RFC 3339)."),
		"last_updated":            str("When the licence last changed (RFC 3339)."),
		"external_last_sync_date": str("When the licence was last synced from an external source (RFC 3339); 0001-01-01 when never."),
		"user": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The identity the licence belongs to.",
			Attributes: map[string]schema.Attribute{
				"display_name": str("Display name of the user."),
				"unique_name":  str("Sign-in name of the user."),
				"descriptor":   str("Subject descriptor of the user."),
				"image_url":    str("Url of the user's avatar."),
			},
		},
		"rights": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The computed rights of the user in the account. The service returns them for the calling identity only.",
			Attributes: map[string]schema.Attribute{
				"level":  str("The service level, for example express."),
				"reason": str("Why the user has that level."),
			},
		},
	}
}

// licensingAccountEntitlementFlatten maps the API licence to the state model.
func licensingAccountEntitlementFlatten(in *licensingreads.AccountEntitlement) licensingAccountEntitlementFields {
	out := licensingAccountEntitlementFields{
		AccountID:            licensingAccountEntitlementUUID(in.AccountId),
		UserID:               licensingAccountEntitlementUUID(in.UserId),
		License:              types.StringPointerValue(in.License),
		AssignmentSource:     types.StringPointerValue(in.AssignmentSource),
		Origin:               types.StringPointerValue(in.Origin),
		Status:               types.StringPointerValue(in.Status),
		AssignmentDate:       types.StringPointerValue(in.AssignmentDate),
		LastAccessedDate:     types.StringPointerValue(in.LastAccessedDate),
		DateCreated:          types.StringPointerValue(in.DateCreated),
		LastUpdated:          types.StringPointerValue(in.LastUpdated),
		ExternalLastSyncDate: types.StringPointerValue(in.ExternalLastSyncDate),
	}
	if in.User != nil {
		out.User = &licensingAccountEntitlementUserModel{
			DisplayName: types.StringPointerValue(in.User.DisplayName),
			UniqueName:  types.StringPointerValue(in.User.UniqueName),
			Descriptor:  types.StringPointerValue(in.User.Descriptor),
			ImageURL:    types.StringPointerValue(in.User.ImageUrl),
		}
	}
	if in.Rights != nil {
		out.Rights = &licensingAccountEntitlementRightsModel{
			Level:  types.StringPointerValue(in.Rights.Level),
			Reason: types.StringPointerValue(in.Rights.Reason),
		}
	}
	return out
}

// licensingAccountEntitlementUUID renders an optional id, null when absent.
func licensingAccountEntitlementUUID(id *uuid.UUID) types.String {
	if id == nil {
		return types.StringNull()
	}
	return types.StringValue(id.String())
}
