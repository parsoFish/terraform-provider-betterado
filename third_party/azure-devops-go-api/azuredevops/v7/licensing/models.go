// --------------------------------------------------------------------------------------------
// Copyright (c) Microsoft Corporation. All rights reserved.
// Licensed under the MIT License.
// --------------------------------------------------------------------------------------------
// Generated file, DO NOT EDIT
// Changes may cause incorrect behavior and will be lost if the code is regenerated.
// --------------------------------------------------------------------------------------------

package licensing

import (
	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/accounts"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/commerce"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
)

// License assigned to a user
type AccessLevel struct {
	// Type of Account License (e.g. Express, Stakeholder etc.)
	AccountLicenseType *AccountLicenseType `json:"accountLicenseType,omitempty"`
	// Assignment Source of the License (e.g. Group, Unknown etc.
	AssignmentSource *AssignmentSource `json:"assignmentSource,omitempty"`
	// Display name of the License
	LicenseDisplayName *string `json:"licenseDisplayName,omitempty"`
	// Licensing Source (e.g. Account. MSDN etc.)
	LicensingSource *LicensingSource `json:"licensingSource,omitempty"`
	// Type of GitHub License (only Enterprise for now)
	GitHubLicenseType *GitHubLicenseType `json:"gitHubLicenseType,omitempty"`
	// Type of MSDN License (e.g. Visual Studio Professional, Visual Studio Enterprise etc.)
	MsdnLicenseType *MsdnLicenseType `json:"msdnLicenseType,omitempty"`
	// User status in the account
	Status *accounts.AccountUserStatus `json:"status,omitempty"`
	// Status message.
	StatusMessage *string `json:"statusMessage,omitempty"`
}

// Represents a license granted to a user in an account
type AccountEntitlement struct {
	// Gets or sets the id of the account to which the license belongs
	AccountId *uuid.UUID `json:"accountId,omitempty"`
	// Gets or sets the date the license was assigned
	AssignmentDate *azuredevops.Time `json:"assignmentDate,omitempty"`
	// Assignment Source
	AssignmentSource *AssignmentSource `json:"assignmentSource,omitempty"`
	// Gets or sets the creation date of the user in this account
	DateCreated *azuredevops.Time `json:"dateCreated,omitempty"`
	// Date the entitlement was last synchronised from an external source (Entra ID, MSDN)
	ExternalLastSyncDate *azuredevops.Time `json:"externalLastSyncDate,omitempty"`
	// Gets or sets the date of the user last sign-in to this account
	LastAccessedDate *azuredevops.Time `json:"lastAccessedDate,omitempty"`
	// Date the entitlement was last changed
	LastUpdated *azuredevops.Time `json:"lastUpdated,omitempty"`
	// The license as the service names it, "<source>-<type>" (for example "Account-Express").
	// The service serialises a License as this string, not as an object.
	License *string `json:"license,omitempty"`
	// Licensing origin
	Origin *LicensingOrigin `json:"origin,omitempty"`
	// The computed rights of this user in the account.
	Rights *AccountRights `json:"rights,omitempty"`
	// The status of the user in the account
	Status *accounts.AccountUserStatus `json:"status,omitempty"`
	// Identity information of the user to which the license belongs
	User *webapi.IdentityRef `json:"user,omitempty"`
	// Gets the id of the user to which the license belongs
	UserId *uuid.UUID `json:"userId,omitempty"`
}

// A page of account entitlements, as returned by the entitlements search.
type AccountEntitlementSearchResult struct {
	// Token for the next page; absent on the last page.
	ContinuationToken   *string               `json:"continuationToken,omitempty"`
	AccountEntitlements *[]AccountEntitlement `json:"accountEntitlements,omitempty"`
}

// Model for updating an AccountEntitlement for a user, used for the Web API
type AccountEntitlementUpdateModel struct {
	// Gets or sets the license for the entitlement, as "<source>-<type>" (for example "Account-Express")
	License *string `json:"license,omitempty"`
}

// Represents an Account license
type AccountLicense struct {
	// Gets the source of the license
	Source *LicensingSource `json:"source,omitempty"`
	// Gets the license type for the license
	License *AccountLicenseType `json:"license,omitempty"`
}

