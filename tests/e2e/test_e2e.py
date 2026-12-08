"""E2E smoke: the SSR web server renders the home page (empty-state) headlessly."""

def test_home_smoke(page):
    page.goto("http://127.0.0.1:8080/")
    assert page.url.startswith("http://127.0.0.1:8080")
    body = page.inner_text("body")
    assert "尚無影片" in body  # “尚無影片” empty-state (fresh DB)
