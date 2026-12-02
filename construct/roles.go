package construct

import "github.com/belay-lang/belay/syntax"

// CollectRoles indexes the role declarations in one file (M36a). Roles are
// project-wide nominal names, like types.
func CollectRoles(decls []syntax.Decl) map[string]bool {
	out := make(map[string]bool)
	for _, d := range decls {
		if r, ok := d.(*syntax.RoleDecl); ok {
			out[r.Name] = true
		}
	}
	return out
}

// MergeRoles adds every role other does not already define.
func MergeRoles(dst, other map[string]bool) {
	for name := range other {
		if !dst[name] {
			dst[name] = true
		}
	}
}
