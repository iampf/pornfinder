# AGENT_SOP.md — Self-Healing Scraper SOP

## 健康度 (不誤判「當日 0 新增」為異常)
判定「解析成功」只看**實際解析出的總筆數 + 欄位完整度**:
- 解析筆數 == 0, 或 `title / video_url / thumbnail_url` 缺失率 > 50% → 記 1 次失敗, 累加 `sources.consecutive_failures`。
- 當日新增 == 0 但成功解析到既有影片 → **不算失敗**(正常)。

## 異常標記與開單
- `consecutive_failures` 連續達 **2 次** → `sources.status = 'broken'`, 開 GitHub Issue:
  - label: `scraper-broken`
  - body: source 名稱 + 目標網址 + 錯誤摘要 + 去除 `<script>/<style>/<svg>` 後的前 50 行精簡 HTML 片段。

## 沙盒驗證與修復 (agent 自動執行)
1. 重新抓目標網頁; 必要時切 Playwright 確認是否已改 JS 渲染。
2. 分析新 DOM → 產出新 `selectors_json`。
3. 跑驗證:
   `python scraper/main.py --dry-run --source-id <id> --selectors '<new-json>'`
   要求:**至少成功解析 3 筆完整資料 (title+video_url+thumbnail_url)**。
4. 更新來源規則: 舊規則備份進 `selectors_history_json`, `status='active'`, 關掉該 Issue。
5. 遇反爬蟲驗證 (403/challenge) 或修復失敗 → `status='manual_review'` + 貼 issue 等人工。

## dry-run 契約
`--dry-run` 不寫 DB、不清快取, 只 stdout 印出解析出的 N 筆 (標題/url/縮圖/分類), 供 agent 比對。
