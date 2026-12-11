# Model multipliers and reference prices

Factory quota multipliers and API reference prices in USD are separate datasets.
This plugin provides them as model descriptions, without writing them to the
host's billing multiplier fields.

## Data and units

| Data file | Meaning | Unit |
| --- | --- | --- |
| `rate` in `catalog.json` | Factory token multiplier: the quota consumption multiplier | Relative multiplier |
| `reference-prices.json` | API reference prices for the same model under its original provider on models.dev | USD / million tokens |

The reference-price snapshot was collected on 2026-11-13 and covers 41 of the 59
model entries in that snapshot. The rest are marked unknown; prices for similar
models are not used to fill gaps. Missing cache prices remain `null`, not 0, which
would imply that caching is free. Context-length pricing tiers are retained in the
raw data; summaries show the base tier and note that tiered pricing exists.

Reference prices are not Factory's actual bill and do not override the host's own
price tables.

## Display

CPA's `ModelInfo.DisplayName` contains only the model name. Quota multipliers,
reference prices, source dates and the complete `cost` / `tiers` data remain in the
model `Description` and data files. The host decides whether the panel displays
these fields. Model request IDs use `factory/...`.

## Sources

- **API reference prices**: [models.dev/api.json](https://models.dev/api.json),
  collected on 2026-11-13. The SHA-256 of the complete response is
  `d8d6a6c7d851b6985de7651fd2fa87355b0896b43dc170e923eb7f4ebb97d065`.
- Each record retains its provider/model path. Only original-provider entries
  such as anthropic, openai, google, xai, zai, moonshotai, alibaba, minimax and
  mistral are used. Dots versus hyphens in Fable names and capitalization in
  MiniMax names are handled as explicit spelling aliases, not approximate model
  matches.
- Specialized Nemotron models are not matched to free hosted entries in NVIDIA's
  catalog, to avoid treating free trials as standard prices.
- **Factory multipliers and promotions**: `MODELS` / `PROMOTIONS` in
  `packages/factory/index.mjs` from
  [magpie-community/plugins](https://github.com/magpie-community/plugins) commit
  `7b42e404f5f656d7bfb4aa5c7ddbcd1031264a86`.
  [Factory's model documentation](https://docs.factory.com/models) is used to
  verify what the multipliers mean.

Promotions apply only within the explicit `[from, until)` windows in the source.
After a promotion expires, the base multiplier is restored the next time the model
catalog is read. If the host has cached an old catalog, it must also refresh it.

## Updates

Catalogs and reference prices are compiled into the shared library through
`go:embed`; they do not synchronize automatically online. When maintaining the
data, preserve the sources, collection dates and evidence for exact-model matches.
Run tests and rebuild the shared library, then deploy and reload it through the
host's workflow. Editing external JSON alone or reloading an old shared library
does not update the snapshot.

## Quota display

Factory's Standard and Core pools each use `5h`, `7d` and `30d` windows. Monthly
quota is treated as a fixed 30-day period. The host localizes the window labels;
pool names remain Standard and Core.

When returned by the upstream service, the summary also includes the `Extra Usage`
balance (USD) and the `Extra Usage Enabled` switch (1/0). Fields not returned are
not displayed, and a missing switch is not assumed to be off. This display does
not mean the plugin automatically enables paid fallback.
