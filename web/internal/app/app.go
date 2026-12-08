// Package app: Gin SSR router, public pages, admin, and the internal X-API-KEY API.
package app

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"va/web/internal/cache"
	"va/web/internal/store"
)

const pageSize = 24

type Config struct {
	Domain    string
	AdminUser string
	AdminPass string
	APIKey    string
	GAID      string
}

type App struct {
	store *store.Store
	cache *cache.TTL
	cfg   Config
	tmpl  *template.Template
}

func New(s *store.Store, c *cache.TTL, cfg Config) *App {
	a := &App{store: s, cache: c, cfg: cfg}
	a.tmpl = parseTemplates()
	return a
}

func (a *App) Router() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	a.routes(r)
	return r
}

func (a *App) routes(r *gin.Engine) {
	r.GET("/", a.hHome)
	r.GET("/c/:slug", a.hCategory)
	r.GET("/search", a.hSearch)
	r.GET("/v/:id", a.hVideo)
	r.GET("/go/:id", a.hGo)
	r.GET("/sitemap.xml", a.hSitemap)
	r.GET("/robots.txt", a.hRobots)

	api := r.Group("/api")
	api.Use(a.apiAuth)
	api.POST("/videos", a.hUpsertVideos)
	api.POST("/cache/clear", a.hClearCache)

	r.GET("/admin/login", a.hLogin)
	r.POST("/admin/login", a.hLogin)
	admin := r.Group("/admin")
	admin.Use(a.adminAuth)
	admin.GET("", a.hAdminDash)
	admin.POST("/sources", a.hAdminAddSource)
	admin.POST("/sources/:id", a.hAdminEditSource)
	admin.POST("/sources/:id/status", a.hAdminSourceStatus)
}

