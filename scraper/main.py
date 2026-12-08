#!/usr/bin/env python3
"""One-shot dual-engine video scraper (static httpx+bs4 OR low-mem Playwright).

Reads `sources` (status=active) from the shared SQLite DB, scrapes each source,
applies the source's `selectors_json`, health-checks the parse, incrementally
upserts new videos, and pokes the web service to clear its in-memory cache.

Usage (docker compose run --rm scraper):
  python main.py                          # scrape all active sources
  python main.py --source-id 3            # scrape one source
  python main.py --source-id 3 --dry-run       --selectors '{json}'                # parse-only self-heal verification

Environment:
  DB_PATH     shared SQLite path (default /data/app.db)
  WEB_API     web base url for cache-clear (default http://web:8080)
  API_KEY     X-API-KEY for the web internal API
  GH_REPO     owner/repo for `scraper-broken` issues (optional)
  GH_TOKEN    token for `gh`/GitHub API (optional)
  HTTP_TIMEOUT, UA  optional tuning
"""
import argparse
import json
import os
import re
import shutil
import sqlite3
import subprocess
import sys
import time

DEFAULT_SELECTORS = {"item_container": "", "title": "", "video_url": "",
                     "thumbnail_url": "", "duration": "", "tags": "", "category": ""}

UA = os.environ.get("UA", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 "
                        "(KHTML, like Gecko) Chrome/120.0 Safari/537.36")


# --------------------------------------------------------------------------- #
# selectors
# --------------------------------------------------------------------------- #
def load_selectors(raw_json, override_json=""):
    sel = dict(DEFAULT_SELECTORS)
    if raw_json:
        try:
            sel.update(json.loads(raw_json))
        except Exception as e:
            print(f"[scraper] WARN selectors_json parse failed: {e}")
    if override_json:
        sel.update(json.loads(override_json))
    return sel


def _css_first(scope, selector, attr=None):
    if not selector:
        return None
    el = scope.select_one(selector)
    if el is None:
        return None
    if attr:
        return el.get_text(strip=True) if attr == "text" else el.get(attr)
    return el


def parse_items(html, sel):
    from bs4 import BeautifulSoup
    from urllib.parse import urljoin
    soup = BeautifulSoup(html, "lxml")
    container = sel.get("item_container", "")
    items = soup.select(container) if container else [soup]
    base = (sel.get("_base") or "").strip()
    def absu(u):
        u = (u or "").strip()
        if not u or u.startswith(("http://", "https://")):
            return u
        return urljoin(base, u) if base else u
    rows = []
    for it in items:
        title = _css_first(it, sel.get("title", ""), "text")
        url = _css_first(it, sel.get("video_url", ""), "href") or _css_first(it, sel.get("video_url", ""), "text")
        if not url:
            url = _css_first(it, "a", "href")
        thumb = _css_first(it, sel.get("thumbnail_url", ""), "src") or _css_first(it, "img", "src") or ""
        row = {
            "title": (title or "").strip(),
            "video_url": absu(url),
            "thumbnail_url": absu(thumb),
            "duration": (_css_first(it, sel.get("duration", ""), "text") or "").strip(),
            "tags": (_css_first(it, sel.get("tags", ""), "text") or "").strip(),
            "raw_category": (_css_first(it, sel.get("category", ""), "text") or "").strip(),
        }
        if row["title"] or row["video_url"]:
            rows.append(row)
    return rows


# --------------------------------------------------------------------------- #
# fetch engines
# --------------------------------------------------------------------------- #
def fetch_static(url, timeout):
    import httpx
    r = httpx.get(url, timeout=timeout, follow_redirects=True,
                  headers={"User-Agent": UA, "Accept-Language": "zh-TW,zh;q=0.9,en;q=0.8"})
    r.raise_for_status()
    return r.text


def fetch_js(url, timeout):
    """Low-memory single-page Playwright: open one page, grab HTML, close immediately."""
    from playwright.sync_api import sync_playwright
    flags = os.environ.get("PLAYWRIGHT_CHROMIUM_FLAGS",
                           "--no-sandbox --disable-dev-shm-usage --disable-gpu --mute-audio --disable-extensions")
    args = [f for f in flags.split() if f]
    with sync_playwright() as pw:
        browser = pw.chromium.launch(headless=True, args=args)
        try:
            ctx = browser.new_context(user_agent=UA, viewport={"width": 1366, "height": 900})
            page = ctx.new_page()
            page.goto(url, timeout=timeout * 1000, wait_until="domcontentloaded")
            try:
                page.wait_for_load_state("networkidle", timeout=8000)
            except Exception:
                pass
            html = page.content()
            page.close()
            ctx.close()
        finally:
            browser.close()
    return html


