"""Scraper tests: parsing, health-check, dedup, and dry-run (static engine)."""
import os, sys, json, sqlite3, subprocess

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
sys.path.insert(0, ROOT)

from scraper.main import parse_items, health_check, load_selectors, upsert_videos, category_resolver  # noqa: E402

SEL = json.dumps({"item_container": "div.card", "title": ".title", "video_url": ".watch",
                  "thumbnail_url": "img", "duration": ".dur", "category": ".cat"})


def _html():
    return ("<!doctype html><html><body>"
            "<div class=\"card\"><div class=\"title\">Alpha</div><a class=\"watch\" href=\"/v/a\">w</a>"
            "<img src=\"https://i.example.com/1.jpg\"><span class=\"dur\">0:32</span><span class=\"cat\">News</span></div>"
            "<div class=\"card\"><div class=\"title\">Beta</div><a class=\"watch\" href=\"/v/b\">w</a>"
            "<span class=\"dur\">1:00</span><span class=\"cat\">Sports</span></div>"
            "</body></html>")


def _make_db(path):
    c = sqlite3.connect(path)
    c.executescript(
        "CREATE TABLE categories (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE, "
        "slug TEXT NOT NULL UNIQUE, sort_order INTEGER NOT NULL DEFAULT 0); "
        "CREATE TABLE sources (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, base_url TEXT NOT NULL, "
        "list_url TEXT NOT NULL, engine_type TEXT NOT NULL DEFAULT \'static\', selectors_json TEXT NOT NULL, "
        "category_urls_json TEXT, category_mapping_json TEXT, status TEXT NOT NULL DEFAULT \'active\', "
        "consecutive_failures INTEGER NOT NULL DEFAULT 0, selectors_history_json TEXT, last_scraped_at TEXT, last_error TEXT); "
        "CREATE TABLE videos (id INTEGER PRIMARY KEY AUTOINCREMENT, source_id INTEGER NOT NULL, category_id INTEGER, "
        "raw_category TEXT, title TEXT NOT NULL, video_url TEXT NOT NULL UNIQUE, thumbnail_url TEXT, duration TEXT, "
        "tags TEXT, click_count INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL DEFAULT (datetime(\'now\')), "
        "updated_at TEXT NOT NULL DEFAULT (datetime(\'now\')), "
        "FOREIGN KEY (source_id) REFERENCES sources(id) ON DELETE CASCADE);")
    c.commit()
    c.close()


def test_parse_items():
    rows = parse_items(_html(), load_selectors(SEL))
    assert len(rows) == 2
    assert rows[0]["title"] == "Alpha"
    assert rows[0]["video_url"] == "/v/a"
    assert rows[0]["thumbnail_url"] == "https://i.example.com/1.jpg"
    assert rows[1]["raw_category"] == "Sports"


def test_health_check():
    assert not health_check([])[0]
    assert health_check(parse_items(_html(), load_selectors(SEL)))[0]
    bad = [{"title": "", "video_url": ""} for _ in range(8)]
    assert not health_check(bad)[0]


def test_upsert_dedup_and_category(tmp_path):
    import scraper.main as m
    db = str(tmp_path / "t.db")
    _make_db(db)
    conn = sqlite3.connect(db)
    conn.execute("INSERT INTO sources(id,name,base_url,list_url,engine_type,selectors_json,status) "
                 "VALUES (1,\"S\",\"b\",\"l\",\"static\",\"{}\",\"active\")")
    conn.commit()
    resolver = m.category_resolver(conn)
    rows = m.parse_items(_html(), m.load_selectors(SEL))
    assert m.upsert_videos(conn, 1, resolver, rows) == 2      # 2 new inserts
    # 2nd identical re-import: dedup still holds (2 rows); DO UPDATE refreshes existing
    # rows, so the statement reports 2 row-changes rather than 0 (no NEW rows created).
    assert m.upsert_videos(conn, 1, resolver, rows) == 2
    assert conn.execute("SELECT COUNT(*) FROM videos").fetchone()[0] == 2
    assert conn.execute("SELECT COUNT(*) FROM categories").fetchone()[0] == 2   # News + Sports
    # re-import with a CHANGED category updates the existing row (ON CONFLICT DO UPDATE)
    rows2 = m.parse_items(_html().replace(">News<", ">Breaking<"), m.load_selectors(SEL))
    m.upsert_videos(conn, 1, resolver, rows2)
    assert conn.execute("SELECT COUNT(*) FROM videos").fetchone()[0] == 2        # still deduped
    assert conn.execute("SELECT raw_category FROM videos WHERE video_url='/v/a'").fetchone()[0] == "Breaking"
    conn.close()


def test_dry_run_smoke(tmp_path):
    db = str(tmp_path / "smoke.db")
    _make_db(db)
    env = dict(os.environ, DB_PATH=db)
    r = subprocess.run([sys.executable, os.path.join(ROOT, "scraper", "main.py"),
                        "--dry-run", "--source-id", "0"],
                       capture_output=True, text=True, cwd=ROOT, env=env)
    assert r.returncode == 0, r.stdout + r.stderr
    assert "no active sources" in r.stdout
