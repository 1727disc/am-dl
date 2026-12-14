import importlib.util
import io
import json
import sys
import tempfile
import types
import unittest
from pathlib import Path
from unittest.mock import patch
from unittest.mock import Mock

spec = importlib.util.spec_from_file_location("amdl_hiro_bridge", Path(__file__).with_name("bridge.py"))
bridge = importlib.util.module_from_spec(spec)
spec.loader.exec_module(bridge)
sys.path.insert(0, str(Path(__file__).resolve().parent / "vendor"))


class SetupTests(unittest.TestCase):
    def test_setup_provisions_then_logs_in(self):
        with tempfile.TemporaryDirectory() as state:
            calls = []
            fake = types.ModuleType("hiro.cli")
            fake.main = lambda args: calls.append(args) or 0
            with patch.dict(sys.modules, {"hiro.cli": fake}), patch.object(sys, "argv", ["bridge", "setup", "--state", state]), patch("builtins.input", return_value="test@example.invalid"):
                self.assertEqual(bridge.main(), 0)
            self.assertEqual([c[0] for c in calls], ["device", "login"])
            self.assertIn(str(Path(state) / "session.json"), calls[1])

    def test_setup_reuses_device_and_stops_on_login_failure(self):
        with tempfile.TemporaryDirectory() as state:
            Path(state, "device.json").touch()
            calls = []
            fake = types.ModuleType("hiro.cli")
            fake.main = lambda args: calls.append(args) or 2
            with patch.dict(sys.modules, {"hiro.cli": fake}), patch.object(sys, "argv", ["bridge", "setup", "--state", state]), patch("builtins.input", return_value="test@example.invalid"):
                self.assertEqual(bridge.main(), 2)
            self.assertEqual([c[0] for c in calls], ["login"])