def fetch(url, engine, timeout):
    return fetch_js(url, timeout) if engine == "js" else fetch_static(url, timeout)


# --------------------------------------------------------------------------- #
# health check
# --------------------------------------------------------------------------- #
def health_check(rows):
    if not rows:
        return False, "parsed 0 items"
    bad = sum(1 for r in rows if not (r.get("title") and r.get("video_url")))
    missing = bad / len(rows)
    if missing > 0.5:
        return False, f"{missing:.0%} of {len(rows)} rows missing title/video_url"
    return True, f"{len(rows)} items, {missing:.0%} incomplete"


# --------------------------------------------------------------------------- #
# database
# --------------------------------------------------------------------------- #
def db_connect():
    path = os.environ.get("DB_PATH", "/data/app.db")
    conn = sqlite3.connect(path)
    conn.execute("PRAGMA journal_mode=WAL")
    conn.execute("PRAGMA busy_timeout=5000")
    return conn


def upsert_videos(conn, source_id, resolve_cat, rows):
    n = 0
    now = time.strftime("%Y-%m-%d %H:%M:%S", time.gmtime())
    for r in rows:
        cat = r.get("raw_category", "")
        cid = resolve_cat(cat) if cat else 0
        # ON CONFLICT DO UPDATE: re-import refreshes category/tags for the same video_url
        # (a no-op when the row is identical, so existing rows get their category + tags set).
        cur = conn.execute(
            """INSERT INTO videos
               (source_id, category_id, raw_category, title, video_url,
                thumbnail_url, duration, tags, click_count, created_at, updated_at)
               VALUES (?,?,?,?,?,?,?,?,0,?,?)
               ON CONFLICT(video_url) DO UPDATE SET
                 category_id = CASE WHEN excluded.category_id != 0 THEN excluded.category_id ELSE videos.category_id END,
                 raw_category = CASE WHEN excluded.raw_category != '' THEN excluded.raw_category ELSE videos.raw_category END,
                 tags         = CASE WHEN excluded.tags != '' THEN excluded.tags ELSE videos.tags END,
                 updated_at   = excluded.updated_at""",
            (source_id, cid, cat, r.get("title", ""), r.get("video_url", ""),
             r.get("thumbnail_url", ""), r.get("duration", ""), r.get("tags", ""), now, now))
        n += (cur.rowcount or 0)
    conn.commit()
    return n


def get_source(conn, source_id):
    cur = conn.execute(
        """SELECT id,name,base_url,list_url,engine_type,selectors_json,
                  COALESCE(category_urls_json,''), COALESCE(category_mapping_json,''),
                  status, consecutive_failures FROM sources WHERE id=?""", (source_id,))
    row = cur.fetchone()
    if not row:
        return None
    cols = ["id", "name", "base_url", "list_url", "engine_type", "selectors_json",
            "category_urls_json", "category_mapping_json", "status", "consecutive_failures"]
    return dict(zip(cols, row))


def active_sources(conn):
    return [r[0] for r in conn.execute("SELECT id FROM sources WHERE status='active' ORDER BY id").fetchall()]


def mark_source(conn, source_id, status=None, consecutive_failures=None):
    if status:
        conn.execute("UPDATE sources SET status=? WHERE id=?", (status, source_id))
    if consecutive_failures is not None:
        conn.execute("UPDATE sources SET consecutive_failures=? WHERE id=?", (consecutive_failures, source_id))
    conn.execute("UPDATE sources SET last_scraped_at=datetime('now') WHERE id=?", (source_id,))
    conn.commit()


def category_resolver(conn):
    cache = {}

    def resolve(name):
        if not name:
            return 0
        if name in cache:
            return cache[name]
        row = conn.execute("SELECT id FROM categories WHERE name=? COLLATE NOCASE", (name,)).fetchone()
        if row:
            cache[name] = row[0]
            return row[0]
        slug = re.sub(r"[^a-z0-9-]+", "-", name.lower()).strip("-") or "cat"
        cid = conn.execute("INSERT INTO categories(name, slug, sort_order) VALUES(?,?,0) RETURNING id",
                           (name, slug)).fetchone()[0]
        conn.commit()
        cache[name] = cid
        return cid

    return resolve


