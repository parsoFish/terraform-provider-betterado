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

// Record is the record served by Organizations/Me or Collections/Me. Its
// properties are the ones asked for, each as {"$type": ..., "$value": ...}.
type Record struct {
	Id         *string                `json:"id,omitempty"`
	Name       *string                `json:"name,omitempty"`
	Properties map[string]interface{} `json:"properties,omitempty"`
}

// PropertyPatchOperation is one JSON Patch operation on a property bag.
type PropertyPatchOperation struct {
	Op    string      `json:"op"`
	Path  string      `json:"path"`
	Value interface{} `json:"value,omitempty"`
}
