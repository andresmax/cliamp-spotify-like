# cliamp-spotify-like

A WebAssembly plugin for [`cliamp`](https://github.com/bjarneo/cliamp) (v3+) that lets you press a single key (**`n`**) while listening to any track or live radio stream to add it to your Spotify **Liked Songs**.

## Features

- **Single-key shortcut (`n`)** on the main screen (shown in `Ctrl+K` / `?` under **Plugins**).
- **Works with live radio streams** — reads ICY `stream_title` metadata (e.g. `Artist1, Artist2 & Artist3 - Track`) instead of the radio station name.
- **Works with local files, YouTube, and Spotify tracks** — uses `spotify:track:` URIs directly when available, otherwise searches Spotify and picks the best normalized artist/title match.
- **Zero hardcoded credentials** — uses Spotify OAuth2 PKCE with your own Spotify Developer App Client ID and stores your refresh token in `cliamp`'s built-in credential store.
- **Automatic token caching & rotation** — caches short-lived access tokens in plugin storage and persists rotated refresh tokens automatically.
- **Instant status feedback** — displays `♥ Saved to Spotify: Artist - Track` directly on `cliamp`'s status line.

> **Why `n`?** In `cliamp` v3.1, 25 of the 26 lowercase letters are reserved by core keybindings—`n` is the only unreserved single letter.

## Install

### Option 1: Install from GitHub Releases (recommended)

```bash
cliamp plugins install andresmax/cliamp-spotify-like
cliamp plugins enable spotify-like
```

### Option 2: Build from source

Requires Go 1.26+ and `cliamp` v3+.

```bash
git clone https://github.com/andresmax/cliamp-spotify-like.git
cd cliamp-spotify-like
cliamp plugins build .
cliamp plugins install ./spotify-like.wasm
cliamp plugins enable spotify-like
```

## One-time Spotify Setup

`cliamp` sandboxes plugins from reading `~/.config/cliamp/spotify_credentials.json`, so this plugin stores its own PKCE refresh token via `cliamp`'s credential store. It uses the same redirect URI as `cliamp`'s built-in Spotify provider, so a single Spotify Developer App works for both.

1. Go to the [Spotify Developer Dashboard](https://developer.spotify.com/dashboard) and create an app:
   - **Redirect URI:** `http://127.0.0.1:19872/login`
   - **APIs used:** check **Web API**
   - Copy your **Client ID** (no Client Secret is needed).

2. Run the included PKCE auth helper (Python 3 stdlib only, zero dependencies):

   ```bash
   # If you cloned the repo:
   ./auth.py --client-id YOUR_CLIENT_ID

   # Or download and run directly:
   curl -fsSL https://raw.githubusercontent.com/andresmax/cliamp-spotify-like/main/auth.py -o auth.py
   python3 auth.py --client-id YOUR_CLIENT_ID
   ```

   This opens Spotify's authorization page for the `user-library-modify` scope, completes the local callback on `127.0.0.1:19872`, and copies the resulting refresh token to your clipboard (`wl-copy`, `xclip`, `xsel`, or `pbcopy`) without writing it to disk. Pass `--print` if you don't have a clipboard tool.

3. Configure the plugin in `cliamp`:

   ```bash
   cliamp plugins setup spotify-like
   ```

   - Paste your **Spotify Client ID**, press `Enter`.
   - Paste your **Spotify Refresh Token** from your clipboard.
   - Press `Ctrl+S` to save, then restart `cliamp`.

## Usage

- Play any radio stream or track in `cliamp` and press **`n`**.
- You can also trigger it from the CLI or scripts:
  ```bash
  cliamp plugins call spotify-like like
  ```

## Permissions & Security

Declared in [`plugin.json`](plugin.json):

| Permission | Why it's needed |
| --- | --- |
| `keymap` | Bind the `n` key on the main screen |
| `http` | Call `accounts.spotify.com/api/token` and `api.spotify.com` (`/v1/search`, `/v1/me/library`) |
| `credentials` | Read and update the `refresh_token` in `cliamp`'s credential store |

No filesystem (`fs`), shell (`exec`), or playback control (`control`) permissions are requested.

## Troubleshooting

Check plugin logs if a track isn't found or authentication fails:

```bash
cliamp plugins logs spotify-like
```

- **Auth expired (`HTTP 401`):** re-run `auth.py` and paste the new refresh token in `cliamp plugins setup spotify-like`.
- **Missing scope (`HTTP 403`):** make sure your Spotify app has **Web API** enabled and re-run `auth.py` so `user-library-modify` is granted.
- **Rate limited (`HTTP 429`):** wait a moment and try again.

## License

[MIT](LICENSE)