// ---- middleware ----
func (a *App) apiAuth(c *gin.Context) {
	if a.cfg.APIKey == "" || c.GetHeader("X-API-KEY") != a.cfg.APIKey {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Next()
}

func (a *App) adminAuth(c *gin.Context) {
	if !a.verifyAdminCookie(c.Request) {
		c.Redirect(http.StatusSeeOther, "/admin/login")
		c.Abort()
		return
	}
	c.Next()
}

// ---- stateless signed admin cookie ----
func (a *App) adminSecret() string { return "va-admin:" + a.cfg.AdminPass }

func (a *App) signAdminToken(ts int64) string {
	m := hmac.New(sha256.New, []byte(a.adminSecret()))
	fmt.Fprintf(m, "%d", ts)
	return strconv.FormatInt(ts, 10) + "." + hex.EncodeToString(m.Sum(nil))
}

func (a *App) verifyAdminCookie(r *http.Request) bool {
	if a.cfg.AdminPass == "" {
		return false
	}
	cookie, err := r.Cookie("va_admin")
	if err != nil {
		return false
	}
	parts := strings.SplitN(cookie.Value, ".", 2)
	if len(parts) != 2 {
		return false
	}
	ts, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || ts < time.Now().Unix() {
		return false
	}
	return hmac.Equal([]byte(a.signAdminToken(ts)), []byte(cookie.Value))
}

// ---- URL helpers ----
func (a *App) baseURL() string {
	d := strings.TrimSuffix(a.cfg.Domain, "/")
	if d == "" {
		d = "localhost:8080"
	}
	if !strings.HasPrefix(d, "http") {
		d = "https://" + d
	}
	return d
}

func (a *App) canonical(path string) string { return a.baseURL() + path }

func parsePageVal(c *gin.Context) int {
	n, _ := strconv.Atoi(c.Query("page"))
	if n < 1 {
		n = 1
	}
	if n > 1000000 {
		n = 1000000
	}
	return n
}

type listCache struct {
	Total  int
	Videos []store.Video
	Page   int
	CurCat string
	Q      string
}

func (a *App) baseData() PageData {
	return PageData{
		Domain: a.cfg.Domain, GAID: a.cfg.GAID, HasGA: a.cfg.GAID != "",
		Categories: []store.Category{}, Videos: []store.Video{},
		Now: time.Now().Format("2006-01-02 15:04"),
	}
}

func (a *App) render(c *gin.Context, data PageData, contentName string) {
	var buf bytes.Buffer
	if err := a.tmpl.ExecuteTemplate(&buf, contentName, data); err != nil {
		c.String(http.StatusInternalServerError, "template error: "+err.Error())
		return
	}
	data.Content = template.HTML(buf.String())
	var page bytes.Buffer
	if err := a.tmpl.ExecuteTemplate(&page, "layout", data); err != nil {
		c.String(http.StatusInternalServerError, "layout error: "+err.Error())
		return
	}
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.String(http.StatusOK, page.String())
}

// ---- public pages ----
func (a *App) hHome(c *gin.Context) {
	page := parsePageVal(c)
	key := fmt.Sprintf("home:%d", page)
	if v, ok := a.cache.Get(key); ok {
		a.renderList(c, v.(listCache))
		return
	}
	lc, err := a.loadList(page, "", "")
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	a.cache.Set(key, lc)
	a.renderList(c, lc)
}

func (a *App) hCategory(c *gin.Context) {
	slug := c.Param("slug")
	page := parsePageVal(c)
	key := fmt.Sprintf("cat:%s:%d", slug, page)
	if v, ok := a.cache.Get(key); ok {
		a.renderList(c, v.(listCache))
		return
	}
	lc, err := a.loadList(page, slug, "")
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	a.cache.Set(key, lc)
	a.renderList(c, lc)
}

func (a *App) hSearch(c *gin.Context) {
	q := strings.TrimSpace(c.Query("q"))
	if len(q) > 500 {
		q = q[:500]
	}
	page := parsePageVal(c)
	key := fmt.Sprintf("search:%s:%d", q, page)
	if v, ok := a.cache.Get(key); ok {
		a.renderList(c, v.(listCache))
		return
	}
	lc, err := a.loadList(page, "", q)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	a.cache.Set(key, lc)
	a.renderList(c, lc)
}

func (a *App) loadList(page int, catSlug, q string) (listCache, error) {
	total, videos, err := a.store.Videos(page, pageSize, catSlug, q)
	if err != nil {
		return listCache{}, err
	}
	return listCache{Total: total, Videos: videos, Page: page, CurCat: catSlug, Q: q}, nil
}

func (a *App) renderList(c *gin.Context, lc listCache) {
	data := a.baseData()
	data.Categories, _ = a.store.Categories()
	data.Videos = lc.Videos
	data.Total = lc.Total
	data.Page = lc.Page
	data.PageSize = pageSize
	data.TotalPages = (lc.Total + pageSize - 1) / pageSize
	data.ShowPrev = lc.Page > 1
	data.PrevPage = lc.Page - 1
	data.ShowNext = data.TotalPages > 0 && lc.Page < data.TotalPages
	data.NextPage = lc.Page + 1
	data.Q = lc.Q
	data.CurCat = lc.CurCat

	switch {
	case lc.Q != "":
		data.Title = "搜尋 " + lc.Q + " – 影片目錄"
		data.MetaDesc = "在影片聚合目錄中搜尋: " + lc.Q
		data.Canonical = a.canonical("/search?q=" + url.QueryEscape(lc.Q))
		data.JSONLD = a.itemListLD(lc.Videos, data.MetaDesc)
		a.render(c, data, "search")
	case lc.CurCat != "":
		if cat, _ := a.store.CategoryBySlug(lc.CurCat); cat != nil {
			data.CatName = cat.Name
		} else {
			data.CatName = lc.CurCat
		}
		data.Title = data.CatName + " 影片 – 影片目錄"
		data.MetaDesc = "影片類別: " + data.CatName
		data.Canonical = a.canonical("/c/" + url.PathEscape(lc.CurCat))
		data.JSONLD = a.itemListLD(lc.Videos, data.MetaDesc)
		a.render(c, data, "home")
	default:
		data.Title = "影片聚合與搜尋目錄"
		data.MetaDesc = "跨來源影片聚合、分類與搜尋"
		data.Canonical = a.canonical("/")
		data.JSONLD = a.itemListLD(lc.Videos, data.MetaDesc)
		a.render(c, data, "home")
	}
}

func (a *App) hVideo(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusBadRequest, "bad id")
		return
	}
	v, err := a.store.GetByID(id)
	if err != nil {
		c.String(http.StatusNotFound, "not found")
		return
	}
	data := a.baseData()
	data.Categories, _ = a.store.Categories()
	data.Video = v
	data.Title = v.Title
	data.MetaDesc = "影片: " + v.Title
	data.OGImage = v.ThumbnailURL
	data.Canonical = a.canonical("/v/" + strconv.FormatInt(id, 10))
	data.JSONLD = a.videoLD(v)
	a.render(c, data, "video")
}

