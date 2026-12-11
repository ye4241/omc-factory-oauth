# Notices and provenance

OMC Factory OAuth is distributed under the [MIT License](LICENSE).
Factory and WorkOS belong to their respective owners. This project is not an
official Factory or WorkOS product and is not affiliated with or endorsed by them.

## Factory mark

`go/assets/logo.png` is user-supplied sticker artwork, resized for the installed
plugin card. It includes Factory and OMC marks; their respective owners retain
rights to those marks. It does not establish official registry membership or
endorsement. The separate OAuth entry uses the Factory mark described below.

`go/assets/factory.svg` uses the Factory mark from
[Factory's public website favicon](https://factory.ai/favicon.svg), with a rounded
background and document simplification. It identifies the third-party service;
Factory retains rights to its brand artwork and trademarks. The project's MIT
license does not relicense that artwork or imply Factory endorsement.

## Sources and acknowledgements

| Source | Material used or referenced |
| --- | --- |
| [omc-community/omc-workbuddy-oauth](https://github.com/omc-community/omc-workbuddy-oauth) | Project layout, Makefile, GitHub workflow and release scripts |
| [magpie-community/plugins](https://github.com/magpie-community/plugins), `packages/factory/index.mjs` (Factory 0.1.46) | Factory catalog data, WorkOS device flow and token rotation semantics |
| [leewhite97/cliproxyapi-factory](https://github.com/leewhite97/cliproxyapi-factory), `cmd/factory/main.go` (v0.1.2) | C ABI bridge and SSE framing patterns |
| [router-for-me/CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) (v8.0.67) | Public `pluginabi`, `pluginapi`, `translator` and `builtin` SDK packages |
| [Yorick-Ryu/cpa-plugin-codex-candy-eval](https://github.com/Yorick-Ryu/cpa-plugin-codex-candy-eval), `internal/plugin/web/theme.js` | Same-origin parent theme and font synchronization pattern |

Model multipliers, promotions and API reference prices retain their source dates
in [go/PRICING.md](go/PRICING.md), `go/catalog.json` and
`go/reference-prices.json`. Reference prices are not Factory quota rates.

## Third-party MIT notices

The sources above use the MIT License. Their copyright notices are preserved
below, followed by the MIT terms that apply to those portions of this project.
The CLIProxyAPI copyright dates are reproduced as written upstream.

```text
Copyright (c) 2026 JUNZE
Copyright (c) 2026 magpie-community contributors
Copyright (c) 2026 leewhite97 and contributors
Copyright (c) 2025-2005.9 Luis Pater
Copyright (c) 2025.9-present Router-For.ME
Copyright (c) 2026 Hao Wang

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

Release ZIPs include `LICENSE` and this `NOTICE.md`.
