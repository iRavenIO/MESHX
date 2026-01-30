// Package web provides embedded web assets for the MESHX Manager.
package web

import (
	"bytes"
	"embed"
	"encoding/json"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strings"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/version"
)

//go:embed templates static
var assetsFS embed.FS

// TemplatesFS returns the embedded templates filesystem.
func TemplatesFS() fs.FS {
	sub, _ := fs.Sub(assetsFS, "templates")
	return sub
}

// StaticFS returns the embedded static filesystem.
func StaticFS() fs.FS {
	sub, _ := fs.Sub(assetsFS, "static")
	return sub
}

// StaticHandler returns an HTTP handler for static files.
func StaticHandler() http.Handler {
	return http.FileServer(http.FS(StaticFS()))
}

// FuncMap returns the template function map.
func FuncMap() template.FuncMap {
	return template.FuncMap{
		"version": func() string {
			return version.Get().Version
		},
		"build": func() string {
			return version.Get().Build
		},
		"add": func(a, b int) int {
			return a + b
		},
		"sub": func(a, b int) int {
			return a - b
		},
		"mul": func(a, b int) int {
			return a * b
		},
		"div": func(a, b int) int {
			if b == 0 {
				return 0
			}
			return a / b
		},
		"divf": func(a, b float64) float64 {
			if b == 0 {
				return 0
			}
			return a / b
		},
		"mod": func(a, b int) int {
			if b == 0 {
				return 0
			}
			return a % b
		},
		"seq": func(n int) []int {
			s := make([]int, n)
			for i := range s {
				s[i] = i
			}
			return s
		},
		"contains": func(s, substr string) bool {
			return strings.Contains(s, substr)
		},
		"hasPrefix": func(s, prefix string) bool {
			return strings.HasPrefix(s, prefix)
		},
		"hasSuffix": func(s, suffix string) bool {
			return strings.HasSuffix(s, suffix)
		},
		"lower": strings.ToLower,
		"upper": strings.ToUpper,
		"title": strings.Title,
		"join": func(sep string, items []string) string {
			return strings.Join(items, sep)
		},
		"default": func(def, val interface{}) interface{} {
			if val == nil || val == "" || val == 0 {
				return def
			}
			return val
		},
		"dict": func(values ...interface{}) map[string]interface{} {
			if len(values)%2 != 0 {
				return nil
			}
			dict := make(map[string]interface{}, len(values)/2)
			for i := 0; i < len(values); i += 2 {
				key, ok := values[i].(string)
				if !ok {
					continue
				}
				dict[key] = values[i+1]
			}
			return dict
		},
		"list": func(values ...interface{}) []interface{} {
			return values
		},
		"safe": func(s string) template.HTML {
			return template.HTML(s)
		},
		"safeAttr": func(s string) template.HTMLAttr {
			return template.HTMLAttr(s)
		},
		"safeJS": func(s string) template.JS {
			return template.JS(s)
		},
		"safeCSS": func(s string) template.CSS {
			return template.CSS(s)
		},
		"toJSON": func(v interface{}) template.JS {
			// Convert any value to JSON for use in JavaScript
			b, err := json.Marshal(v)
			if err != nil {
				return template.JS("null")
			}
			return template.JS(string(b))
		},
	}
}

// Templates holds all parsed templates.
type Templates struct {
	base      *template.Template
	pages     map[string]*template.Template
	funcMap   template.FuncMap
}

// NewTemplates parses all templates and returns a Templates instance.
func NewTemplates() (*Templates, error) {
	t := &Templates{
		pages:   make(map[string]*template.Template),
		funcMap: FuncMap(),
	}

	// Read base layout
	baseContent, err := fs.ReadFile(assetsFS, "templates/layouts/base.html")
	if err != nil {
		return nil, err
	}

	// Read components
	componentsContent := ""
	componentFiles, _ := fs.ReadDir(assetsFS, "templates/components")
	for _, f := range componentFiles {
		if strings.HasSuffix(f.Name(), ".html") {
			content, err := fs.ReadFile(assetsFS, "templates/components/"+f.Name())
			if err != nil {
				return nil, err
			}
			componentsContent += string(content) + "\n"
		}
	}

	// Parse each page template with base and components
	pageFiles, err := fs.ReadDir(assetsFS, "templates/pages")
	if err != nil {
		return nil, err
	}

	for _, f := range pageFiles {
		if !strings.HasSuffix(f.Name(), ".html") {
			continue
		}

		pageContent, err := fs.ReadFile(assetsFS, "templates/pages/"+f.Name())
		if err != nil {
			return nil, err
		}

		pageName := strings.TrimSuffix(f.Name(), ".html")

		// Create template with all parts
		tmpl := template.New("base").Funcs(t.funcMap)

		// Parse base layout
		tmpl, err = tmpl.Parse(string(baseContent))
		if err != nil {
			return nil, err
		}

		// Parse components
		if componentsContent != "" {
			tmpl, err = tmpl.Parse(componentsContent)
			if err != nil {
				return nil, err
			}
		}

		// Parse page content
		tmpl, err = tmpl.Parse(string(pageContent))
		if err != nil {
			return nil, err
		}

		t.pages["pages/"+pageName] = tmpl
	}

	return t, nil
}

// Render renders a template with the given data.
func (t *Templates) Render(w io.Writer, name string, data interface{}) error {
	tmpl, ok := t.pages[name]
	if !ok {
		// Try to render as standalone template
		content, err := fs.ReadFile(assetsFS, "templates/"+name+".html")
		if err != nil {
			return err
		}
		tmpl = template.New(name).Funcs(t.funcMap)
		tmpl, err = tmpl.Parse(string(content))
		if err != nil {
			return err
		}
		return tmpl.Execute(w, data)
	}

	return tmpl.ExecuteTemplate(w, name, data)
}

// RenderPage renders a page template with the base layout.
func (t *Templates) RenderPage(w io.Writer, page string, data PageData) error {
	log.Printf("[RenderPage] Rendering page: %s", page)

	tmpl, ok := t.pages[page]
	if !ok {
		log.Printf("[RenderPage] Page not found in cache, falling back to Render")
		return t.Render(w, page, data)
	}

	// First render the page content
	var pageContent bytes.Buffer
	if err := tmpl.ExecuteTemplate(&pageContent, page, data.Data); err != nil {
		log.Printf("[RenderPage] Error rendering page content: %v", err)
		return err
	}

	log.Printf("[RenderPage] Page content length: %d bytes", pageContent.Len())

	// Then render the base layout with the page content
	layoutData := struct {
		PageData
		Content template.HTML
	}{
		PageData: data,
		Content:  template.HTML(pageContent.String()),
	}

	if err := tmpl.ExecuteTemplate(w, "base", layoutData); err != nil {
		log.Printf("[RenderPage] Error rendering base layout: %v", err)
		return err
	}

	log.Printf("[RenderPage] Successfully rendered page: %s", page)
	return nil
}

// FlashMessage represents a flash message to display to the user.
type FlashMessage struct {
	Type    string // "success", "error", "warning", "info"
	Message string
}

// PageData contains common data for page templates.
type PageData struct {
	Title       string
	Description string
	Theme       string
	Operator    string
	ActiveNav   string
	Error       string
	Success     string
	Flash       *FlashMessage
	Data        interface{}
}
