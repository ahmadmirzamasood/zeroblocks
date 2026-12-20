package auth

// Standard ZeroBlocks RBAC roles ordered from highest to lowest privilege.
const (
	RoleAdmin       = "admin"
	RoleEditor      = "editor"
	RoleAuthor      = "author"
	RoleContributor = "contributor"
	RoleSubscriber  = "subscriber"
)

// AllRoles lists all 5 supported RBAC roles.
var AllRoles = []string{
	RoleAdmin,
	RoleEditor,
	RoleAuthor,
	RoleContributor,
	RoleSubscriber,
}

var roleRanks = map[string]int{
	RoleSubscriber:  1,
	RoleContributor: 2,
	RoleAuthor:      3,
	RoleEditor:      4,
	RoleAdmin:       5,
}

// IsValidRole reports whether role is one of the 5 supported RBAC roles.
func IsValidRole(role string) bool {
	_, ok := roleRanks[role]
	return ok
}

// HasMinRole reports whether userRole meets or exceeds the required minimum role.
func HasMinRole(userRole, minRole string) bool {
	userRank, okUser := roleRanks[userRole]
	minRank, okMin := roleRanks[minRole]
	if !okUser || !okMin {
		return false
	}
	return userRank >= minRank
}

// RequireMinRole checks inside a service method that actor is authenticated and has at least minRole.
func RequireMinRole(actor *Principal, minRole string) error {
	if actor == nil {
		return ErrUnauthorized
	}
	if !HasMinRole(actor.User.Role, minRole) {
		return ErrForbidden
	}
	return nil
}

// RequireSelfOrMinRole checks that actor is either targetUserID or holds at least minRole.
func RequireSelfOrMinRole(actor *Principal, targetUserID, minRole string) error {
	if actor == nil {
		return ErrUnauthorized
	}
	if actor.User.ID == targetUserID || HasMinRole(actor.User.Role, minRole) {
		return nil
	}
	return ErrForbidden
}