type AccountLicenseExtensionUsage struct {
	ExtensionId            *string                               `json:"extensionId,omitempty"`
	ExtensionName          *string                               `json:"extensionName,omitempty"`
	IncludedQuantity       *int                                  `json:"includedQuantity,omitempty"`
	IsTrial                *bool                                 `json:"isTrial,omitempty"`
	MinimumLicenseRequired *commerce.MinimumRequiredServiceLevel `json:"minimumLicenseRequired,omitempty"`
	MsdnUsedCount          *int                                  `json:"msdnUsedCount,omitempty"`
	ProvisionedCount       *int                                  `json:"provisionedCount,omitempty"`
	RemainingTrialDays     *int                                  `json:"remainingTrialDays,omitempty"`
	TrialExpiryDate        *azuredevops.Time                     `json:"trialExpiryDate,omitempty"`
	UsedCount              *int                                  `json:"usedCount,omitempty"`
}

// Usage of one license, as returned by the licensing usage route.
type AccountLicenseUsage struct {
	// Number of licenses that are disabled
	DisabledCount *int `json:"disabledCount,omitempty"`
	// The license this row counts
	License *AccountUserLicense `json:"license,omitempty"`
	// Number of licenses held by MSDN subscribers whose subscription has expired
	MsdnExpiredCount *int `json:"msdnExpiredCount,omitempty"`
	// Number of licenses provisioned but not yet in use
	PendingProvisionedCount *int `json:"pendingProvisionedCount,omitempty"`
	// Number of licenses provisioned
	ProvisionedCount *int `json:"provisionedCount,omitempty"`
	// Number of licenses in use
	UsedCount *int `json:"usedCount,omitempty"`
}

type AccountLicenseType string

type accountLicenseTypeValuesType struct {
	None         AccountLicenseType
	EarlyAdopter AccountLicenseType
	Express      AccountLicenseType
	Professional AccountLicenseType
	Advanced     AccountLicenseType
	Stakeholder  AccountLicenseType
}

var AccountLicenseTypeValues = accountLicenseTypeValuesType{
	None:         "none",
	EarlyAdopter: "earlyAdopter",
	Express:      "express",
	Professional: "professional",
	Advanced:     "advanced",
	Stakeholder:  "stakeholder",
}

type AccountRights struct {
	Level  *VisualStudioOnlineServiceLevel `json:"level,omitempty"`
	Reason *string                         `json:"reason,omitempty"`
}

type AccountUserLicense struct {
	License *int             `json:"license,omitempty"`
	Source  *LicensingSource `json:"source,omitempty"`
}

type AssignmentSource string

type assignmentSourceValuesType struct {
	None      AssignmentSource
	Unknown   AssignmentSource
	GroupRule AssignmentSource
}

var AssignmentSourceValues = assignmentSourceValuesType{
	None:      "none",
	Unknown:   "unknown",
	GroupRule: "groupRule",
}

type AutoLicense struct {
	// Gets the source of the license
	Source *LicensingSource `json:"source,omitempty"`
}

type ClientRightsContainer struct {
	CertificateBytes *[]byte `json:"certificateBytes,omitempty"`
	Token            *string `json:"token,omitempty"`
}

// How an extension is assigned to one user, as returned per user by the extension status route.
type ExtensionAssignmentDetails struct {
	// Whether the extension is assigned to the user (for example "assigned", "notAssigned")
	AssignmentStatus *string `json:"assignmentStatus,omitempty"`
	// Name of the collection the assignment comes from, when it comes from another one
	SourceCollectionName *string `json:"sourceCollectionName,omitempty"`
}

// Model for assigning an extension to users, used for the Web API
type ExtensionAssignment struct {
	// Gets or sets the extension ID to assign.
	ExtensionGalleryId *string `json:"extensionGalleryId,omitempty"`
	// Set to true if this a auto assignment scenario.
	IsAutoAssignment *bool `json:"isAutoAssignment,omitempty"`
	// Gets or sets the licensing source.
	LicensingSource *LicensingSource `json:"licensingSource,omitempty"`
	// Gets or sets the user IDs to assign the extension to.
	UserIds *[]uuid.UUID `json:"userIds,omitempty"`
}

// The outcome of assigning or revoking an extension for one user.
type ExtensionOperationResult struct {
	// Account the operation ran in.
	AccountId *uuid.UUID `json:"accountId,omitempty"`
	// Gallery id of the extension.
	ExtensionId *string `json:"extensionId,omitempty"`
	// Message of the service, set when the operation did not succeed outright.
	Message *string `json:"message,omitempty"`
	// What was done: assign or revoke.
	Operation *string `json:"operation,omitempty"`
	// How it went: success, warning or error.
	Result *string `json:"result,omitempty"`
	// The user the operation was for.
	UserId *uuid.UUID `json:"userId,omitempty"`
}

