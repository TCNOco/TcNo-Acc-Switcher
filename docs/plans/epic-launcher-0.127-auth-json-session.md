# Plan: support Epic Games Launcher 0.127.0 sessions sealed in `auth.json`

Status: proposal, no code changed yet. Related: #574, #552, #557.

## Summary

The new Epic Games Launcher (`eglv2`) does not always keep its session in Windows
Credential Manager. When the session is larger than one Credential Manager entry can
hold (2560 UTF-16 chars), the launcher seals it with DPAPI and stores it inside
`auth.json` instead. On such an install there is **no**
`credentials.com.epicgames.eglv2.prod` entry at all.

The `CredentialSession` flow added in #557 treats that credential as mandatory, so on
these installs "Save current" fails and no account can be saved or switched.

This plan makes the Credential Manager entry optional when the sealed `auth.json`
session is present, and keeps everything else in the flow as it is.

## What was observed

Machine: Windows 11 Pro, Epic Games Launcher `0.127.0+gc5cf008`, auto-migrated from
the old launcher (`20.3.11-0+UE5`). One signed-in account. All values below are
structure only; no token contents were recorded.

### Unchanged from what `Platforms.json` expects

| Item | Observed |
| --- | --- |
| Executable | `%LocalAppData%\Epic Games\Launcher\EpicGamesLauncher.exe` |
| Data root | `%LocalAppData%\com.epicgames.eglv2` |
| Login directory | `%LocalAppData%\com.epicgames.eglv2\auth` with exactly two regular files: `auth.json`, `access-token-prod.dpapi` |
| Identity | `access-token-prod.dpapi` is a DPAPI blob; the decrypted JSON has `account_id`, `access_token`, `expires_at_ms`, `refresh_expires_at_ms`, `expires_in` |
| Display name | `auth.json` → `prod.account_info.display_name` |
| Shortcut | `Epic Games Launcher.lnk` in the Start Menu and on the Desktop |

So `UniqueIdFile`, `UniqueIdMethod`, `BuiltInUsernameFile`, `LoginFiles` and
`ExeLocationDefault` are still correct.

### Changed

`auth.json` now carries the session itself:

```
prod
├─ account_info { email, display_name, country, cached_at_ms, via_system_browser, ... }
├─ written_at_ms
├─ issued_at_ms
└─ encrypted_tokens
   ├─ scheme: "dpapi"
   ├─ v: 1
   └─ data: <base64 of a DPAPI blob, 2036 chars here>
```

Credential Manager has no `credentials.com.epicgames.eglv2.prod` entry. The launcher
log explains why (identifiers removed):

```
WARN auth::credential_store: Keyring write failed
     error=TooLong("password encoded as UTF-16", 2560)
WARN auth::credential_store: Keychain unavailable — sealed the session in the
     auth.json fallback scheme=dpapi ... remediation=none needed: the session is
     larger than one Credential Manager entry holds and is sealed for this user
     bytes=2036
```

On every later start the launcher retries and stays on the fallback:

```
INFO auth::credential_store: Found refresh_token in legacy auth.json — attempting
     migration to keychain
WARN auth::credential_store: Keyring write failed error=TooLong(...)
INFO auth::credential_store: Keychain unavailable — refresh_token stays in
     auth.json fallback
```

Consequences:

- The storage location depends on session size, so it can differ **per account on the
  same machine**. Both layouts have to work, including switching between an account
  stored in Credential Manager and one stored in `auth.json`.
- The launcher reads Credential Manager first and only then falls back to
  `auth.json`. A leftover credential from another account must therefore never
  survive a switch. The current restore already deletes the target before writing;
  that behaviour has to be kept for snapshots without a credential.

### Other observations

- `EpicWebHelper.exe` does not exist in the 0.127.0 install. The launcher UI runs in
  WebView2 (user data in `com.epicgames.eglv2\EBWebView`). Executables shipped:
  `EpicGamesLauncher.exe`, `EpicGamesLauncherUpdate.exe`,
  `EpicGamesLauncherMigrate.exe`, `Overlay\EOSOverlayRenderer-Win64-Shipping.exe`.
- Requests are DPoP-bound and the log reports `key_location=platform`. The signing
  key is not in the `auth` directory. Saved sessions are therefore tied to this
  Windows user on this machine, which matches how snapshots are already protected.
- The migration removes the old launcher: `%LocalAppData%\EpicGamesLauncher` and the
  `Program Files (x86)` install are gone afterwards.
  `HKCU\Software\Epic Games\Unreal Engine\Identifiers:AccountId` is still present.

## Where the current code fails

| Location | Behaviour on a fallback install |
| --- | --- |
| `internal/basic/epic_new_launcher.go` `captureCredentialSession` | `winutil.ReadCredential` returns `ErrCredentialNotFound`; the save aborts with `read launcher credential: ...` |
| `internal/basic/flow.go:180` `saveCurrentAfterKill` | Propagates that error, so "Save current" and the save-before-switch step both fail |
| `validateSessionCredential` | Rejects an empty blob, so a snapshot without a credential can never pass `validateCredentialSessionSnapshot` |
| `credentialSessionSnapshot.Credential` | Non-pointer struct; "no credential" cannot be expressed |

Already tolerant of a missing credential, no change needed:
`changeCredentialSessionState`, `backupCredentialSession`,
`installCredentialSessionCredentials`, `clearCredentialSession`, `ReadUniqueID`.

## Proposed change

### 1. Descriptor: declare the fallback

Add one optional field to `CredentialSessionDescriptor`
(`internal/platform/descriptor.go`) and set it for Epic in `Platforms.json`:

