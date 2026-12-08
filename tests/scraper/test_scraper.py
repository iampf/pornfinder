"""Stage-1 smoke: one-shot scraper entrypoint runs in --dry-run mode.
Stage-3 replaces this with fixture-driven static/JS engine tests."""
import subprocess, sys

def test_scraper_dry_run_smoke():
    r = subprocess.run(
        [sys.executable, "scraper/main.py", "--dry-run", "--source-id", "0"],
        capture_output=True, text=True, cwd=".",
    )
    assert r.returncode == 0, r.stdout + r.stderr
    assert "dry_run" in r.stdout.lower(), r.stdout
