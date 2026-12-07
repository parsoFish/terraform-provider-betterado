package dashboardextras

// GetDashboardGroupArgs are the arguments of GetDashboardGroup.
type GetDashboardGroupArgs struct {
	// (required) Project ID or project name
	Project *string
	// (optional) Team ID or team name; unset reads the caller's own group
	Team *string
}
