package interp

import (
	"fmt"

	belayerr "github.com/belay-lang/belay/errors"
)

// SE-1 Layer 5: the interpreter's secret runtime. Four pieces live here:
//
//   - SecretStore, the seam the harness provisions through (a real
//     deployment installs its own; the gym ships ScriptedSecrets);
//   - SecretValue, the opaque value a body resolves `secrets.NAME` to;
//   - secretDoor, the run-time half of the door (admission before a body);
//   - the evalSym resolution branch (interp.go) and the anti-oracle belt
//     (value.go) that keep the provisioned value unobservable.

// SecretStore provisions declared secrets by name. The deployment owns the
// implementation; the interpreter only knows the lookup shape. A miss means
// the human has not provisioned that name for this deployment, which is a
// loud E_SECRET_MISSING, never an empty string.
type SecretStore interface {
	Lookup(name string) (string, bool)
}

// SecretValue is the runtime form of a declared secret (SE-1). It carries the
// NAME the world declared and the provisioned value unexported: app code can
// pass it to a declared sink, but it cannot read the value, render it, or
// compare it. The type is deliberately not a StringValue — the type system
// keeps the two apart, and Render/JSON refuse to display the value.
type SecretValue struct {
	Name string
	// value is the provisioned secret. Unexported on purpose: only a
	// declared sink (the Identity credential parameters, Layer 5) may read
	// it, and only through argCredential.
	value string
}

// isValue marks SecretValue as a runtime Value.
func (SecretValue) isValue() {}

// secret returns the provisioned value. It is unexported so the value leaves
// the package only through the declared-sink admission path (argCredential).
func (s SecretValue) secret() string { return s.value }

// ScriptedSecrets is the gym's deterministic fake store: every declared name
// resolves to `fake-<name>-seed<N>`, derived only from the name and the run's
// seed. It exists so a run is reproducible without provisioning (same seed →
// byte-identical values) and so no test ever depends on a real credential.
// A real deployment replaces it with SetSecrets.
func ScriptedSecrets(seed int64) SecretStore {
	return scriptedSecrets{seed: seed}
}

type scriptedSecrets struct{ seed int64 }

// Lookup resolves any name to its scripted value. The gym tier provisions
// every declared name; the door still runs, so an undeclared citation is
// refused by resolution and a missing store is a loud refusal, not silence.
func (s scriptedSecrets) Lookup(name string) (string, bool) {
	return fmt.Sprintf("fake-%s-seed%d", name, s.seed), true
}

// secretDoor is the SE-1 runtime door (admission half): before a body runs,
// every declared secret name must have a provisioned value in the run's
// store. A declared name the store cannot provision is an E_SECRET_MISSING
// naming the human repair (`belay secrets set ...`); it refuses the run
// instead of letting the body resolve an empty credential.
//
// Fail-closed rule: a nil store with declared secrets refuses the first
// declared name — without a store NO name has a provisioned value, so
// proceeding would resolve opaque handles over nothing. A program that
// declares no secrets needs no store and passes.
func secretDoor(prog *Program, store SecretStore) *belayerr.Err {
	if prog == nil || len(prog.Secrets) == 0 {
		return nil
	}
	if store == nil {
		return belayerr.SecretMissing(prog.Secrets[0].Name)
	}
	for _, d := range prog.Secrets {
		if _, ok := store.Lookup(d.Name); !ok {
			return belayerr.SecretMissing(d.Name)
		}
	}
	return nil
}

// runSecretDoor runs the door for this interpreter's program and gym. Every
// run door (RunEntry, RunRouteAuthJSON, RunLoop) calls it before a body
// executes, so the refusal is the same shape whichever door the run took.
func (in *Interp) runSecretDoor() *belayerr.Err {
	var store SecretStore
	if in.gym != nil {
		store = in.gym.secrets
	}
	return secretDoor(in.prog, store)
}

// resolveSecret resolves one `secrets.NAME` citation at runtime, mirroring
// the checker's namespace rule (check/check.go, `head == "secrets"`). A
// declared name resolves to the opaque SecretValue from the run's store; a
// store miss is E_SECRET_MISSING; an undeclared name is E_SECRET_UNDECLARED
// with a did-you-mean over the declared names (defense in depth: the checker
// refuses first, but the runtime repeats the rule rather than trusting the
// front door).
func (in *Interp) resolveSecret(name string, line, col int) (Value, *belayerr.Err) {
	declared := false
	for _, d := range in.prog.Secrets {
		if d.Name == name {
			declared = true
			break
		}
	}
	if !declared {
		return nil, belayerr.SecretUndeclared(line, col, name, in.prog.secretNames())
	}
	if in.gym == nil || in.gym.secrets == nil {
		// Fail-closed: a declared name with no store has no provisioned value.
		return nil, belayerr.SecretMissing(name)
	}
	v, ok := in.gym.secrets.Lookup(name)
	if !ok {
		return nil, belayerr.SecretMissing(name)
	}
	return SecretValue{Name: name, value: v}, nil
}
