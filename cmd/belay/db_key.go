package main

// db_key.go is sealed-at-rest I6's cmd/belay half (storage-generalization
// §9.2.1): the db foreign's at-rest seal key is the fixed secret `db.key`,
// AUTO-GENERATED into the unlocked secrets store on first sealed use — the
// `postgres.dsn` pattern (provisioning through the store, resolving at the
// run and serve doors, delivering to the child as spawn env, never argv,
// never the wire, never logged).
//
// The design's own coupling is named, not hidden (§9.2 ruling 1): an app that
// never opted into secrets depends on the store being unlocked — a sealed db
// behind a locked store is unreadable BY DESIGN, and the refusals below say
// exactly that. The value grammar is `era=<n>:<64 hex>` (dbseal's framing);
// a bare 64-hex value (the shape `belay secrets generate` writes) is accepted
// as era 1, so a hand-provisioned key works without a format lesson.
//
// Rotation (§9.2.4): the OPTIONAL `db.key.prev` holds the previous era's key,
// delivered alongside the current one for the child's dual-era read window
// (read current + previous, write current). Its era must be exactly
// current−1 — a wider window would silently extend how long a retired key
// keeps opening rows. The deployment re-encrypts; no online rotation in v1.

import (
	"strconv"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/internal/dbseal"
	"github.com/belay-lang/belay/secretsstore"
)

// dbKeySecretName is the fixed secret name the db engines read their at-rest
// seal key from (§9.2.1). It is an infra secret consumed by the db child, not
// a body-facing credential: the doors read it from the unlocked store
// directly, and the value never enters Harness.Env (the name-recorded,
// shell-sourced allowlist is the wrong channel for a store-sourced secret).
const dbKeySecretName = "db.key"

// dbKeyPrevSecretName is the optional previous-era key of the dual-era read
// window (§9.2.4). It is never auto-generated: rotation is a deployment-run
// re-encrypt, so the previous key is provisioned by the human at rotation.
const dbKeyPrevSecretName = "db.key.prev"

// resolveDBKey resolves (and, on first sealed use, provisions) the db
// foreign's at-rest seal key from the unlocked store. The passphrase is the
// one the unlock used; it is needed for the provisioning write and nothing
// else, and it is never logged, recorded, or placed in an error.
//
// The refusals are honest and name the exact repair:
//
//   - a nil handle (no store on disk, or the store could not be opened)
//     refuses with E_SECRET_MISSING naming `belay secrets init` and the
//     auto-generation — a locked or missing store is never a plaintext run;
//   - a provisioned `db.key` outside the value grammar refuses naming the
//     re-provisioning command;
//   - a provisioned `db.key.prev` whose era is not exactly current−1 refuses
//     naming the dual-era window.
//
// The resolved values leave this function exactly once, into the interp
// DBSeal seam; they are never logged, recorded, or placed in an error.
func resolveDBKey(secrets *secretsstore.Handle, pass, dir string) (key, prev string, rerr *belayerr.Err) {
	if secrets == nil {
		return "", "", &belayerr.Err{
			Code: belayerr.ESecretMissing,
			Line: 1,
			Col:  1,
			Msg:  "the db engine seals its fields at rest with a key from the `.belay-secrets` store, but no store was unlocked",
			Hints: []string{
				"create the store once: `belay secrets init` (the db seal key `db.key` auto-generates into it on the first sealed run)",
				"serve and run unlock the store at startup: answer the passphrase prompt, or pass --secrets-key-file <file> on headless hosts",
			},
		}
	}
	value, ok := secrets.Lookup(dbKeySecretName)
	if !ok {
		// The auto-generation (§9.2.1): the first sealed use provisions the
		// key into the store and this run delivers the fresh value. A
		// provisioning failure refuses loudly — a store that cannot take the
		// key cannot back a sealed db.
		generated, gerr := dbseal.GenerateKey()
		if gerr != nil {
			return "", "", &belayerr.Err{
				Code: belayerr.ESecretMissing,
				Line: 1,
				Col:  1,
				Msg:  "generating the db seal key `" + dbKeySecretName + "` failed: " + gerr.Error(),
				Hints: []string{
					"generate it by hand and re-run: `belay secrets generate " + dbKeySecretName + "`",
				},
			}
		}
		if serr := secretsstore.Set(dir, pass, dbKeySecretName, generated, false); serr != nil {
			return "", "", &belayerr.Err{
				Code: belayerr.ESecretMissing,
				Line: 1,
				Col:  1,
				Msg:  "provisioning the auto-generated db seal key `" + dbKeySecretName + "` failed: " + serr.Error(),
				Hints: []string{
					"generate it by hand and re-run: `belay secrets generate " + dbKeySecretName + "`",
				},
			}
		}
		return generated, "", nil
	}
	if !validSealKeyValue(value) {
		return "", "", &belayerr.Err{
			Code: belayerr.ESecretMissing,
			Line: 1,
			Col:  1,
			Msg:  "secret `" + dbKeySecretName + "` is provisioned but is not a valid seal key (want `era=<n>:<64 hex digits>` or a bare 64-hex key)",
			Hints: []string{
				"re-provision it: `belay secrets generate " + dbKeySecretName + " --force`",
			},
		}
	}
	prevValue := ""
	if pvalue, ok := secrets.Lookup(dbKeyPrevSecretName); ok {
		if !validSealKeyValue(pvalue) {
			return "", "", &belayerr.Err{
				Code: belayerr.ESecretMissing,
				Line: 1,
				Col:  1,
				Msg:  "secret `" + dbKeyPrevSecretName + "` is provisioned but is not a valid seal key (want `era=<n>:<64 hex digits>` or a bare 64-hex key)",
				Hints: []string{
					"re-provision it: `belay secrets set " + dbKeyPrevSecretName + " --force`",
				},
			}
		}
		curEra, _, _ := dbseal.ParseKeyEnv(value)
		prevEra, _, _ := dbseal.ParseKeyEnv(pvalue)
		// The dual-era window is exactly one era back (§9.2.4): the door
		// enforces it so a mis-provisioned rotation is a loud refusal at the
		// run, never a silent widening of a retired key's trust.
		if prevEra != curEra-1 {
			return "", "", &belayerr.Err{
				Code: belayerr.ESecretMissing,
				Line: 1,
				Col:  1,
				Msg:  "secret `" + dbKeyPrevSecretName + "` carries era " + strconv.Itoa(prevEra) + " but `" + dbKeySecretName + "` carries era " + strconv.Itoa(curEra) + "; the dual-era read window is exactly one era back",
				Hints: []string{
					"re-provision the previous-era key, or re-encrypt the store's rows and drop `db.key.prev`",
				},
			}
		}
		prevValue = pvalue
	}
	return value, prevValue, nil
}

// validSealKeyValue reports whether a provisioned value parses under the
// seal-key grammar. The strictness is the door's: a malformed provisioned key
// refuses at the run with the repair, never at the child with a vaguer shape.
func validSealKeyValue(value string) bool {
	_, _, err := dbseal.ParseKeyEnv(value)
	return err == nil
}
