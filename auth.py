#!/usr/bin/env python3
"""One-time Spotify PKCE OAuth helper for the cliamp spotify-like plugin.

Opens your browser to authorize `user-library-modify` on http://127.0.0.1:19872/login
(the same redirect URI cliamp's own Spotify provider uses), exchanges the code for a
refresh token, and copies it to your clipboard so you can paste it into:

    cliamp setup plugins.spotify-like
"""

import argparse
import base64
import hashlib
import http.server
import json
import os
import secrets
import shutil
import subprocess
import sys
import urllib.error
import urllib.parse
import urllib.request
import webbrowser

REDIRECT_HOST = "127.0.0.1"
REDIRECT_PORT = 19872
REDIRECT_PATH = "/login"
REDIRECT_URI = f"http://{REDIRECT_HOST}:{REDIRECT_PORT}{REDIRECT_PATH}"
SCOPE = "user-library-modify"
AUTH_URL = "https://accounts.spotify.com/authorize"
TOKEN_URL = "https://accounts.spotify.com/api/token"


def pkce_pair() -> tuple[str, str]:
    verifier = base64.urlsafe_b64encode(secrets.token_bytes(64)).rstrip(b"=").decode("ascii")
    digest = hashlib.sha256(verifier.encode("ascii")).digest()
    challenge = base64.urlsafe_b64encode(digest).rstrip(b"=").decode("ascii")
    return verifier, challenge


def copy_to_clipboard(text: str) -> str | None:
    candidates = [
        (["wl-copy"], "wl-copy"),
        (["xclip", "-selection", "clipboard"], "xclip"),
        (["xsel", "--clipboard", "--input"], "xsel"),
        (["pbcopy"], "pbcopy"),
    ]
    for cmd, name in candidates:
        if shutil.which(cmd[0]):
            try:
                subprocess.run(cmd, input=text.encode("utf-8"), check=True)
                return name
            except subprocess.CalledProcessError:
                continue
    return None


def wait_for_callback(expected_state: str) -> str:
    result: dict[str, str] = {}

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self) -> None:
            parsed = urllib.parse.urlparse(self.path)
            if parsed.path != REDIRECT_PATH:
                self.send_response(404)
                self.end_headers()
                return
            qs = urllib.parse.parse_qs(parsed.query)
            if "error" in qs:
                result["error"] = qs["error"][0]
                body = "Authorization failed. You can close this tab."
            elif qs.get("state", [""])[0] != expected_state:
                result["error"] = "state mismatch"
                body = "State mismatch. You can close this tab."
            elif "code" in qs:
                result["code"] = qs["code"][0]
                body = "Authorized! Return to your terminal and close this tab."
            else:
                result["error"] = "missing code"
                body = "Missing code. You can close this tab."

            self.send_response(200)
            self.send_header("Content-Type", "text/plain; charset=utf-8")
            self.end_headers()
            self.wfile.write(body.encode("utf-8"))

        def log_message(self, format: str, *args: object) -> None:
            return

    server = http.server.HTTPServer((REDIRECT_HOST, REDIRECT_PORT), Handler)
    try:
        while "code" not in result and "error" not in result:
            server.handle_request()
    finally:
        server.server_close()

    if "error" in result:
        raise RuntimeError(f"Spotify authorization failed: {result['error']}")
    return result["code"]


def exchange_code(client_id: str, code: str, verifier: str) -> str:
    data = urllib.parse.urlencode(
        {
            "client_id": client_id,
            "grant_type": "authorization_code",
            "code": code,
            "redirect_uri": REDIRECT_URI,
            "code_verifier": verifier,
        }
    ).encode("utf-8")
    req = urllib.request.Request(
        TOKEN_URL,
        data=data,
        headers={"Content-Type": "application/x-www-form-urlencoded"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(req, timeout=15) as resp:
            payload = json.loads(resp.read().decode("utf-8"))
    except urllib.error.HTTPError as e:
        detail = e.read().decode("utf-8", errors="replace")
        raise RuntimeError(f"Token exchange failed (HTTP {e.code}): {detail}") from e

    refresh_token = payload.get("refresh_token", "")
    if not refresh_token:
        raise RuntimeError("Spotify did not return a refresh_token")
    return refresh_token


def main() -> int:
    parser = argparse.ArgumentParser(description="Authorize cliamp spotify-like plugin with Spotify (PKCE).")
    parser.add_argument("--client-id", help="Spotify Developer App Client ID")
    parser.add_argument("--no-browser", action="store_true", help="Print the auth URL instead of opening a browser")
    parser.add_argument("--print", dest="print_token", action="store_true", help="Print the refresh token to stdout instead of copying to clipboard")
    args = parser.parse_args()

    client_id = (args.client_id or os.environ.get("SPOTIFY_CLIENT_ID") or "").strip()
    if not client_id:
        client_id = input("Spotify Client ID: ").strip()
    if not client_id:
        print("Client ID is required.", file=sys.stderr)
        return 1

    verifier, challenge = pkce_pair()
    state = secrets.token_urlsafe(24)
    params = urllib.parse.urlencode(
        {
            "response_type": "code",
            "client_id": client_id,
            "scope": SCOPE,
            "redirect_uri": REDIRECT_URI,
            "state": state,
            "code_challenge_method": "S256",
            "code_challenge": challenge,
        }
    )
    auth_url = f"{AUTH_URL}?{params}"

    print(f"Listening on {REDIRECT_URI} ...")
    if not args.no_browser:
        webbrowser.open(auth_url)
    print(f"If your browser did not open, visit:\n{auth_url}\n")

    code = wait_for_callback(state)
    refresh_token = exchange_code(client_id, code, verifier)

    if args.print_token:
        print(refresh_token)
        return 0

    tool = copy_to_clipboard(refresh_token)
    if tool:
        print(f"Refresh token copied to clipboard via {tool} (not written to disk).")
        print("Next: run `cliamp plugins setup spotify-like`, enter your Client ID, and paste the Refresh Token.")
    else:
        print("No clipboard tool found (install wl-copy/xclip, or re-run with --print).", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
