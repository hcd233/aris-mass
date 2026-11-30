package enum

type (
	// Permission string 权限
	Permission string
)

const (

	// PermissionPending general permission
	PermissionPending Permission = "pending"

	// PermissionDemo demo permission（演示账户，只读受限）
	PermissionDemo Permission = "demo"

	// PermissionUser user permission
	PermissionUser Permission = "user"

	// PermissionAdmin admin permission
	PermissionAdmin Permission = "admin"
)

// Level 获取权限等级
func (p Permission) Level() int8 {
	return permissionLevelMapping[p]
}

// PermissionLevelMapping 权限等级映射
var (
	permissionLevelMapping = map[Permission]int8{
		PermissionPending: 1,
		PermissionDemo:    2,
		PermissionUser:    3,
		PermissionAdmin:   4,
	}
)