```json
"CredentialSession": {
  "Target": "LegacyGeneric:target=credentials.com.epicgames.eglv2.prod",
  "FallbackTokenSelector": "auth.json::prod.encrypted_tokens.data",
  "SnapshotFile": "epic-new-launcher-session.dpapi",
  "JSONFiles": [ "auth.json" ],
  "RecoveryCopies": 3
}
```

Format `<file in login directory>::<JSON path>`. The file name goes through
`validCredentialSessionFileName`; the path is evaluated with the existing
`selectDescriptorJSON`. Platforms that omit the field keep today's strict behaviour.

### 2. Session rule

A session is complete when it has **at least one** of:

- a valid Credential Manager entry for `Target`, or
- a non-empty string at `FallbackTokenSelector` in the captured files.

The identity file and `JSONFiles` stay mandatory in both cases.

### 3. Capture (`captureCredentialSession`)

- `ErrCredentialNotFound` is no longer fatal when a fallback selector is configured.
- If neither source is present, fail with a message the user can act on, for example:
  "the launcher has no saved session; open it, sign in, close it, then use Save
  current".
- If both are present, capture both unchanged.
- Do not decrypt `encrypted_tokens.data`. The account is already identified through
  `access-token-prod.dpapi`.

### 4. Snapshot format

- `credentialSessionSnapshot.Credential` becomes `*credentialSessionCredential` with
  `omitempty`.
- Snapshots with a credential keep `version: 1`, so existing saves stay valid and
  byte-compatible.
- Snapshots without a credential are written as `version: 2`. Older builds reject
  them cleanly instead of restoring half a session.
- `validateCredentialSessionSnapshot` accepts version 1 (credential required) and
  version 2 (credential absent, fallback selector must resolve in `AuthFiles`).

### 5. Restore

- `prepareCredentialSessionRestore` passes `nil` to `changeCredentialSession` when the
  snapshot has no credential.
- `installCredentialSessionCredentials` keeps deleting `Target` before writing. This
  is what removes the previous account's credential when switching from a
  Credential Manager account to an `auth.json` account.
- Recovery records and the manual backup/restore handlers already store zero or more
  credentials; no format change.

### 6. `Platforms.json` housekeeping

- Add `FallbackTokenSelector` as above.
- `ExesToEnd`: keep `EpicGamesLauncher.exe`; keep `EpicWebHelper.exe` only if it is
  still shipped by earlier `eglv2` builds, otherwise drop it. Do not add
  `msedgewebview2.exe`, it is shared with unrelated applications.

### 7. Users coming from the old launcher

After the auto-migration, the "Epic Games (Legacy)" platform points at files that no
longer exist, while the registry `AccountId` can still hold the last legacy value.
That fits the report in #574 ("it thinks I'm logged into my other account"), but it
is not confirmed.

Proposal, as a separate small change: when the legacy executable and
`GameUserSettings.ini` are missing and `com.epicgames.eglv2\auth` exists, show a hint
on the legacy platform that the launcher was replaced and that accounts have to be
saved again under "Epic Games". Legacy saves cannot be converted; the old refresh
token format is not accepted by the new launcher outside its own one-time carry-over.

## Tests

Unit tests, next to the existing ones in `internal/basic`:

- Capture succeeds with credential only, fallback only, and both.
- Capture fails with neither, and with a fallback selector that resolves to an empty
  string or a non-string.
- Version 1 snapshot without a credential is rejected.
- Version 2 snapshot with a credential blob is rejected.
- Version 2 snapshot whose `auth.json` lacks the selector is rejected.
- Existing version 1 fixtures still load
  (`TestCredentialSessionSnapshotVersionOneCompatibility`).
- Restore of a version 2 snapshot deletes an existing target credential and writes
  none.
- Rollback restores the previous credential when installing a version 2 snapshot
  fails half way.
- Descriptor validation: invalid file name or empty path in `FallbackTokenSelector`.
- `platforms_json_test.go` / `platforms_catalog_test.go`: Epic entry carries the new
  field.

Manual matrix on a real 0.127.0 install:

| # | From | To | Expectation |
| --- | --- | --- | --- |
| 1 | `auth.json` account | save only | Snapshot written, launcher still signed in |
| 2 | `auth.json` account A | `auth.json` account B | B signed in, no login prompt |
| 3 | Credential Manager account | `auth.json` account | B signed in, target credential gone |
| 4 | `auth.json` account | Credential Manager account | A signed in, credential restored |
| 5 | any | "Add new" | Launcher starts signed out, no credential, empty `auth` |
| 6 | failed restore (simulated) | — | Previous session intact, recovery file written |
| 7 | saved account after token refresh by the launcher | switch away and back | Still signed in |

## Open questions

1. Is the DPoP key shared by all accounts of one Windows user? Only one account was
   available here. If the key were per account, restoring files alone would not be
   enough and row 2 of the matrix would fail. This has to be checked before release.
2. Which launcher build introduced the fallback, and does any build still write the
   session to Credential Manager for small sessions? Rows 3 and 4 need an account
   whose session fits.
3. Does the new launcher still update
   `HKCU\Software\Epic Games\Unreal Engine\Identifiers:AccountId`? It decides how the
   hint in section 7 detects a stale legacy platform.
4. Do WebView2 child processes release `EBWebView` quickly enough after
   `EpicGamesLauncher.exe` is killed for `PathListToClear` to succeed, or is a short
   retry needed?

## Out of scope

- Converting saves from "Epic Games (Legacy)".
- Moving sessions between machines or Windows users.
- macOS and Linux descriptors.