def import_videos(path):
    """Load a pre-crawled videos dump into the DB. JSON: {"videos":[{source_name,
    title, video_url, thumbnail_url, duration, tags}, ...]}. Resolves source by
    name + upserts (dedup by video_url UNIQUE). Puts residential-crawled content
    onto the datacenter DB."""
    conn = db_connect()
    with open(path) as f:
        data = json.load(f)
    vids = data.get("videos") if isinstance(data, dict) else data
    if not isinstance(vids, list):
        vids = []
    by_src = {}
    for v in vids:
        by_src.setdefault((v.get("source_name") or "").strip(), []).append(v)
    total_new = 0
    for sname, rows in by_src.items():
        r = conn.execute("SELECT id FROM sources WHERE name=? COLLATE NOCASE", (sname,)).fetchone()
        if not r:
            print(f"[scraper] import-videos: source '{sname}' not in sources table; skipping {len(rows)}")
            continue
        resolver = category_resolver(conn)
        total_new += upsert_videos(conn, r[0], resolver, rows)
    conn.commit()
    vc = conn.execute("SELECT COUNT(*) FROM videos").fetchone()[0]
    conn.close()
    print(f"[scraper] imported {len(vids)} video rows ({len(by_src)} source(s)); {total_new} new; videos table now {vc}")
    return 0


def import_sources(path):
    """Upsert `sources` rows from a JSON file (schema: {"sources":[{...}, ...]}).

    Each entry: {name, base_url, list_url, engine_type(static|js),
                 selectors_json|selectors, category_urls_json|category_urls,
                 category_mapping_json|category_mapping, status}.
    Dedups by name (no UNIQUE in schema -> DELETE then INSERT, keeps active status).
    """
    conn = db_connect()
    with open(path) as f:
        data = json.load(f)
    rows = data.get("sources") if isinstance(data, dict) else data
    if not isinstance(rows, list):
        rows = []
    ok = 0
    for r in rows:
        name = (r.get("name") or "").strip()
        if not name:
            continue
        sel = r.get("selectors_json") or r.get("selectors") or {}
        if isinstance(sel, (dict, list)):
            sel = json.dumps(sel)
        cu = r.get("category_urls_json") or r.get("category_urls") or ""
        if isinstance(cu, (dict, list)):
            cu = json.dumps(cu)
        cm = r.get("category_mapping_json") or r.get("category_mapping") or ""
        if isinstance(cm, (dict, list)):
            cm = json.dumps(cm)
        conn.execute("DELETE FROM sources WHERE name=? COLLATE NOCASE", (name,))
        conn.execute(
            """INSERT INTO sources(name, base_url, list_url, engine_type, selectors_json,
               category_urls_json, category_mapping_json, status, consecutive_failures)
               VALUES (?,?,?,?,?,?,?,?,0)""",
            (name, r.get("base_url", ""), r.get("list_url", ""), r.get("engine_type", "static"),
             sel, cu, cm, r.get("status", "active")))
        ok += 1
    conn.commit()
    total = conn.execute("SELECT COUNT(*) FROM sources").fetchone()[0]
    conn.close()
    print(f"[scraper] imported {ok} source(s) from {path}; sources table now {total} rows")
    return 0


# --------------------------------------------------------------------------- #
# github issue (self-heal open)
# --------------------------------------------------------------------------- #
def open_github_issue(source, error, snippet):
    repo = os.environ.get("GH_REPO", "")
    token = os.environ.get("GH_TOKEN", "")
    if not (repo and token):
        print("[scraper] GH_REPO/GH_TOKEN not set; skipping issue (source marked broken only)")
        return None
    nl = chr(10)
    lines = [
        f"Source `{source['name']}` (#{source['id']}) marked broken after consecutive failures.",
        "",
        f"- list_url: {source.get('list_url','')}",
        f"- engine: {source.get('engine_type','')}",
        f"- last_error: {error}",
        "",
        "<details><summary>simplified HTML (script/style/svg stripped)</summary>",
        "",
        "```html",
        snippet[:4000],
        "```",
        "</details>",
    ]
    body = nl.join(lines)
    base = ["gh", "api", f"repos/{repo}/issues", "--method", "POST",
            "-f", "title=scraper-broken: " + source["name"] + " #" + str(source["id"]),
            "-f", "body=" + body, "-f", "labels=scraper-broken"]
    if not shutil.which("gh"):
        print("[scraper] `gh` not found; skipping issue")
        return None
    env = dict(os.environ, GH_TOKEN=token)
    p = subprocess.run(base, capture_output=True, text=True, env=env)
    if p.returncode == 0:
        try:
            return json.loads(p.stdout).get("html_url")
        except Exception:
            return "opened"
    print(f"[scraper] gh issue create failed: {p.stderr.strip()[:200]}")
    return None


def simplify_html(html):
    from bs4 import BeautifulSoup
    soup = BeautifulSoup(html, "lxml")
    for tag in soup(["script", "style", "svg"]):
        tag.decompose()
    return chr(10).join(l for l in soup.get_text(chr(10)).splitlines() if l.strip())[:4000]


