package interp

import (
	belayerr "github.com/belay-lang/belay/errors"
)

// dispatchPrincipal evaluates a method call on a Principal. The value is sealed
// against forgery — nothing here mints, widens, or rewrites one. Reading the
// role is legitimate: an authorization check must be able to name the role the
// harness granted. Every other verb is a loud refusal, not a silent no-op.
func (in *Interp) dispatchPrincipal(p PrincipalValue, method string, args []Value, line, col int) (Value, *belayerr.Err) {
	switch method {
	case "role":
		if err := wantArgs("Principal", method, args, 0, line, col); err != nil {
			return nil, err
		}
		return StringValue(p.Role), nil
	}
	return nil, belayerr.Runtime(line, col,
		"Principal has no method `"+method+"`", []string{
			"`p.role()` reads the granted role as a String",
			"a Principal is a sealed proof value: it is never minted, widened, or rewritten by app code",
		}...)
}
