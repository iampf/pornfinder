// Package app: embedded templates + shared page data model.
package app

import (
	"embed"
	"html/template"

	"va/web/internal/store"
)

//go:embed templates/*.html
var embedFS embed.FS

func parseTemplates() *template.Template {
	t, err := template.ParseFS(embedFS, "templates/*.html")
	if err != nil {
		panic("parse templates: " + err.Error())
	}
	return t
}

// PageData is the shared data model for every rendered page.
type PageData struct {
	Domain     string
	Title      string
	MetaDesc   string
	Canonical  string
	OGImage    string
	JSONLD     template.JS
	HasGA      bool
	GAID       string
	Categories []store.Category
	Videos     []store.Video
	Total      int
	Page       int
	PageSize   int
	TotalPages int
	ShowPrev   bool
	ShowNext   bool
	PrevPage   int
	NextPage   int
	CurCat     string
	CatName    string
	Q          string
	Sources    []store.Source
	Video      *store.Video
	Content    template.HTML
	Msg        string
	Now        string
}
