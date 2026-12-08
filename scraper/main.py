#!/usr/bin/env python3
"""One-shot video scraper entrypoint. Full static/JS engines + self-heal in stage 3."""
import argparse
import os
import sys


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--source-id", type=int, default=0)
    ap.add_argument("--selectors", default="", help="JSON overrides for dry-run verification")
    ap.add_argument("--dry-run", action="store_true", help="parse-only; no DB write, no cache clear")
    args = ap.parse_args()

    web_api = os.environ.get("WEB_API", "")
    api_key = bool(os.environ.get("API_KEY"))
    print(f"[scraper] stub source_id={args.source_id} dry_run={args.dry_run}")
    print(f"[scraper] WEB_API={web_api!r} API_KEY_set={api_key}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
