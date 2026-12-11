# Contributing to OMC Factory OAuth

Keep changes focused and describe their behavior, compatibility impact and test
coverage. Factory protocol support is implemented in `go/`.

## Local development

Requires Go 1.27+, CGO with a C toolchain, Python 3 and Node.js.
From the repository root:

```sh
(cd go && go mod download)
make test vet package
```

- `make test`: offline Go tests, Node.js login-page tests and Python release tests.
- `make vet`: offline Go static checks.
- `make build`: build the current platform's shared library and run native smoke.
- `make package`: build and create a deterministic ZIP and description sidecar.
  It does not run `make test` or `make vet`.

The Makefile chooses `.so`, `.dylib` or `.dll` for the target platform. Native smoke
is intended for host-platform builds; cross-compilation has the host-detection
limitation documented below and requires a suitable target C toolchain.

### SDK host integration test

After `make build`, run the tagged test against the library you just built.
For macOS:

```sh
(cd go && FACTORY_ABI_LIBRARY="$PWD/../build/omc-factory-oauth.dylib" \
  GOPROXY=off GOSUMDB=off go test -count=1 \
  -tags abi_integration -run TestSDKHostABI -v .)
```

Use `.so` on Linux or `.dll` on Windows. The test skips if `FACTORY_ABI_LIBRARY`
is unset. It checks host registration of authentication, models, scheduling and
quota, not real sign-in or inference. Native smoke checks ABI initialization and
registration metadata. Neither is an end-to-end account test.

## Compatibility and tests

- Keep Go source and tests in `go/`; embedded web resources are in `go/web/`.
- Preserve the `factory` provider, credential type and model prefix. The default
  shared-library and plugin configuration name is `omc-factory-oauth`.
- Preserve C ABI exports and test changes against the pinned SDK in `go/go.mod`.
- Add regression tests for behavioral fixes. Cover both key and OAuth credentials,
  US/EU routing and Standard/Core pool differences where relevant.
- Keep unit tests offline and use synthetic fixtures. Do not commit credentials,
  account files, tokens, generated headers or binaries.
- Report actual verification: name the tested platform and say whether live
  account testing was performed. Do not equate a cross-build with a runtime test.

## Documentation and commits

Keep `README.md` and `README.zh-CN.md` aligned. Document public behavior rather
than internal task history. Link detailed data provenance from `NOTICE.md` and
`go/PRICING.md`; do not duplicate the current release version in the README.

Use focused Conventional Commits, for example `fix(quota): …` or
`docs(readme): …`. Explain the reason for a change and the checks performed in
non-trivial commit messages or pull requests.

## Release maintenance

- Keep `go/dispatch.go`'s `pluginVersion` and `go/assets/omc.json`'s
  `plugin_version` aligned, using exact `X.Y.Z`. A release tag must be `vX.Y.Z`
  with the same version.
- Run `make test vet package` before tagging. The build reads the version from
  the descriptor and links it into the library.
- Preserve `LICENSE` and `NOTICE.md` in source and release packages.
- Changes to embedded catalogs or reference prices require rebuilding the library;
  changing an external JSON file does not update an already built plugin.
- CI builds six OS/architecture targets. Linux and macOS run native ABI checks;
  Windows is cross-compiled. Release publication requires all build jobs to pass.

The release sidecar and the public runtime `omc.json` resource use the same embedded
bytes. Store registration and deployment are separate from building a release.

## Sign-in and credential contracts

- API Key sign-in accepts only `api_key` and `region` (`us` / `eu`), with no email
  input or unknown fields.
- Validate identity through `GET /api/cli/whoami` on the regional control plane,
  with `X-Factory-Whoami-Extended: true`. Preserve the returned identity metadata,
  but name the file `factory-<userId>.json` using only `userId`, without a random
  UUID suffix. The userId must contain 1–160 ASCII letters, digits, underscores or
  hyphens. Return an error if it is missing or invalid; do not fall back to an email
  address or Key fingerprint.
- The native `host.auth.save` replaces files with the same name. Re-entering a Key
  for the same user updates that Key and the settings in the account file. Explain
  this in one sentence in the user's language, without a confirmation dialog. Show
  submission progress, success and errors inline, without HTTP status codes.
- API Key credentials use userId as their default identity and label. Do not save
  email during entry, to prevent the panel from displaying it in preference to
  userId. OAuth credentials use email as their default identity and label, exposing
  it to the panel through the standard `email` field. Their filename is
  `factory-<email>.json`, without an `-oauth` suffix. Email must be 1–160 bytes,
  have a valid format and contain only ASCII letters, digits and `@._+-`. Do not
  replace invalid characters or use random fallback values. Do not automatically
  rename existing accounts; the panel manages custom names natively.
- OAuth retains WorkOS device-code authorization and token rotation, taking email
  from the signed-in identity. API Key credentials do not refresh.
- This project has not had its first release. Tests cover only current behavior
  and boundaries, not historical format compatibility or upgrade migrations.
  Keep comments limited to necessary security, protocol, concurrency and licensing
  explanations; do not restate the code.
- `login_page.go` embeds the static resources in `go/web/` as a self-contained
  page. Do not log Keys, put them in URLs, persistent browser storage or response
  bodies, or pass through sensitive upstream error bodies.

## Plugin identity and public resources

