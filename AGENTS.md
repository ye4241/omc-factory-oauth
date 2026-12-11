# AGENTS.md

## Scope and purpose

These instructions apply to the entire repository. Read other applicable instruction files before working, including more specific rules in directories you enter.

OMC Factory OAuth provides Factory authentication and model access for Oh My CPA and CLIProxyAPI. This repository is the source of truth; do not maintain duplicate source in an operations repository. Keep deployment addresses, local paths, accounts and instance-specific records out of public documentation.

## Language and documentation

- English is the default for source, necessary comments, tests, UI fallback text and documentation. Chinese documentation belongs only in `*.zh-CN.md`. Localized strings in translation dictionaries, declaration locales and localization assertions are intentional exceptions.
- Keep `README.md` and `README.zh-CN.md` aligned and user-facing: features, installation, sign-in, usage and practical limitations. Keep ABI details, internal filenames, build mechanics and deployment history out of them.
- `CONTRIBUTING.md` covers development, tests, technical contracts and releases.
- `AGENTS.md` records working conventions, not session history.
- `NOTICE.md` and `LICENSE` record provenance and licensing. `go/PRICING.md` explains reference data.
- Deployment paths, rollback records and instance configuration belong in the relevant operations repository. Never copy credentials into this source repository.

## Code map

| Location | Responsibility |
| --- | --- |
| `go/main.go`, `go/dispatch.go` | Native C ABI, RPC dispatch, registration and version |
| `go/auth.go` | Credential parsing, regions, identity and host validation |
| `go/key_login.go` | API key verification and credential saving |
| `go/login.go` | WorkOS device authorization, polling and token rotation |
| `go/web/`, `go/login_page.go` | Embedded sign-in page, appearance and language synchronization |
| `go/resources.go`, `go/assets/` | Plugin/provider artwork and public declaration |
| `go/executor.go`, `go/preamble.go` | Upstream protocol routing, streams and required client preamble |
| `go/quota.go` | Standard/Core quota and scheduling |
| `go/catalog*`, `go/pricing*`, `go/reference-prices.json` | Model catalog, multipliers and reference prices |
| `go/*_test.go`, `go/login_page_test.cjs` | Offline regression tests |
| `.github/scripts/`, `.github/workflows/build.yml` | Build checks, packaging and publication |
| `Makefile` | Local verification and build entrypoints |

## Development and verification

Run from the repository root. Tool versions follow `go/go.mod` and CI; Go 1.27+, CGO/C tooling, Python 3 and Node.js are required. Cross-compilation also needs a target C toolchain.

```sh
(cd go && go mod download)
make test vet
(cd go && GOPROXY=off GOSUMDB=off go test -race -count=1 ./...)
make package
```

- Download dependencies separately. Unit tests and vet run offline with synthetic credentials and mocked callbacks, not real accounts.
- Add regression coverage for behavior changes; observe the failure first where practical. Run `gofmt` on changed Go files.
- Comments explain only non-obvious security, protocol, concurrency or licensing constraints. Do not narrate implementation or restate code. Preserve compiler and tool directives.
- This project has not had its first release. Tests cover current contracts and boundaries, not historical compatibility or upgrade migrations.
- Keep the page in plain HTML/CSS/JS. Preserve accessible labels, inline feedback, duplicate-submission protection, cancellation and key clearing.
- Embedded UI, catalog and price changes require rebuilding. Editing an external file does not update a loaded library.
- Run the tagged SDK integration check in `CONTRIBUTING.md`. A cross-build is not a target runtime test, and an ABI smoke check is not real sign-in or inference verification. Report skipped and failed checks accurately.
- The Makefile has a cross-compilation host-detection limitation; follow the direct cross-build recipe in `CONTRIBUTING.md`. Do not try loading ELF on macOS.

## Required contracts

### Plugin identity and presentation

- Display name: `OMC Factory OAuth`. Artifact and configuration ID: `omc-factory-oauth`. Credential provider and OAuth entry remain `factory`; model IDs default to the `factory/` prefix (configurable via `model_prefix`).
- Resource paths use `/v0/resource/plugins/omc-factory-oauth/`, not the credential provider name. Use the default build/package ID; never enable two instances that register the same provider.
- Plugin cards use the supplied sticker PNG; OAuth entry cards use the plain Factory SVG. Embed bounded image data and expose `logo.png`, `factory.svg` and the matching `omc.json`. Static resources must not access credentials or the network.
- Card descriptions and OMC origin badges depend on real registry entries and matching installation provenance. Do not imply registry membership merely by adding metadata, artwork or a declaration.

