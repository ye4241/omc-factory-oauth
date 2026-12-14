# OMC Factory OAuth

Sign in to your Factory account from
[Oh My CPA](https://github.com/WizisCool/oh-my-cpa), or a plugin-enabled
[CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) installation.
No separate service or Factory client is needed.

[English](README.md) · [简体中文](README.zh-CN.md)

## Features

- **Multilingual sign-in page**: Simplified Chinese, Traditional Chinese, English
  and Malay, following the panel language in OMC.
- **Two ways to sign in**: use a Factory API key or authorize in your browser with OAuth.
- **US and EU accounts**: select your account's region when signing in.
- **Use models in your existing client**: streaming chat, tool calls and usage reporting.
- **See quota in your panel**: Standard and Core limits for the 5-hour, weekly and
  monthly windows, plus any Extra Usage balance reported by Factory.
- **Separate quota pools**: exhausting one pool does not disable another pool with quota remaining.
- **No automatic paid fallback**: the plugin does not enable Extra Usage or retry
  failed requests with another key.

## Installation

1. Use Oh My CPA or CLIProxyAPI with native plugin support.
2. If a release package is available, choose the one for your system and install
   and enable it using your panel or your administrator's instructions.
3. Check that **Factory** appears in the panel, then add your account.

If no suitable package is available, ask your administrator to build from source.
See the [development and build guide](CONTRIBUTING.md).

## Sign in

### API key

1. Open **Factory** in the panel sidebar.
2. Enter your Factory API key and choose **US** or **EU**. US is the default.
3. Select **Verify and add** and wait for the result on the page.

No email input is required. API key accounts use your Factory user ID, while OAuth
accounts use your email, making them easy to distinguish. You can change the display
name in the panel later. Adding the same account again updates the account and its
settings for that sign-in method instead of creating another copy. API key and
OAuth accounts are stored separately and do not overwrite each other.

### OAuth

1. Open **OAuth Management** in your panel and choose **Factory**.
2. Follow the link, enter the device code and complete sign-in and authorization.
3. Return to the panel and wait for the account to be added.

There is no need to copy tokens or enter a callback URL. Once authorized, sign-in
renewal is handled automatically.

## Usage and quota

After adding an account, select an available Factory model in your existing
client. Check quota in the panel's account list and refresh to get the latest status.

- Model access depends on your Factory plan and account permissions. A listed
  model is not a guarantee of access.
- Model IDs use the `factory/` prefix by default. You can customize or clear it
  via the plugin's `model_prefix` setting (clearing it may overlap with model
  names from other providers).
- Standard and Core have separate limits. An exhausted pool temporarily prevents
  that account from serving the corresponding models.
- Extra Usage availability and balance come from Factory. The plugin displays
  them without changing your paid usage settings.
- Reference prices are informational, not Factory's actual charges. They do not
  change your existing billing settings.

## Troubleshooting

**Key verification failed?** Check that the full key was entered, the selected
region matches your account, and the network is reachable.

**Authorization interrupted?** Start again from OAuth Management. Pending
sign-ins do not survive a plugin reload.

**How do I protect my account?** Enter keys only in a trusted management panel.
Never share keys, authorization tokens or account files in public repositories,
issues or screenshots.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for development, tests and builds, and
[AGENTS.md](AGENTS.md) for agent instructions.

## Acknowledgements

Thanks to the contributors of [magpie-community/plugins](https://github.com/magpie-community/plugins/tree/main/packages/factory).
Their Factory plugin was the primary reference for device sign-in, token refresh,
the model catalog and quota tracking.

See [NOTICE.md](NOTICE.md) for other sources and third-party licenses.

## License

[MIT](LICENSE)
