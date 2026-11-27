package interp

// M16's runtime half of the error philosophy. Expected, data-dependent failures
// are VALUES: a collection lookup that misses returns a Base `Result.err(...)`
// value, never a crash. Law violations (a partition or enum dispatch falling
// through, a field claim broken, division by zero) stay E_RUNTIME: reaching one
// means a law was broken or the checker was bypassed, and an alarm is the honest
// report.
//
// Result values are ordinary EnumValues, so the M14b enum machinery already
// covers construction, dispatch, equality, and rendering in both runtimes:
//
//	Result.ok(3)                          renders as `Result.ok(3)`
//	Result.err(LookupError.out_of_bounds) renders as
//	                                      `Result.err(LookupError.out_of_bounds)`
//
// The C runtime constructs exactly the same shapes (`bel_enum`), which is what
// keeps the differential suite byte-identical.

// Base Result/LookupError type names. They are reserved Base types (see
// syntax.BaseTypeNames); these constants keep the two runtimes' spellings in
// step with the checker.
const (
	baseResultType      = "Result"
	baseLookupErrorType = "LookupError"
)

// resultOK builds `Result.ok(value)`.
func resultOK(value Value) Value {
	return EnumValue{Type: baseResultType, Case: "ok", Payload: value}
}

// resultErr builds `Result.err(LookupError.<caseName>)`. The lookup error cases
// are the Base LookupError alternatives: out_of_bounds, empty, missing_key.
func resultErr(caseName string) Value {
	return EnumValue{
		Type: baseResultType,
		Case: "err",
		Payload: EnumValue{
			Type: baseLookupErrorType,
			Case: caseName,
		},
	}
}

// baseChanErrorType is the Base ChanError enum name (M27). The alternatives are
// the three runtime-honest channel outcomes: closed, full, empty.
const baseChanErrorType = "ChanError"

// resultErrChan builds `Result.err(ChanError.<caseName>)`. Channel failures are
// expected data-dependent outcomes, so they are values, never E_RUNTIME; the
// C backend does not implement channels, so there is no C twin to keep in step.
func resultErrChan(caseName string) Value {
	return EnumValue{
		Type: baseResultType,
		Case: "err",
		Payload: EnumValue{
			Type: baseChanErrorType,
			Case: caseName,
		},
	}
}
