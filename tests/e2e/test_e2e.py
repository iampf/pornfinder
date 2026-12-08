"""Stage-1 E2E smoke: Playwright reaches the SSR web server.
Stage-2 replaces this with full RWD / XSS / thumbnail-render assertions."""

def test_home_smoke(page):
    page.goto("http://127.0.0.1:8080/")
    assert page.url.startswith("http://127.0.0.1:8080")
