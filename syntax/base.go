package syntax

// Base type declarations (M16). These ship in the Base position: every
// program has them without declaring them, exactly as Base condition verbs
// are available as citations without a VERBS entry.
//
// The Base surface is deliberately tiny and security-shaped:
//
//	enum Result<T, E> {
//	  ok(value: T)
//	  err(reason: E)
//	}
//
//	enum LookupError {
//	  out_of_bounds
//	  empty
//	  missing_key
//	}
//
// Result is the universal outcome value. LookupError is the Base error enum
// for data-dependent collection lookups: an out-of-range index, `first()` of
// an empty list, and a missing map key. Those are EXPECTED FAILURES — values,
// not crashes (the M16 error philosophy). A program declares its own error
// enums for everything else; a Result return names its error enum in the
// reviewed signature.
//
// Names here are RESERVED: a user declaration that reuses one is reported
// rather than silently shadowed (check.reportReservedTypes).

// BaseEnums returns the Base enum declarations. A fresh slice of fresh
// declarations is returned on every call so a caller may index or annotate
// them without touching shared state.
func BaseEnums() []*EnumDecl {
	return []*EnumDecl{
		{
			Name:       "Result",
			TypeParams: []string{"T", "E"},
			Cases: []EnumCase{
				{Name: "ok", Payload: &Param{Name: "value", Type: typeName("T")}},
				{Name: "err", Payload: &Param{Name: "reason", Type: typeName("E")}},
			},
		},
		{
			Name: "LookupError",
			Cases: []EnumCase{
				{Name: "out_of_bounds"},
				{Name: "empty"},
				{Name: "missing_key"},
			},
		},
	}
}

// BaseTypeNames returns the reserved Base type names, sorted.
func BaseTypeNames() []string {
	return []string{"LookupError", "Result"}
}

// IsBaseType reports whether name is a reserved Base type name.
func IsBaseType(name string) bool {
	for _, n := range BaseTypeNames() {
		if n == name {
			return true
		}
	}
	return false
}

func typeName(name string) *Type {
	return &Type{Kind: TypeName, Name: name}
}
