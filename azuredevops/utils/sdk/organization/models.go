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

// Account is the account container Organizations/me answers: the signed-in
// user's account and the collections (organisations) it holds.
type Account struct {
	Id                 *string                `json:"id,omitempty"`
	Name               *string                `json:"name,omitempty"`
	Type               *string                `json:"type,omitempty"`
	Status             *string                `json:"status,omitempty"`
	PreferredRegion    *string                `json:"preferredRegion,omitempty"`
	PreferredGeography *string                `json:"preferredGeography,omitempty"`
	Collections        *[]CollectionReference `json:"collections,omitempty"`
	DateCreated        *string                `json:"dateCreated,omitempty"`
	LastUpdated        *string                `json:"lastUpdated,omitempty"`
	Properties         interface{}            `json:"properties,omitempty"`
}

// CollectionReference is a collection as an Account lists it.
type CollectionReference struct {
	Id   *string     `json:"id,omitempty"`
	Name *string     `json:"name,omitempty"`
	Data interface{} `json:"data,omitempty"`
}

// CollectionSpec is the writable part of a collection.
type CollectionSpec struct {
	Name            *string `json:"name,omitempty"`
	Owner           *string `json:"owner,omitempty"`
	PreferredRegion *string `json:"preferredRegion,omitempty"`
}

// PropertyOperation is one change of a property bag: Op is "add", "replace" or
// "remove", Name the property (without a leading slash), Value the new value
// (ignored for "remove").
type PropertyOperation struct {
	Op    string
	Name  string
	Value interface{}
}
