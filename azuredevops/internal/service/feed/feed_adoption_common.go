package feed

// The resources over the state of a published package version (its upstreaming
// behaviour, listing, deprecation and yank flag) adopt the value the service
// holds when they are created and put it back on destroy (AGENTS.md rule 6).
// This is the private-state key of the adoption record.
const feedAdoptionPriorKey = "prior"
