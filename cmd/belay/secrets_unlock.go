package main

// secrets_unlock.go is SE-2b: the unlock at serve/run — the moment the human's
// local secret store (SE-2a) meets the interpreter's secret door (SE-1). The
// decided semantics, in order:
//
//   - a program that declares no secrets is untouched: no store is opened, no
//     passphrase is requested, the gym keeps its deterministic scripted store;
//   - a program that declares secrets with no store file on disk is
//     fail-closed: the unlock returns a nil handle, which REPLACES the gym's
//     scripted store with nothing, so the interp door refuses the run with a
//     loud E_SECRET_MISSING naming the human repair — never a fake credential;
//   - a store on disk is opened with a passphrase from --secrets-key-file (the
//     headless path) or, interactively, from promptSecret. A wrong passphrase
//     is a loud refusal of the whole run — never a silent pass.
//
// There is no new crypto here: the key file's bytes ARE the store passphrase,
// and secretsstore.Open does all the sealing work it already did.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/secretsstore"
)

// secretsKeyFileHelp is the flag help for --secrets-key-file on the run and
// serve doors. It documents the systemd-creds pattern end to end, because a
// headless host has no terminal to prompt on: systemd seals the passphrase
// into a credential at setup, the unit's ImportCredential= decrypts it to a
// file under /run/credentials at start-up, and that path is what this flag
// consumes. TPM-sealing is the same flow with --tpm2-device added to the
// encrypt step. The store's own Argon2id/XChaCha20 work is unchanged.
const secretsKeyFileHelp = "passphrase source for the `.belay-secrets` store on headless hosts: a file holding the store passphrase, readable only by its owner (0600, or 0400 as systemd-creds writes it). The systemd-creds pattern: `systemd-creds encrypt --name=belay-secrets-passphrase <passphrase-file> credentials/belay-secrets-passphrase` seals it (add `--tpm2-device=auto` to TPM-seal the credential), the unit declares `ImportCredential=belay-secrets-passphrase`, and systemd decrypts the credential to `/run/credentials/belay-secrets-passphrase` at start-up — pass that path here. No new crypto: the file's contents are the store passphrase, trimmed of surrounding whitespace"

// readSecretsKeyFile reads the passphrase out of a key file. The file must be
// owner-only: a passphrase readable by group or other is one `cat` away from
// every other account on the host, so it is refused rather than used. The
// contents are trimmed (systemd-creds redirects typically carry a trailing
// newline) and an empty result is refused.
func readSecretsKeyFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read secrets key file: %w", err)
	}
	if info, serr := os.Stat(path); serr == nil {
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			return "", fmt.Errorf(
				"secrets key file %s is readable beyond its owner (mode %04o); owner-only is required (0600, or 0400 as systemd-creds writes it) — chmod 600 %s",
				path, perm, path)
		}
	}
	pass := strings.TrimSpace(string(data))
	if pass == "" {
		return "", fmt.Errorf("secrets key file %s is empty", path)
	}
	return pass, nil
}

// secretsStoreExists reports whether a secrets store file exists at the
// resolved store root for dir (the same repo-root walk the store's own
// commands use). A resolution failure is an error, not "no store": the caller
// must distinguish "absent" from "cannot even ask".
func secretsStoreExists(dir string) (bool, error) {
	root, err := secretsstore.StoreRoot(dir)
	if err != nil {
		return false, err
	}
	_, statErr := os.Stat(filepath.Join(root, secretsstore.FileName))
	switch {
	case statErr == nil:
		return true, nil
	case os.IsNotExist(statErr):
		return false, nil
	default:
		return false, statErr
	}
}

// unlockSecrets opens the human's store for this run's declared secrets.
//
// The return is deliberately three-valued and both nils mean different things:
//
//	(nil, "", nil)  no secrets are declared (untouched), or the store file is
//	                absent (fail-closed: the caller installs the nil handle,
//	                the interp door refuses with E_SECRET_MISSING);
//	(nil, "", err)  the store is present but could not be opened — unreadable
//	                key file, wrong passphrase, corrupt store. The caller
//	                surfaces the wrapped `unlocking .belay-secrets: ...`
//	                message loudly and refuses the run; it must never fall
//	                through to a silent pass.
//	(h, pass, nil)  the store is open; the caller installs h on the gym and
//	                calls h.Close() when the run ends.
//
// The passphrase rides the return for ONE consumer: the db seal key's
// auto-generation (resolveDBKey, sealed-at-rest I6 — §9.2.1) must be able to
// provision `db.key` into the store on first sealed use, and provisioning is
// a store write that needs the passphrase. The value is never logged,
// recorded, or placed in an error; the honest cost is the design's own (§9.2
// ruling 1 names the coupling).
//
// A program that declares no secrets short-circuits here and the store is
// never opened — except through unlockSecretsForDB, which a DSN-driven db
// engine or a sealed engine requires.
func unlockSecrets(prog *interp.Program, dir, keyFile string) (*secretsstore.Handle, string, error) {
	if prog == nil || len(prog.Secrets) == 0 {
		return nil, "", nil
	}
	return unlockSecretsStore(dir, keyFile)
}

// unlockSecretsForDB is the pack-ization increment 4 unlock: it opens the
// store without the declared-secrets short-circuit, because a DSN-driven db
// engine (go.postgres) reads `postgres.dsn` from the store even when the
// world declares no body-facing secrets (ruling 4.2) — and, since sealed-at-
// rest I6, because a mapped engine's at-rest seal key (`db.key`) must be
// resolved for any engine that did not declare `plain` (§9.2.1). The
// body-facing rule is unchanged: the caller still installs the handle on the
// gym only when the program declares secrets, and a nil handle stays
// fail-closed for both the interp door (E_SECRET_MISSING) and the db
// resolution (resolveDBDSN / resolveDBKey).
func unlockSecretsForDB(prog *interp.Program, dir, keyFile string) (*secretsstore.Handle, string, error) {
	if prog != nil && len(prog.Secrets) > 0 {
		return unlockSecrets(prog, dir, keyFile)
	}
	return unlockSecretsStore(dir, keyFile)
}

// unlockSecretsStore opens the human's store with no short-circuit. The
// passphrase comes from the key file when --secrets-key-file is given
// (headless hosts; no prompt is ever attempted) and from promptSecret
// otherwise (the interactive path, the same prompt the `belay secrets` CLI
// uses).
func unlockSecretsStore(dir, keyFile string) (*secretsstore.Handle, string, error) {
	exists, err := secretsStoreExists(dir)
	if err != nil {
		return nil, "", fmt.Errorf("unlocking .belay-secrets: %w", err)
	}
	if !exists {
		// Fail-closed: with no store, no name has a provisioned value. The
		// nil handle replaces the gym's scripted store, and the interp door
		// refuses the run with E_SECRET_MISSING naming the human repair.
		return nil, "", nil
	}
	var pass string
	if keyFile != "" {
		pass, err = readSecretsKeyFile(keyFile)
	} else {
		pass, err = promptSecret("Passphrase for .belay-secrets: ")
	}
	if err != nil {
		return nil, "", fmt.Errorf("unlocking .belay-secrets: %w", err)
	}
	h, err := secretsstore.Open(dir, pass)
	if err != nil {
		return nil, "", fmt.Errorf("unlocking .belay-secrets: %w", err)
	}
	return h, pass, nil
}
