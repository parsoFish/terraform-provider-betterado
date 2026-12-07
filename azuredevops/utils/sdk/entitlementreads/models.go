package entitlementreads

import "encoding/json"

// AccessLevel is a licence: its source, the licence type and its status. It is
// the shape of an entitlement's accessLevel, of a summary's default and
// available access levels, and of a group option.
type AccessLevel struct {
	AccountLicenseType *string `json:"accountLicenseType,omitempty"`
	AssignmentSource   *string `json:"assignmentSource,omitempty"`
	GitHubLicenseType  *string `json:"gitHubLicenseType,omitempty"`
	LicenseDisplayName *string `json:"licenseDisplayName,omitempty"`
	LicensingSource    *string `json:"licensingSource,omitempty"`
	MsdnLicenseType    *string `json:"msdnLicenseType,omitempty"`
	Status             *string `json:"status,omitempty"`
	StatusMessage      *string `json:"statusMessage,omitempty"`
}

// GraphMember is the user or service principal an entitlement belongs to. The
// _links and url members are not modelled.
type GraphMember struct {
	Descriptor        *string `json:"descriptor,omitempty"`
	DirectoryAlias    *string `json:"directoryAlias,omitempty"`
	DisplayName       *string `json:"displayName,omitempty"`
	Domain            *string `json:"domain,omitempty"`
	IsDeletedInOrigin *bool   `json:"isDeletedInOrigin,omitempty"`
	MailAddress       *string `json:"mailAddress,omitempty"`
	MetaType          *string `json:"metaType,omitempty"`
	Origin            *string `json:"origin,omitempty"`
	OriginId          *string `json:"originId,omitempty"`
	PrincipalName     *string `json:"principalName,omitempty"`
	SubjectKind       *string `json:"subjectKind,omitempty"`
}

// Group is a project group (Project Readers, Project Contributors, ...).
type Group struct {
	DisplayName *string `json:"displayName,omitempty"`
	GroupType   *string `json:"groupType,omitempty"`
}

// Ref names a project or a team.
type Ref struct {
	Id   *string `json:"id,omitempty"`
	Name *string `json:"name,omitempty"`
}

// ProjectEntitlement places a member in a project group.
type ProjectEntitlement struct {
	AssignmentSource           *string `json:"assignmentSource,omitempty"`
	Group                      *Group  `json:"group,omitempty"`
	ProjectPermissionInherited *string `json:"projectPermissionInherited,omitempty"`
	ProjectRef                 *Ref    `json:"projectRef,omitempty"`
	TeamRefs                   *[]Ref  `json:"teamRefs,omitempty"`
}

// GroupAssignment is a group entitlement a member's licence comes from.
type GroupAssignment struct {
	Group       *GraphMember `json:"group,omitempty"`
	Id          *string      `json:"id,omitempty"`
	LicenseRule *AccessLevel `json:"licenseRule,omitempty"`
}

// Extension is an extension assigned to a user.
type Extension struct {
	AssignmentSource *string `json:"assignmentSource,omitempty"`
	Id               *string `json:"id,omitempty"`
	Name             *string `json:"name,omitempty"`
	Source           *string `json:"source,omitempty"`
}

// Entitlement is one row of an entitlement search. The user search names the
// member "user" and the member search names it "member"; both are decoded and
// Subject returns whichever is set. Dates stay as the service sends them (it
// answers 0001-01-01T00:00:00Z for "never").
type Entitlement struct {
	AccessLevel         *AccessLevel          `json:"accessLevel,omitempty"`
	DateCreated         *string               `json:"dateCreated,omitempty"`
	Extensions          *[]Extension          `json:"extensions,omitempty"`
	GroupAssignments    *[]GroupAssignment    `json:"groupAssignments,omitempty"`
	Id                  *string               `json:"id,omitempty"`
	LastAccessedDate    *string               `json:"lastAccessedDate,omitempty"`
	Member              *GraphMember          `json:"member,omitempty"`
	ProjectEntitlements *[]ProjectEntitlement `json:"projectEntitlements,omitempty"`
	User                *GraphMember          `json:"user,omitempty"`
}

