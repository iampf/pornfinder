# video-aggregator — 影片聚合與搜尋目錄 (1GB RAM 極限版)

Go SSR (純 Go SQLite, WAL) + 雙引擎爬蟲 (static: httpx+BS4 / JS: Playwright 低記憶體)
+ Caddy 自動 HTTPS (No-IP) + GitHub Actions CI/CD + 自癒爬蟲。

**極限低記憶體原則**: 不在 VPS 編譯/跑測試; 常駐 caddy 80m + web 120m;
scraper 為 `profiles: [scraper]` 一次性容器 (crontab 驅動, 用完即毀)。

- 部署路徑: `/opt/video-aggregator`
- 部署: `deploy/deploy.sh` (CI SSH 呼叫)
- 自癒 SOP: 見 `AGENT_SOP.md`

> 本專案為**通用影片聚合/搜尋引擎**; 目標來源由 `/admin` 以 DB 資料管理 (自訂)。
