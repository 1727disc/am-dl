"""Local Hiro authentication and license bridge for the Go downloader.

The JSON protocol uses stdin/stdout, never command-line arguments, for key
material. Diagnostics are written to stderr by Hiro.
"""
from __future__ import annotations

import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent / "vendor"))

WEBPLAYBACK_USER_AGENT = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36"


def main() -> int:
    if len(sys.argv) > 1 and sys.argv[1] == "setup":
        import argparse
        from hiro.cli import main as hiro_main

        parser = argparse.ArgumentParser(description="Set up a local Hiro device and sign in.")
        parser.add_argument("--state", required=True)
        args = parser.parse_args(sys.argv[2:])
        email = input("Apple account email: ").strip()
        if not email:
            print("An account email is required.", file=sys.stderr)
            return 1
        if not (Path(args.state) / "device.json").is_file():
            result = hiro_main(["device", "new", "--state", args.state, "--username", email])
            if result:
                return result
        else:
            print("Using the existing device profile.")
        result = hiro_main([
            "login", "--state", args.state, "--email", email,
            "--session-out", str(Path(args.state) / "session.json"),
        ])
        if not result:
            print("Hiro setup complete. The downloader will use this session automatically.")
        return result

    if len(sys.argv) > 1 and sys.argv[1] in ("login", "device"):
        from hiro.cli import main as hiro_main

        return hiro_main(sys.argv[1:])

    from hiro.live import fetch_amp_lyrics, request_ckc, request_master_playlist, storefront_country_code
    from hiro.errors import FpsError, PlaylistError
    from hiro.runtime import Runtime
    from hiro.subplayback import content_key, dispatch_document, playlist_url

    request = json.load(sys.stdin)
    runtime = Runtime.create(request["state"], store_state=request["state"])
    ctx = runtime._prepare_run_context(store_state=request["state"])
    operation = request["operation"]
    if operation in ("tokens", "tokens_refresh"):
        developer, media, _ = runtime._ensure_amp_lyrics_tokens(ctx, force_refresh=operation == "tokens_refresh")
        if (not developer or not media) and operation == "tokens":
            developer, media, _ = runtime._ensure_amp_lyrics_tokens(ctx, force_refresh=True)
        if not developer or not media:
            raise RuntimeError("Hiro could not prepare library credentials; sign in again")
        result = {"authorization_token": developer, "media_user_token": media}
    elif operation == "lyrics":
        developer, media, reason = runtime._ensure_amp_lyrics_tokens(ctx)
        if not developer or not media:
            raise RuntimeError(reason or "lyrics authentication is unavailable")
        storefront = storefront_country_code(getattr(ctx["session"], "storefront", None))
        try:
            lyrics = fetch_amp_lyrics(ctx["traced_http"], request["adam_id"], storefront, developer, media)
        except FpsError:
            if ctx.get("media_user_token_source") != "cache":
                raise
            developer, media, reason = runtime._ensure_amp_lyrics_tokens(ctx, force_refresh=True)
            if not developer or not media:
                raise RuntimeError(reason or "lyrics authentication refresh failed")
            lyrics = fetch_amp_lyrics(ctx["traced_http"], request["adam_id"], storefront, developer, media)
        result = {"lyrics": lyrics.get("ttml", "") if lyrics else ""}
    elif operation == "webplayback":
        developer, media, _ = runtime._ensure_amp_lyrics_tokens(ctx)
        if not developer or not media:
            raise RuntimeError("Hiro could not prepare web playback credentials; sign in again")
        try:
            url = request_master_playlist(ctx["traced_http"], developer, media, request["adam_id"], WEBPLAYBACK_USER_AGENT)
        except PlaylistError as exc:
            rejected = bool(exc.args and exc.args[0] in ("webPlayback HTTP 401", "webPlayback HTTP 403")) or exc.detail.get("failure_type") == "2002"
            if ctx.get("media_user_token_source") != "cache" or not rejected:
                raise
            developer, media, _ = runtime._ensure_amp_lyrics_tokens(ctx, force_refresh=True)
            if not developer or not media:
                raise RuntimeError("Hiro could not refresh web playback credentials; sign in again")
            url = request_master_playlist(ctx["traced_http"], developer, media, request["adam_id"], WEBPLAYBACK_USER_AGENT)
        result = {"playlist_url": url}
    elif operation in ("playlist", "key"):
        document = dispatch_document(ctx["client"], ctx["session"], ctx["store_profile"], request["adam_id"])
    else:
        raise ValueError("unsupported bridge operation")
    if operation == "playlist":
        result = {"playlist_url": playlist_url(document)}
    elif operation == "key":
        certificate, _ = runtime._ensure_run_certificate(ctx)
        profile = ctx["store_profile"]
        session = ctx["session"]
        material = request_ckc(
            ctx["client"], session, request["key_uri"], request["adam_id"],
            certificate, getattr(profile, "guid", None) or session.guid or profile.store_id,
            ckc=content_key(document) if request.get("allow_inline", False) else None,
        )
        result = {"key": material.key.hex(), "iv": material.iv.hex()}
    json.dump(result, sys.stdout)
    sys.stdout.write("\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
