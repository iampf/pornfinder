# AGENT_SOP — Self-Healing Scraper Runbook

When a source is marked `broken` (2 consecutive failed health checks) or a
`scraper-broken` GitHub Issue is open, follow this SOP to restore it.

## Signals
- `sources.status = 'broken'` with `consecutive_failures >= 2` and a `last_error`.
- A `scraper-broken` Issue on the repo (title: `scraper-broken: <name> (#id)`).

## Repair loop
1. **Re-fetch the page.** Use the static engine first. If the page is JS-rendered
   (empty body via httpx), switch to the JS engine:
   `docker compose run --rm scraper python main.py --source-id <id> --dry-run`
   (edit `engine_type` to `js` in the source row, or pass a JS source).
2. **Analyze the new DOM** (inspect the page in a real browser or via
   Playwright `page.content()`). Identify the new card / title / link / thumb /
   duration / category selectors.
3. **Build the candidate `selectors_json`** (same keys as `DEFAULT_SELECTORS`:
   `item_container, title, video_url, thumbnail_url, duration, tags, category`).
4. **Dry-run verify** — must parse **at least 3 complete rows**
   (title + video_url both present), with <50% missing:
   ```
   docker compose run --rm scraper python main.py --source-id <id> --dry-run \
       --selectors '{"item_container":"...","title":"...","video_url":"..."}'
   ```
   The `--dry-run` line must show `N parsed` with `0% incomplete` (or <50%)
   and `sample=` rows that look right.
5. **Commit the fix**: back up the old rule into `selectors_history_json`
   (append the previous `selectors_json` + a timestamp), write the new
   `selectors_json`, set `status='active'` and `consecutive_failures=0`.
6. **Real run**: `docker compose run --rm scraper python main.py --source-id <id>`
   → should report `N new of M parsed` and clear the web cache.
7. **Close the Issue** with the new selectors + verification output.

## Failure branches
- **Anti-bot / CAPTCHA / 403 on re-fetch** → set `status='manual_review'`
  (do NOT auto-mark active). Leave a note in the Issue; a human must act.
- **Dry-run still <3 complete rows after 2 selector attempts** → set
  `status='manual_review'`, leave the Issue open, and record both attempts in
  `selectors_history_json`.

## Invariants
- Never mark a source `active` on the basis of "0 new videos today" — a clean
  0-insert day is normal (dedup), not a failure. Only *0 parsed items* or
  *>50% incomplete* counts against `consecutive_failures`.
- `--dry-run` writes nothing and never bumps `consecutive_failures`.
- All scraper work is one-shot (container is destroyed after the run); the only
  persistent state is the shared SQLite DB.