// Model for assigning an extension to users, used for the Web API
type ExtensionSource struct {
	// Assignment Source
	AssignmentSource *AssignmentSource `json:"assignmentSource,omitempty"`
	// extension Identifier
	ExtensionGalleryId *string `json:"extensionGalleryId,omitempty"`
	// The licensing source of the extension. Account, Msdn, etc.
	LicensingSource *LicensingSource `json:"licensingSource,omitempty"`
}

// Type of GitHub License (only Enterprise for now). To use the GitHubLicenseType, LicensingSource should be defined as 'gitHub' in the request body.
type GitHubLicenseType string

type gitHubLicenseTypeValuesType struct {
	None       GitHubLicenseType
	Enterprise GitHubLicenseType
}

var GitHubLicenseTypeValues = gitHubLicenseTypeValuesType{
	None:       "none",
	Enterprise: "enterprise",
}

// The base class for a specific license source and license
type License struct {
	// Gets the source of the license
	Source *LicensingSource `json:"source,omitempty"`
}

type LicensingOrigin string

type licensingOriginValuesType struct {
	None                     LicensingOrigin
	OnDemandPrivateProject   LicensingOrigin
	OnDemandPublicProject    LicensingOrigin
	UserHubInvitation        LicensingOrigin
	PrivateProjectInvitation LicensingOrigin
	PublicProjectInvitation  LicensingOrigin
}

var LicensingOriginValues = licensingOriginValuesType{
	None:                     "none",
	OnDemandPrivateProject:   "onDemandPrivateProject",
	OnDemandPublicProject:    "onDemandPublicProject",
	UserHubInvitation:        "userHubInvitation",
	PrivateProjectInvitation: "privateProjectInvitation",
	PublicProjectInvitation:  "publicProjectInvitation",
}

// [Flags]
type LicensingSettingsSelectProperty string

type licensingSettingsSelectPropertyValuesType struct {
	DefaultAccessLevel LicensingSettingsSelectProperty
	AccessLevelOptions LicensingSettingsSelectProperty
	All                LicensingSettingsSelectProperty
}

var LicensingSettingsSelectPropertyValues = licensingSettingsSelectPropertyValuesType{
	DefaultAccessLevel: "defaultAccessLevel",
	AccessLevelOptions: "accessLevelOptions",
	All:                "all",
}

type LicensingSource string

type licensingSourceValuesType struct {
	None    LicensingSource
	Account LicensingSource
	Msdn    LicensingSource
	Profile LicensingSource
	Auto    LicensingSource
	Trial   LicensingSource
	GitHub  LicensingSource
}

var LicensingSourceValues = licensingSourceValuesType{
	None:    "none",
	Account: "account",
	Msdn:    "msdn",
	Profile: "profile",
	Auto:    "auto",
	Trial:   "trial",
	GitHub:  "gitHub",
}

// Represents an Msdn license
type MsdnLicense struct {
	// Gets the source of the license
	Source *LicensingSource `json:"source,omitempty"`
	// Gets the license type for the license
	License *MsdnLicenseType `json:"license,omitempty"`
}

type MsdnLicenseType string

type msdnLicenseTypeValuesType struct {
	None             MsdnLicenseType
	Eligible         MsdnLicenseType
	Professional     MsdnLicenseType
	Platforms        MsdnLicenseType
	TestProfessional MsdnLicenseType
	Premium          MsdnLicenseType
	Ultimate         MsdnLicenseType
	Enterprise       MsdnLicenseType
}

var MsdnLicenseTypeValues = msdnLicenseTypeValuesType{
	None:             "none",
	Eligible:         "eligible",
	Professional:     "professional",
	Platforms:        "platforms",
	TestProfessional: "testProfessional",
	Premium:          "premium",
	Ultimate:         "ultimate",
	Enterprise:       "enterprise",
}

type NoLicense struct {
	// Gets the source of the license
	Source *LicensingSource `json:"source,omitempty"`
}

type VisualStudioOnlineServiceLevel string

type visualStudioOnlineServiceLevelValuesType struct {
	None         VisualStudioOnlineServiceLevel
	Express      VisualStudioOnlineServiceLevel
	Advanced     VisualStudioOnlineServiceLevel
	AdvancedPlus VisualStudioOnlineServiceLevel
	Stakeholder  VisualStudioOnlineServiceLevel
}

var VisualStudioOnlineServiceLevelValues = visualStudioOnlineServiceLevelValuesType{
	// No service rights. The user cannot access the account
	None: "none",
	// Default or minimum service level
	Express: "express",
	// Premium service level - either by purchasing on the Azure portal or by purchasing the appropriate MSDN subscription
	Advanced: "advanced",
	// Only available to a specific set of MSDN Subscribers
	AdvancedPlus: "advancedPlus",
	// Stakeholder service level
	Stakeholder: "stakeholder",
}