class RequestTests(unittest.TestCase):
    def test_webplayback_song_list_response_and_headers(self):
        from hiro.live import request_master_playlist

        for item, expected in [
            ({"hls-playlist-url": "https://example.test/video.m3u8"}, "https://example.test/video.m3u8"),
            ({"assets": [{"flavor": "28:ctrp256", "URL": "https://example.test/audio.m3u8"}]}, "https://example.test/audio.m3u8"),
        ]:
            http = Mock(return_value=types.SimpleNamespace(status=200, body=json.dumps({"songList": [item]}).encode()))
            self.assertEqual(request_master_playlist(http, "dev", "media", "123", "browser"), expected)
            self.assertEqual(http.call_args.args[2]["X-Apple-Music-User-Token"], "media")

    def test_webplayback_reports_rejection_without_response_body(self):
        from hiro.errors import PlaylistError
        from hiro.live import request_master_playlist

        response = {"failureType": "2002", "customerMessage": "private detail"}
        http = Mock(return_value=types.SimpleNamespace(status=200, body=json.dumps(response).encode()))
        with self.assertRaises(PlaylistError) as error:
            request_master_playlist(http, "dev", "media", "123", "browser")
        self.assertNotIn("private detail", str(error.exception))
        self.assertEqual(error.exception.detail["failure_type"], "2002")

    def test_webplayback_uses_hiro_session_tokens(self):
        runtime = Mock()
        runtime.user_agent = "test-agent"
        ctx = {"session": types.SimpleNamespace(user_agent="session-agent"), "traced_http": Mock()}
        runtime._prepare_run_context.return_value = ctx
        runtime._ensure_amp_lyrics_tokens.return_value = ("developer-test", "media-test", None)
        request = {"operation": "webplayback", "state": "/tmp/test-state", "adam_id": "123"}
        output = io.StringIO()
        with patch("hiro.runtime.Runtime.create", return_value=runtime), patch("hiro.live.request_master_playlist", return_value="https://example.test/master.m3u8") as playback, patch.object(sys, "argv", ["bridge"]), patch.object(sys, "stdin", io.StringIO(json.dumps(request))), patch.object(sys, "stdout", output):
            self.assertEqual(bridge.main(), 0)
        self.assertEqual(json.loads(output.getvalue()), {"playlist_url": "https://example.test/master.m3u8"})
        playback.assert_called_once_with(ctx["traced_http"], "developer-test", "media-test", "123", bridge.WEBPLAYBACK_USER_AGENT)

    def test_webplayback_refreshes_rejected_cached_credentials(self):
        from hiro.errors import PlaylistError

        runtime = Mock()
        runtime.user_agent = "test-agent"
        ctx = {"session": types.SimpleNamespace(user_agent=""), "traced_http": Mock(), "media_user_token_source": "cache"}
        runtime._prepare_run_context.return_value = ctx
        runtime._ensure_amp_lyrics_tokens.side_effect = [("dev", "old", None), ("dev", "fresh", None)]
        request = {"operation": "webplayback", "state": "/tmp/test-state", "adam_id": "123"}
        output = io.StringIO()
        with patch("hiro.runtime.Runtime.create", return_value=runtime), patch("hiro.live.request_master_playlist", side_effect=[PlaylistError("webPlayback HTTP 401"), "https://example.test/master.m3u8"]), patch.object(sys, "argv", ["bridge"]), patch.object(sys, "stdin", io.StringIO(json.dumps(request))), patch.object(sys, "stdout", output):
            self.assertEqual(bridge.main(), 0)
        self.assertEqual(json.loads(output.getvalue())["playlist_url"], "https://example.test/master.m3u8")
        self.assertTrue(runtime._ensure_amp_lyrics_tokens.call_args.kwargs["force_refresh"])

    def test_tokens_use_cached_or_refresh_on_request(self):
        runtime = Mock()
        runtime._prepare_run_context.return_value = {}
        runtime._ensure_amp_lyrics_tokens.return_value = ("developer-test", "media-test", None)
        for operation in ("tokens", "tokens_refresh"):
            request = {"operation": operation, "state": "/tmp/test-state"}
            output = io.StringIO()
            with patch("hiro.runtime.Runtime.create", return_value=runtime), patch.object(sys, "argv", ["bridge"]), patch.object(sys, "stdin", io.StringIO(json.dumps(request))), patch.object(sys, "stdout", output):
                self.assertEqual(bridge.main(), 0)
            self.assertEqual(json.loads(output.getvalue()), {"authorization_token": "developer-test", "media_user_token": "media-test"})
            self.assertEqual(runtime._ensure_amp_lyrics_tokens.call_args.kwargs["force_refresh"], operation == "tokens_refresh")

    def test_lyrics_retries_rejected_cached_token(self):
        from hiro.errors import FpsError

        runtime = Mock()
        ctx = {"session": types.SimpleNamespace(storefront="us"), "traced_http": Mock(), "media_user_token_source": "cache"}
        runtime._prepare_run_context.return_value = ctx
        runtime._ensure_amp_lyrics_tokens.side_effect = [("dev", "stale", None), ("dev", "fresh", None)]
        request = {"operation": "lyrics", "state": "/tmp/test-state", "adam_id": "123"}
        output = io.StringIO()
        with patch("hiro.runtime.Runtime.create", return_value=runtime), patch("hiro.live.fetch_amp_lyrics", side_effect=[FpsError("rejected"), {"ttml": "<tt/>"}]), patch.object(sys, "argv", ["bridge"]), patch.object(sys, "stdin", io.StringIO(json.dumps(request))), patch.object(sys, "stdout", output):
            self.assertEqual(bridge.main(), 0)
        self.assertEqual(json.loads(output.getvalue()), {"lyrics": "<tt/>"})
        self.assertEqual(runtime._ensure_amp_lyrics_tokens.call_count, 2)

    def test_inline_response_is_only_used_when_requested(self):
        runtime = Mock()
        profile = types.SimpleNamespace(guid="guid", store_id="store")
        ctx = {"client": Mock(), "session": types.SimpleNamespace(guid="guid"), "store_profile": profile}
        runtime._prepare_run_context.return_value = ctx
        runtime._ensure_run_certificate.return_value = (b"cert", {})
        material = types.SimpleNamespace(key=bytes(16), iv=bytes(16))
        for allowed in (False, True):
            request = {"operation": "key", "state": "/tmp/test-state", "adam_id": "123", "key_uri": "skd://example", "allow_inline": allowed}
            with patch("hiro.runtime.Runtime.create", return_value=runtime), patch("hiro.subplayback.dispatch_document", return_value={}), patch("hiro.subplayback.content_key", return_value=b"inline"), patch("hiro.live.request_ckc", return_value=material) as acquire, patch.object(sys, "argv", ["bridge"]), patch.object(sys, "stdin", io.StringIO(json.dumps(request))), patch.object(sys, "stdout", io.StringIO()):
                self.assertEqual(bridge.main(), 0)
            self.assertEqual(acquire.call_args.kwargs["ckc"], b"inline" if allowed else None)


if __name__ == "__main__":
    unittest.main()