# --------------------------------------------------------------------------- #
# cache clear
# --------------------------------------------------------------------------- #
def clear_web_cache():
    base = os.environ.get("WEB_API", "http://web:8080").rstrip("/")
    key = os.environ.get("API_KEY", "")
    if not key:
        print("[scraper] API_KEY not set; skipping cache clear")
        return
    import httpx
    try:
        r = httpx.post(base + "/api/cache/clear", headers={"X-API-KEY": key}, timeout=10)
        print(f"[scraper] cache clear -> {r.status_code}")
    except Exception as e:
        print(f"[scraper] cache clear failed: {e}")


# --------------------------------------------------------------------------- #
# per-source scrape
# --------------------------------------------------------------------------- #
def target_urls(source):
    urls = []
    if source.get("list_url"):
        urls.append(source["list_url"])
    if source.get("category_urls_json"):
        try:
            for _k, v in json.loads(source["category_urls_json"]).items():
                if v:
                    urls.append(v)
        except Exception as e:
            print(f"[scraper] WARN category_urls_json parse: {e}")
    return urls


def _bump_failure(conn, source, source_id, error, dry_run):
    cf = source.get("consecutive_failures", 0) + 1
    print(f"[scraper]   unhealthy: {error} (consecutive_failures={cf})")
    if dry_run:
        return
    if cf >= 2:
        snippet = ""
        try:
            snippet = simplify_html(fetch(source.get("list_url", ""), source.get("engine_type", "static"),
                                          int(os.environ.get("HTTP_TIMEOUT", "25"))))
        except Exception:
            pass
        mark_source(conn, source_id, status="broken", consecutive_failures=cf)
        issue = open_github_issue(source, error, snippet)
        print(f"[scraper]   source {source_id} -> BROKEN" + (f" (issue: {issue})" if issue else " (no issue)"))
    else:
        mark_source(conn, source_id, consecutive_failures=cf)


def scrape_source(conn, source_id, sel_override="", dry_run=False):
    source = get_source(conn, source_id)
    if not source:
        print(f"[scraper] source {source_id} not found")
        return
    sel = load_selectors(source.get("selectors_json", ""), sel_override)
    sel["_base"] = source.get("base_url", "")
    cat_map = {}
    if source.get("category_mapping_json"):
        try:
            cat_map = json.loads(source["category_mapping_json"])
        except Exception:
            cat_map = {}
    timeout = int(os.environ.get("HTTP_TIMEOUT", "25"))
    resolver = category_resolver(conn)
    all_rows = []

    for url in target_urls(source):
        try:
            html = fetch(url, source.get("engine_type", "static"), timeout)
        except Exception as e:
            _bump_failure(conn, source, source_id, f"fetch {url} failed: {e}", dry_run)
            return
        rows = parse_items(html, sel)
        ok, why = health_check(rows)
        if not ok:
            _bump_failure(conn, source, source_id, f"{url}: {why}", dry_run)
            return
        for r in rows:
            r["raw_category"] = cat_map.get(r.get("raw_category", ""), r.get("raw_category", ""))
        all_rows.extend(rows)
        print(f"[scraper]   + {url}: {len(rows)} items ({why})")

    if dry_run:
        sample = [{k: r.get(k) for k in ("title", "video_url", "raw_category")} for r in all_rows[:3]]
        print(f"[scraper] DRY-RUN source {source_id}: {len(all_rows)} parsed, no write. sample={json.dumps(sample, ensure_ascii=False)}")
        return

    n = upsert_videos(conn, source_id, resolver, all_rows)
    print(f"[scraper] source {source_id} ({source['name']}): {n} new of {len(all_rows)} parsed")
    mark_source(conn, source_id, consecutive_failures=0)
    if n > 0:
        clear_web_cache()


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--source-id", type=int, default=0)
    ap.add_argument("--selectors", default="", help="JSON selector override (dry-run verification)")
    ap.add_argument("--dry-run", action="store_true", help="parse-only; no DB write / no cache clear")
    ap.add_argument("--import-sources", default="", metavar="JSON",
                    help="upsert sources from a JSON file into the sources table, then exit")
    ap.add_argument("--import-videos", default="", metavar="JSON",
                    help="load a pre-crawled videos dump into the DB, then exit")
    args = ap.parse_args()

    if args.import_sources:
        return import_sources(args.import_sources)
    if args.import_videos:
        return import_videos(args.import_videos)
    conn = db_connect()
    ids = [args.source_id] if args.source_id else active_sources(conn)
    if not ids:
        print("[scraper] no active sources (add sources in /admin first)")
        conn.close()
        return 0
    for sid in ids:
        scrape_source(conn, sid, sel_override=args.selectors, dry_run=args.dry_run)
    conn.close()
    print(f"[scraper] done ({len(ids)} source(s))")
    return 0


if __name__ == "__main__":
    sys.exit(main())
