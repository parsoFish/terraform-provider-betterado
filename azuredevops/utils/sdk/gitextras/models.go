package gitextras

// LimitedRefCriteria is the ref visibility setting of a repository: only the refs matching one of the
// exact names or living under one of the namespaces are listed to a client that asks for limited refs.
type LimitedRefCriteria struct {
	// RefExactMatches are full ref names, for example refs/heads/main.
	RefExactMatches []string `json:"refExactMatches"`
	// RefNamespaces are ref prefixes ending in "/", for example refs/heads/release/.
	RefNamespaces []string `json:"refNamespaces"`
}
