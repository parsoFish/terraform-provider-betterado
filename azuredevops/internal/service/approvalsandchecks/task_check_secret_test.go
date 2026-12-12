//go:build all || approvalsandchecks

package approvalsandchecks

import "github.com/hashicorp/terraform-plugin-framework/tfsdk"

// taskCheckSecretMarker is a value no test fixture contains by chance: it stands for the function key or a
// header a check holds, and must appear nowhere in the state of a data source that returns no secret.
const taskCheckSecretMarker = "zz-secret-8f3a91c2-marker"

// taskCheckStateText is the whole state as text, for asserting a value is nowhere in it.
func taskCheckStateText(state tfsdk.State) string { return state.Raw.String() }
