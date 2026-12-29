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

var htmlTemplates = template.Must(template.New("").Funcs(template.FuncMap{"join": strings.Join, "answer": answerOf}).ParseFS(htmlFiles, "html/*.html"))

// htmlCSS is one of the embedded style sheets, written into the page so that it loads nothing.
func htmlCSS(name string) template.CSS {
	css, _ := htmlFiles.ReadFile("html/" + name)
	return template.CSS(css)
}

type containerRow struct {
	Name       string
	Categories []string
	Fields     []fieldView
	In         *place
}

type inventoryPage struct {
	CSS                 template.CSS
	Tool, Version, Read string
	Fields, Special     int
	Containers          []containerRow
	notLookedAt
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
		cat := string(e.Classification.Category)
		if e.Classification.Special != "" {
			cat = string(e.Classification.Special) + " (" + e.Classification.Special.Article() + ")"
			special++
		}
		if !containsString(row.Categories, cat) {
			row.Categories = append(row.Categories, cat)
		}
		row.Fields = append(row.Fields, fieldView{Name: e.Field.Name, Kind: cat, Special: e.Classification.Special != "", Where: placeOf(e.Field.Location)})
	}
	containers := make([]containerRow, 0, len(rows))
	for _, r := range rows {
		sort.Strings(r.Categories)
		r.In = sameFile(r.Fields)
		containers = append(containers, *r)
	}
	sort.Slice(containers, func(i, j int) bool { return containers[i].Name < containers[j].Name })
	return htmlTemplates.ExecuteTemplate(w, "inventory.html", inventoryPage{
		CSS: htmlCSS("style.css"), Tool: Product, Version: inv.Version, Fields: len(inv.Entries), Special: special,
		Containers: containers, Read: schemasRead(inv.Summary), notLookedAt: whatWasNotLookedAt(inv.Summary),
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