// hGo: 302 to the stored video URL, counting the click. Blocks non-http(s) (SSRF/protocol).
func (a *App) hGo(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.String(http.StatusBadRequest, "bad id")
		return
	}
	v, err := a.store.GetByID(id)
	if err != nil {
		c.String(http.StatusNotFound, "not found")
		return
	}
	if u, perr := url.Parse(v.VideoURL); perr != nil || (u.Scheme != "http" && u.Scheme != "https") {
		c.String(http.StatusBadRequest, "blocked: unsafe protocol")
		return
	}
	_ = a.store.IncrementClick(id)
	c.Redirect(http.StatusFound, v.VideoURL)
}

// ---- SEO: sitemap + robots + JSON-LD ----
func (a *App) hSitemap(c *gin.Context) {
	cats, _ := a.store.Categories()
	now := time.Now().UTC().Format(time.RFC3339)
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
	b.WriteString(fmt.Sprintf("<url><loc>%s</loc><lastmod>%s</lastmod></url>", a.canonical("/"), now))
	for _, cat := range cats {
		b.WriteString(fmt.Sprintf("<url><loc>%s</loc><lastmod>%s</lastmod></url>", a.canonical("/c/"+cat.Slug), now))
	}
	b.WriteString("</urlset>")
	c.Header("Content-Type", "application/xml; charset=utf-8")
	c.String(http.StatusOK, b.String())
}

func (a *App) hRobots(c *gin.Context) {
	c.String(http.StatusOK, "User-agent: *\nAllow: /\n\nSitemap: "+a.canonical("/sitemap.xml")+"\n")
}

func (a *App) itemListLD(videos []store.Video, desc string) template.JS {
	if len(videos) == 0 {
		return ""
	}
	items := make([]map[string]interface{}, 0, len(videos))
	for _, v := range videos {
		items = append(items, map[string]interface{}{
			"@type": "VideoObject", "name": v.Title,
			"contentUrl": a.canonical("/go/" + strconv.FormatInt(v.ID, 10)),
		})
	}
	ld := map[string]interface{}{"@type": "ItemList", "name": "影片目錄", "description": desc, "itemListElement": items}
	b, _ := json.Marshal(ld)
	return template.JS(string(b))
}

func (a *App) videoLD(v *store.Video) template.JS {
	ld := map[string]interface{}{"@type": "VideoObject", "name": v.Title, "contentUrl": a.canonical("/go/" + strconv.FormatInt(v.ID, 10))}
	if v.ThumbnailURL != "" {
		ld["thumbnailUrl"] = v.ThumbnailURL
	}
	b, _ := json.Marshal(ld)
	return template.JS(string(b))
}

// ---- internal API (X-API-KEY) ----
type apiVideo struct {
	SourceID     int64  `json:"source_id"`
	CategoryID   int64  `json:"category_id"`
	RawCategory  string `json:"raw_category"`
	Title        string `json:"title"`
	VideoURL     string `json:"video_url"`
	ThumbnailURL string `json:"thumbnail_url"`
	Duration     string `json:"duration"`
	Tags         string `json:"tags"`
}

func (a *App) hUpsertVideos(c *gin.Context) {
	var in []apiVideo
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON"})
		return
	}
	vids := make([]store.Video, 0, len(in))
	for _, x := range in {
		if strings.TrimSpace(x.Title) == "" || strings.TrimSpace(x.VideoURL) == "" {
			continue // incomplete rows (title + video_url required) are skipped
		}
		cid := x.CategoryID
		if cid == 0 && x.RawCategory != "" {
			id, _, _ := a.store.EnsureCategory(x.RawCategory)
			cid = id
		}
		vids = append(vids, store.Video{
			SourceID: x.SourceID, CategoryID: cid, RawCategory: x.RawCategory,
			Title: x.Title, VideoURL: x.VideoURL, ThumbnailURL: x.ThumbnailURL,
			Duration: x.Duration, Tags: x.Tags,
		})
	}
	// FK safety net: auto-create a minimal source row for any referenced-but-missing source id
	seen := map[int64]bool{}
	for _, v := range vids {
		if v.SourceID > 0 && !seen[v.SourceID] {
			seen[v.SourceID] = true
			if err := a.store.EnsureSource(v.SourceID, fmt.Sprintf("source-%d", v.SourceID), "", "", "static", "active"); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
		}
	}
	inserted, err := a.store.UpsertVideos(vids)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if inserted > 0 {
		a.cache.Clear() // clear cache only when new rows actually landed
	}
	c.JSON(http.StatusOK, gin.H{"inserted": inserted, "received": len(vids)})
}

