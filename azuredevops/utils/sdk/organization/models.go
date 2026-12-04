package organization

type Organization struct {
	Id                 *string     `json:"id,omitempty"`
	Name               *string     `json:"name,omitempty"`
	Status             *string     `json:"status,omitempty"`
	Owner              *string     `json:"owner,omitempty"`
	TenantId           *string     `json:"tenantId,omitempty"`
	DateCreated        *string     `json:"dateCreated,omitempty"`
	LastUpdated        *string     `json:"lastUpdated,omitempty"`
	PreferredRegion    *string     `json:"preferredRegion,omitempty"`
	PreferredGeography *string     `json:"preferredGeography,omitempty"`
	Properties         interface{} `json:"properties,omitempty"`
	Data               interface{} `json:"data,omitempty"`
}

// ParentOrganization is the record served by Organizations/Me.
type ParentOrganization struct {
	Id                 *string                `json:"id,omitempty"`
	Name               *string                `json:"name,omitempty"`
	Type               *string                `json:"type,omitempty"`
	Status             *string                `json:"status,omitempty"`
	PreferredRegion    *string                `json:"preferredRegion,omitempty"`
	PreferredGeography *string                `json:"preferredGeography,omitempty"`
	DateCreated        *string                `json:"dateCreated,omitempty"`
	LastUpdated        *string                `json:"lastUpdated,omitempty"`
	Properties         map[string]interface{} `json:"properties,omitempty"`
}

// PropertyPatchOperation is one JSON Patch operation on a property bag.
type PropertyPatchOperation struct {
	Op    string      `json:"op"`
	Path  string      `json:"path"`
	Value interface{} `json:"value,omitempty"`
}
