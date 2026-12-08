#!/usr/bin/env python3
"""Serve the UI build for local or VPN previews, with SPA routing and asset caching.

Build with `npm run build` first. ORDOS_BOARD_HOST defaults to loopback; set it to the
intended VPN address for a shared preview. This server provides no authentication.
"""

import os
import sys
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

build_directory = Path(__file__).resolve().parent.parent / "build" / "ordos-board" / "dist"

# Revalidate HTML so it references the assets from the current build.
asset_cache = "public, max-age=31536000, immutable"
document_cache = "no-cache"


class PreviewHandler(SimpleHTTPRequestHandler):
    def send_head(self):
        request_path = self.path.split("?", 1)[0].split("#", 1)[0]
        file_path = build_directory / request_path.lstrip("/")
        # Extensionless application routes use the SPA entrypoint.
        if not file_path.is_file() and "." not in Path(request_path).name:
            self.path = "/index.html"
        return super().send_head()

    def end_headers(self):
        request_path = self.path.split("?", 1)[0]
        self.send_header("Cache-Control", asset_cache if request_path.startswith("/assets/") else document_cache)
        super().end_headers()

    def log_message(self, format, *args):
        # Bound request text; the standard handler also escapes control characters.
        super().log_message("%s", (format % args)[:512])


def main() -> int:
    if not (build_directory / "index.html").is_file():
        sys.stderr.write("UI build is missing: run `npm run build` first\n")
        return 1
    host = os.environ.get("ORDOS_BOARD_HOST", "127.0.0.1")
    port = int(os.environ.get("ORDOS_BOARD_PORT", "4173"))
    server = ThreadingHTTPServer((host, port), partial(PreviewHandler, directory=str(build_directory)))
    sys.stderr.write("ordos-board · http://%s:%d\n" % (host, port))
    server.serve_forever()
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