func (a *App) hClearCache(c *gin.Context) {
	a.cache.Clear()
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// ---- admin ----
func (a *App) hLogin(c *gin.Context) {
	if c.Request.Method == http.MethodPost {
		u, p := c.PostForm("admin_user"), c.PostForm("admin_pass")
		if a.cfg.AdminPass != "" && u == a.cfg.AdminUser && p == a.cfg.AdminPass {
			ts := time.Now().Add(12 * time.Hour).Unix()
			c.SetCookie("va_admin", a.signAdminToken(ts), int(12*time.Hour.Seconds()), "/", "", false, true)
			c.Redirect(http.StatusSeeOther, "/admin")
			return
		}
		data := a.baseData()
		data.Msg = "帳號或密碼錯誤"
		a.render(c, data, "login")
		return
	}
	a.render(c, a.baseData(), "login")
}

func (a *App) hAdminDash(c *gin.Context) {
	data := a.baseData()
	data.Sources, _ = a.store.Sources()
	data.Categories, _ = a.store.Categories()
	a.render(c, data, "admin")
}

func (a *App) hAdminAddSource(c *gin.Context) {
	name := strings.TrimSpace(c.PostForm("name"))
	base := strings.TrimSpace(c.PostForm("base_url"))
	list := strings.TrimSpace(c.PostForm("list_url"))
	engine := c.PostForm("engine_type")
	if engine != "js" {
		engine = "static"
	}
	if name == "" || base == "" || list == "" {
		c.Redirect(http.StatusSeeOther, "/admin?msg=missing+fields")
		return
	}
	if store.IsInternalURL(base) || store.IsInternalURL(list) {
		c.Redirect(http.StatusSeeOther, "/admin?msg=blocked+internal+url")
		return
	}
	if _, err := a.store.AddSource(name, base, list, engine, c.PostForm("selectors_json"),
		c.PostForm("category_urls_json"), c.PostForm("category_mapping_json")); err != nil {
		c.Redirect(http.StatusSeeOther, "/admin?msg="+url.QueryEscape("add failed"))
		return
	}
	c.Redirect(http.StatusSeeOther, "/admin")
}

func (a *App) hAdminSourceStatus(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.Redirect(http.StatusSeeOther, "/admin")
		return
	}
	status := c.PostForm("status")
	if status != "active" && status != "broken" && status != "manual_review" {
		c.Redirect(http.StatusSeeOther, "/admin")
		return
	}
	_ = a.store.SetSourceStatus(id, status)
	c.Redirect(http.StatusSeeOther, "/admin")
}

func (a *App) hAdminEditSource(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.Redirect(http.StatusSeeOther, "/admin")
		return
	}
	name := strings.TrimSpace(c.PostForm("name"))
	base := strings.TrimSpace(c.PostForm("base_url"))
	list := strings.TrimSpace(c.PostForm("list_url"))
	engine := c.PostForm("engine_type")
	if engine != "js" {
		engine = "static"
	}
	if name == "" || base == "" || list == "" {
		c.Redirect(http.StatusSeeOther, "/admin?msg=missing+fields")
		return
	}
	if store.IsInternalURL(base) || store.IsInternalURL(list) {
		c.Redirect(http.StatusSeeOther, "/admin?msg=blocked+internal+url")
		return
	}
	if err := a.store.UpdateSource(id, name, base, list, engine, c.PostForm("selectors_json"),
		c.PostForm("category_urls_json"), c.PostForm("category_mapping_json")); err != nil {
		c.Redirect(http.StatusSeeOther, "/admin?msg="+url.QueryEscape("update failed"))
		return
	}
	c.Redirect(http.StatusSeeOther, "/admin?msg=saved")
}
