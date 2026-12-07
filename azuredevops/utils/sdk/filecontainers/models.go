package filecontainers

// Container is a file container. The service reports size -1 for containers
// whose size it does not track, which the vendored SDK's unsigned Size cannot
// decode. The itemLocation and contentLocation navigation links are not carried.
type Container struct {
	ID              uint64  `json:"id"`
	Name            *string `json:"name,omitempty"`
	ArtifactURI     *string `json:"artifactUri,omitempty"`
	ScopeIdentifier *string `json:"scopeIdentifier,omitempty"`
	Size            *int64  `json:"size,omitempty"`
	CreatedBy       *string `json:"createdBy,omitempty"`
	DateCreated     *string `json:"dateCreated,omitempty"`
	Description     *string `json:"description,omitempty"`
	Options         *string `json:"options,omitempty"`
	SecurityToken   *string `json:"securityToken,omitempty"`
	SigningKeyID    *string `json:"signingKeyId,omitempty"`
	LocatorPath     *string `json:"locatorPath,omitempty"`
}

// BlobMetadata is the blob store reference of a file item.
type BlobMetadata struct {
	ArtifactHash    *string `json:"artifactHash,omitempty"`
	ArtifactID      *uint64 `json:"artifactId,omitempty"`
	CompressionType *string `json:"compressionType,omitempty"`
	ScopeIdentifier *string `json:"scopeIdentifier,omitempty"`
	SessionID       *string `json:"sessionId,omitempty"`
}

// Item is one item (file or folder) of a container. FileHash and ContentID
// are the service's base64 text, kept as it sends it. The itemLocation and
// contentLocation navigation links are not carried.
type Item struct {
	ContainerID      uint64        `json:"containerId"`
	ScopeIdentifier  *string       `json:"scopeIdentifier,omitempty"`
	Path             *string       `json:"path,omitempty"`
	ItemType         *string       `json:"itemType,omitempty"`
	Status           *string       `json:"status,omitempty"`
	FileLength       *int64        `json:"fileLength,omitempty"`
	FileHash         *string       `json:"fileHash,omitempty"`
	FileID           *int64        `json:"fileId,omitempty"`
	FileType         *int64        `json:"fileType,omitempty"`
	FileEncoding     *int64        `json:"fileEncoding,omitempty"`
	DateCreated      *string       `json:"dateCreated,omitempty"`
	DateLastModified *string       `json:"dateLastModified,omitempty"`
	CreatedBy        *string       `json:"createdBy,omitempty"`
	LastModifiedBy   *string       `json:"lastModifiedBy,omitempty"`
	BlobMetadata     *BlobMetadata `json:"blobMetadata,omitempty"`
	ContentID        *string       `json:"contentId,omitempty"`
	ArtifactID       *uint64       `json:"artifactId,omitempty"`
	Ticket           *string       `json:"ticket,omitempty"`
}