### Sign-in and credentials

- The API key form accepts only the key and US/EU region, not an email input. Its filename is `factory-<userId>.json`, with a valid userId and no random UUID, email or key-hash fallback.
- Reject missing, oversized or unsafe user IDs. Do not replace unsafe characters and accidentally merge identities.
- API key accounts use userId as their default identity and do not persist a generic email field. OAuth accounts use email and `factory-<email>.json`, without an `-oauth` suffix. OAuth email must be valid and safe as a filename.
- Repeated sign-in uses the host's same-name replacement semantics and may replace key/account settings. Explain this briefly in user language without confirmation dialogs or implementation terminology. Progress and results stay inline.
- Do not automatically rename, migrate or delete user accounts. Keep key and OAuth storage separate, and preserve token refresh, organization headers and rotation guarantees.
- Save through the host's `host.auth.save` contract, not direct writes to the host auth directory. API key credentials do not use OAuth refresh.

### Localization

- Support `zh`, `zh-Hant`, `en` and `ms`. Read the same-origin direct parent's `html.lang` and observe changes; never read storage or private account state to infer language.
- Normalize locale variants such as zh-CN, zh-HK, zh-TW and ms-MY. Standalone/cross-origin pages use browser language, then English. Do not claim a standalone page knows the panel's manually selected language.
- Language changes must not replace form controls, clear entered keys/regions or cancel an active request. Translate static labels, inline status and validation messages; update the document language and title.
- Disconnect observers on pagehide and restore them on pageshow. Do not add polling, language requests or popups.

### Routing, quota and prices

- Track Standard/Core 5h, 7d and 30d pools separately. Exhausting one pool must not disable the other.
- Failed quota reads must not invent full or empty quota. Do not enable paid Extra Usage or automatically switch keys for a failed request.
- Preserve original instructions, history, tools, caches and usage. Do not report refusals, truncated streams or missing terminal events as success.
- Preserve HTTPS, region, trusted-host and public-address checks. Do not broaden `allowed_hosts` to bypass validation. Host callbacks lack DNS pinning/per-redirect validation; do not claim complete SSRF protection.
- Reference prices and multipliers are not actual charges. Do not use them to change host or downstream billing.

## Sensitive data and deployment

- Never print keys, tokens, auth JSON or credential-bearing environment values. Never commit `.env`, account files, generated headers or binaries.
- Do not create backups unnecessarily. Follow the relevant operations repository's current backup rules, scope and user authorization; distinguish deployment rollback material from credential backups. Restrict sensitive directories/files to 0700/0600 and verify integrity without displaying contents.
- Do not initiate real sign-in, authorization or inference on your own. Prefer offline checks and authorized read-only pages, model/quota endpoints. Real account calls require explicit authorization.
- Building does not authorize deployment. Read operations constraints, inspect the host, present the required dry-run diff and obtain approval before changing live configuration.
- Use versioned library paths and native hot reload; never overwrite a mapped library. Routine updates must not restart CPA. Check actual path/metadata, process start time and credential integrity; preserve other plugins, accounts, routing and billing.
- OAuth may naturally refresh during verification. Report resulting hash changes honestly; never restore spent tokens to force equality.
- User-created accounts are not test fixtures. Do not clear, migrate or replace them without explicit authorization.

## Versioning and publication

- Keep `go/dispatch.go`'s `pluginVersion` and `go/assets/omc.json`'s `plugin_version` equal as exact `X.Y.Z`; a release tag is the matching `vX.Y.Z`. Do not duplicate the release number in user READMEs.
- Use a new build version for changed user-visible behavior. Do not publish different behavior under the same released version.
- Do not commit, push, tag or publish unless requested. Check remotes and repository-local Git identity before those actions. Do not change global identity, amend or rewrite history, or discard user changes.
- Preserve third-party licenses. A repository URL in metadata is not evidence that a public release exists.
