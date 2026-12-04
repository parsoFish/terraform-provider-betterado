package organizationaccount

// Organization is the account-level organization record served by
// GET _apis/Organization/Organizations/Me: for a personal access token, the
// signed-in person's own account (type "personal"), the parent of the
// collections it holds. A collection itself is modelled by the organization package.
type Organization struct {
	Id                 *string                `json:"id,omitempty"`
	Name               *string                `json:"name,omitempty"`
	Type               *string                `json:"type,omitempty"`
	Status             *string                `json:"status,omitempty"`
	PreferredRegion    *string                `json:"preferredRegion,omitempty"`
	PreferredGeography *string                `json:"preferredGeography,omitempty"`
	Collections        *[]Collection          `json:"collections,omitempty"`
	DateCreated        *string                `json:"dateCreated,omitempty"`
	LastUpdated        *string                `json:"lastUpdated,omitempty"`
	Properties         map[string]interface{} `json:"properties,omitempty"`
}

// Collection is one entry of Organization.collections.
type Collection struct {
	Id   *string                `json:"id,omitempty"`
	Name *string                `json:"name,omitempty"`
	Data map[string]interface{} `json:"data,omitempty"`
}
