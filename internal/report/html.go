package report

import (
	"embed"
	"html/template"
	"io"
	"sort"
	"strings"
)

//go:embed html/*
var htmlFiles embed.FS

var htmlTemplates = template.Must(template.New("").Funcs(template.FuncMap{"join": strings.Join}).ParseFS(htmlFiles, "html/*.html"))

// htmlCSS is one of the embedded style sheets, written into the page so that it loads nothing.
func htmlCSS(name string) template.CSS {
	css, _ := htmlFiles.ReadFile("html/" + name)
	return template.CSS(css)
}

type containerRow struct {
	Name       string
	Categories []string
	Count      int
}

func writeInventoryHTML(w io.Writer, inv Inventory) error {
	rows := map[string]*containerRow{}
	special := 0
	for _, e := range inv.Entries {
		name := e.Field.Container
		if name == "" {
			name = e.Field.Location.Path
		}
		row := rows[name]
		if row == nil {
			row = &containerRow{Name: name}
			rows[name] = row
		}
		row.Count++
		cat := string(e.Classification.Category)
		if e.Classification.Special != "" {
			cat = string(e.Classification.Special) + " (" + e.Classification.Special.Article() + ")"
			special++
		}
		if !containsString(row.Categories, cat) {
			row.Categories = append(row.Categories, cat)
		}
	}
	containers := make([]containerRow, 0, len(rows))
	for _, r := range rows {
		sort.Strings(r.Categories)
		containers = append(containers, *r)
	}
	sort.Slice(containers, func(i, j int) bool { return containers[i].Name < containers[j].Name })
	return htmlTemplates.ExecuteTemplate(w, "inventory.html", map[string]any{
		"CSS": htmlCSS("style.css"), "Tool": Product, "Version": inv.Version, "Entries": inv.Entries,
		"Containers": containers, "Special": special, "Files": inv.Summary.FilesScanned,
		"Unread": unread(inv.Summary), "Settings": SettingsLines(inv.Summary), "Read": schemasRead(inv.Summary),
	})
}

func containsString(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
