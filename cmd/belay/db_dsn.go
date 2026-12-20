package main

// db_dsn.go is pack-ization increment 4's cmd/belay half (design-sqlite-
// postgres-spec §2): the DSN is resolved at the run and serve doors from the
// unlocked secrets store and handed to the interpreter's SetDBForeign seam —
// never argv, never the wire, never recorded (§1.3).
//
// The secret name is the fixed, engine-derived `postgres.dsn` (ruling 4.2,
// confirmed 2026-12-20): zero new syntax, zero new check rows; the sealed
// store is the trust boundary, the name is addressing. The refusals are
// honest and name the exact repair; a missing store or a missing secret is
// never a silent fallback to sqlite.

import (
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/secretsstore"
)

// dbDSNSecretName is the fixed secret name the go.postgres engine reads its
// connection string from (ruling 4.2). It is an infra secret consumed by the
// db child, not a body-facing credential: the driver reads it from the
// unlocked store directly, and the value never enters Harness.Env (the
// name-recorded, shell-sourced allowlist is the wrong channel for a
// store-sourced secret).
const dbDSNSecretName = "postgres.dsn"

// resolveDBDSN reads the engine's connection secret out of the unlocked
// store. Both refusals are E_SECRET_MISSING (the value is a secret that is
// missing, whatever the reason) and name the exact repair:
//
//   - a nil handle (no store on disk, or the world declares no secrets and
//     the store was never opened) refuses naming the store and the
//     provisioning command;
//   - an unlocked store without `postgres.dsn` refuses naming the exact
//     secret name and `belay secrets set postgres.dsn`.
//
// A whitespace-only provisioned value is a refusal too: an empty connect
// string is never silently delivered to the child. The resolved value leaves
// this function exactly once, into the SetDBForeign seam; it is never logged,
// recorded, or placed in an error.
func resolveDBDSN(secrets *secretsstore.Handle) (string, *belayerr.Err) {
	if secrets == nil {
		return "", &belayerr.Err{
			Code: belayerr.ESecretMissing,
			Line: 1,
			Col:  1,
			Msg:  "the go.postgres engine reads its connection DSN from the `.belay-secrets` store, but no store was unlocked",
			Hints: []string{
				"provision the DSN: `belay secrets set " + dbDSNSecretName + "`",
				"serve and run unlock the store at startup: answer the passphrase prompt, or pass --secrets-key-file <file> on headless hosts",
			},
		}
	}
	dsn, ok := secrets.Lookup(dbDSNSecretName)
	if !ok {
		return "", belayerr.SecretMissing(dbDSNSecretName)
	}
	if strings.TrimSpace(dsn) == "" {
		return "", &belayerr.Err{
			Code: belayerr.ESecretMissing,
			Line: 1,
			Col:  1,
			Msg:  "secret `" + dbDSNSecretName + "` is provisioned but empty",
			Hints: []string{
				"set a real connect string: `belay secrets set " + dbDSNSecretName + "`",
			},
		}
	}
	return dsn, nil
}