// Subject is the member the entitlement belongs to, or nil when the row names none.
func (e Entitlement) Subject() *GraphMember {
	if e.User != nil {
		return e.User
	}
	return e.Member
}

// EntitlementPage is one page of an entitlement search. The user search
// repeats its rows under both "members" and "items"; the member search sends
// "items" only. Rows returns the rows either way.
type EntitlementPage struct {
	ContinuationToken *string        `json:"continuationToken,omitempty"`
	Items             *[]Entitlement `json:"items,omitempty"`
	Members           *[]Entitlement `json:"members,omitempty"`
	TotalCount        *int           `json:"totalCount,omitempty"`
}

// Rows returns the entitlements of the page.
func (p EntitlementPage) Rows() []Entitlement {
	switch {
	case p.Items != nil:
		return *p.Items
	case p.Members != nil:
		return *p.Members
	default:
		return nil
	}
}

// LicenseSummary counts one licence in the organisation.
type LicenseSummary struct {
	AccountLicenseType        *string `json:"accountLicenseType,omitempty"`
	Assigned                  *int    `json:"assigned,omitempty"`
	Available                 *int    `json:"available,omitempty"`
	Disabled                  *int    `json:"disabled,omitempty"`
	GitHubLicenseType         *string `json:"gitHubLicenseType,omitempty"`
	IncludedQuantity          *int    `json:"includedQuantity,omitempty"`
	IsPurchasable             *bool   `json:"isPurchasable,omitempty"`
	LicenseName               *string `json:"licenseName,omitempty"`
	MsdnExpired               *int    `json:"msdnExpired,omitempty"`
	MsdnLicenseType           *string `json:"msdnLicenseType,omitempty"`
	Source                    *string `json:"source,omitempty"`
	Total                     *int    `json:"total,omitempty"`
	TotalAfterNextBillingDate *int    `json:"totalAfterNextBillingDate,omitempty"`
}

// GroupOption is a project group and the access level a user added to it gets.
type GroupOption struct {
	AccessLevel *AccessLevel `json:"accessLevel,omitempty"`
	Group       *Group       `json:"group,omitempty"`
}

// UsersSummary is the organisation-wide licence summary. The deprecated
// extensions member is not modelled.
type UsersSummary struct {
	AvailableAccessLevels *[]AccessLevel    `json:"availableAccessLevels,omitempty"`
	DefaultAccessLevel    *AccessLevel      `json:"defaultAccessLevel,omitempty"`
	GroupOptions          *[]GroupOption    `json:"groupOptions,omitempty"`
	Licenses              *[]LicenseSummary `json:"licenses,omitempty"`
	ProjectRefs           *[]Ref            `json:"projectRefs,omitempty"`
}

// ExtensionAssignmentDetails says whether an extension is assigned to a user.
type ExtensionAssignmentDetails struct {
	AssignmentStatus     *string `json:"assignmentStatus,omitempty"`
	SourceCollectionName *string `json:"sourceCollectionName,omitempty"`
}

// UserExtension is one extension assigned to a user. The service keys the
// answer by extension id; the value is an ExtensionSource object or the bare
// licensing source string, so both are decoded into the same record.
type UserExtension struct {
	AssignmentSource   *string
	ExtensionGalleryID *string
	ExtensionID        string
	LicensingSource    *string
}

// extensionSourceWire is the object form of a per-user extension entry.
type extensionSourceWire struct {
	AssignmentSource   *string `json:"assignmentSource,omitempty"`
	ExtensionGalleryId *string `json:"extensionGalleryId,omitempty"`
	LicensingSource    *string `json:"licensingSource,omitempty"`
}

// collectionWire is the {count, value} envelope the licensing routes use even
// for a keyed object.
type collectionWire struct {
	Count *int            `json:"count,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
}