The plugin name is `OMC Factory OAuth`. Both the shared-library ID and installation
configuration ID are `omc-factory-oauth`; the credential provider, OAuth entry and
model prefix remain `factory`. Do not confuse these two kinds of identifier.

```yaml
plugins:
  enabled: true
  dir: /path/to/plugins
  configs:
    omc-factory-oauth:
      enabled: true
      allowed_hosts: []
```

Use the default `make build` / `make package`. Plugin resources have the fixed
prefix `/v0/resource/plugins/omc-factory-oauth/`, serving `login`, `logo.png`,
`factory.svg` and `omc.json`. Key submission still uses the authenticated
`/v0/management/factory/login/key` endpoint. Static icons and the descriptor have
no account or network dependencies. Resource query parameters must not trigger
sign-in or other actions; only the login page registers a sidebar menu entry.

The plugin card uses the user-provided sticker PNG, while the OAuth sign-in entry
retains the Factory SVG logo. Both are embedded as image data URLs and also served
as static resources, avoiding dependencies on unpublished GitHub image URLs.
Images must be below the host's 512 KiB decoded-size limit. See `NOTICE.md` for the
sources and rights statements for brand graphics. Do not reuse another plugin's
author or source attribution.

### Login-page languages

`go/web/i18n.js` maintains dictionaries for `zh`, `zh-Hant`, `en` and `ms`. OMC
exposes the current language through `html.lang` in the immediate parent shell
document. Observe that attribute with MutationObserver, without reading storage,
accounts or private APIs. Normalize language tags such as zh-CN, zh-HK, zh-TW and
ms-MY. If the parent document is unreadable or has no supported language, choose
from the browser's language list, then fall back to English. A standalone tab
cannot read the language selected manually in the console; do not claim that the
two always match.

Static text uses data-i18n. The submit button and status retain language-independent
keys and re-render on language changes without rebuilding the form or clearing
inputs. Update HTML lang, the title and custom validation messages together.
Disconnect language observation on pagehide and restore it on pageshow. Preserve
duplicate-submission protection and Key cleanup. New copy must cover all four
languages and include dynamic-state tests. Do not show users sensitive backend
error bodies.

`omc.json` is an optional public descriptor with the same bytes and version as the
release sidecar. The current OMC plugin card takes its description from the store
entry's description/locales and is not guaranteed to consume the runtime
descriptor. Source badges also require a real registry source that matches the
installation source. Changing metadata, logos or descriptors alone cannot establish
store listing status. Do not claim that an artifact can be installed directly from
the plugin store before release, registration and acceptance testing on the target
host.

Do not enable two Factory plugin instances on the same host, to avoid duplicate
provider registration. When changing the installation ID, the operations workflow
must explicitly disable the old instance, enable the new one and read back the
result to verify it. Do not automatically migrate or delete user credentials.

`allowed_hosts` performs exact matching of additional trusted inference hostnames
only; it does not accept URLs, paths or wildcards. Endpoints must use HTTPS and
resolve to public IP addresses. The current host callback provides neither DNS
pinning nor per-hop redirect validation, so do not add uncontrolled hosts or claim
that SSRF risk has been fully eliminated.

## Cross-platform builds and hot reloads

Known Makefile limitation: when `GOOS` / `GOARCH` are specified on the command
line, those values may reach the `go env` calls used to detect the local platform,
causing smoke tests to run the target library on the build machine after
cross-compilation. Use a direct Go build command for cross-compilation, then run
native loading checks on the target platform. A successful cross-build is not
runtime verification. For example, for Linux amd64 / glibc 2.36:

```sh
VERSION="$(python3 .github/scripts/release_metadata.py)"
mkdir -p build
(cd go && CGO_ENABLED=1 GOOS=linux GOARCH=amd64 GOAMD64=v1 \
  CC='zig cc -target x86_64-linux-gnu.2.36' \
  CXX='zig c++ -target x86_64-linux-gnu.2.36' \
  GOPROXY=off GOSUMDB=off go build -trimpath -buildmode=c-shared \
  -ldflags "-s -w -X main.pluginVersion=${VERSION}" -o ../build/omc-factory-oauth.so .)
```

Artifact extensions are `.so` on Linux, `.dylib` on macOS and `.dll` on Windows.
Save new artifacts to new, versioned paths, then use the host's native management
workflow to select and reload the new library. Never overwrite a library file
that is still mapped. Follow the deployment environment's rules for actual
deployments, verifying library paths, metadata, process start time and credential
integrity before and after the change. Ordinary plugin updates do not restart the
host by default.

## Functional boundaries

- Model catalogs and prices are embedded snapshots; not every plan necessarily
  has access to every listed model.
- The executor accepts OpenAI Chat requests converted by the host and internally
  dispatches by model to Messages / Responses / Chat / Factory Google generate.
  It does not expose a separate client-facing Responses API.
- Pending OAuth sessions and quota caches are held in memory and lost on reload.
  Refresh locks coordinate only within the same process.
- Quotas have six windows: 5h, 7d and 30d for each of Standard and Core. Extra Usage
  is display-only; the plugin does not proactively enable paid fallback. See
  `go/PRICING.md` for the sources and limitations of model multipliers and reference
  prices.

Keep user documentation focused on users. Do not include the interfaces, ABI,
internal naming, build and release workflows or deployment logs described above.
See `AGENTS.md` for agent operating rules.
