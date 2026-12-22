package themes

import (
	"bytes"
	"fmt"
	htmltemplate "html/template"
	"math"
	"net/url"
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
)

// builderWidgetData is passed to every built-in widget template.
type builderWidgetData struct {
	Props map[string]any
	ID    string
}

type builderLink struct {
	Label string
	URL   string
}

type builderImage struct {
	Src string
	Alt string
}

type alertPalette struct {
	Background htmltemplate.CSS
	Border     htmltemplate.CSS
	Text       htmltemplate.CSS
}

var (
	builderHTMLPolicy = newBuilderHTMLPolicy()
	hostedVideoRe     = regexp.MustCompile(`(?i)^/[^?#]+\.(mp4|webm|ogv)$`)

	alertPalettes = map[string]alertPalette{
		"info":    {"#eff6ff", "#bfdbfe", "#1e40af"},
		"success": {"#ecfdf5", "#a7f3d0", "#065f46"},
		"warning": {"#fffbeb", "#fde68a", "#92400e"},
		"danger":  {"#fef2f2", "#fecaca", "#991b1b"},
	}

	builderWidgetTemplates = htmltemplate.Must(
		htmltemplate.New("builder").Funcs(templateFuncMap()).Funcs(builderFuncMap()).Parse(builderWidgetSource))
)

func newBuilderHTMLPolicy() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowElements("figure", "figcaption", "section", "article")
	p.AllowAttrs("class").Matching(bluemonday.SpaceSeparatedTokens).Globally()
	return p
}

func builderFuncMap() htmltemplate.FuncMap {
	return htmltemplate.FuncMap{
		// #nosec G203 -- cssColor only returns values matching a strict color allowlist.
		"color": func(p map[string]any, key, fallback string) htmltemplate.CSS {
			return htmltemplate.CSS(cssColor(strProp(p, key), fallback))
		},
		// #nosec G203 -- enumOr only returns one of the literal options or the literal fallback.
		"oneOf": func(p map[string]any, key, fallback string, allowed ...string) htmltemplate.CSS {
			return htmltemplate.CSS(enumOr(strProp(p, key), fallback, allowed...))
		},
		"num": func(p map[string]any, key string, fallback, low, high float64) int {
			n, ok := numProp(p, key)
			if !ok {
				n = fallback
			}
			return int(math.Round(clampNum(n, low, high)))
		},
		"grouped": func(p map[string]any, key string) string {
			n, _ := numProp(p, key)
			return groupThousands(n)
		},
		"stars": func(n int) string { return strings.Repeat("★", n) + strings.Repeat("☆", 5-n) },
		"lines": func(p map[string]any, key string) []string { return splitClean(strProp(p, key), "\n") },
		"links": func(p map[string]any, key string) []builderLink {
			var out []builderLink
			for _, item := range splitClean(strProp(p, key), ",") {
				label, target, _ := strings.Cut(item, "|")
				link := builderLink{Label: strings.TrimSpace(label)}
				if safe := sanitizeURL(target); safe != "#" {
					link.URL = safe
				}
				out = append(out, link)
			}
			return out
		},
		"images": func(p map[string]any) []builderImage {
			titles := strings.Split(strProp(p, "slides"), ",")
			var out []builderImage
			for i, src := range splitClean(strProp(p, "images"), "\n") {
				img := builderImage{Src: src}
				if i < len(titles) {
					img.Alt = strings.TrimSpace(titles[i])
				}
				out = append(out, img)
			}
			return out
		},
		"alert": func(p map[string]any) alertPalette {
			if palette, ok := alertPalettes[strProp(p, "type")]; ok {
				return palette
			}
			return alertPalettes["info"]
		},
		"hostedVideo": func(raw string) bool { return hostedVideoRe.MatchString(sanitizeURL(raw)) },
		"linkable":    func(raw string) bool { return sanitizeURL(raw) != "#" },
		"mapsURL": func(location string) string {
			return "https://www.google.com/maps/search/?api=1&query=" + url.QueryEscape(location)
		},
		"ident": cssIdent,
		"cleanHTML": func(raw string) htmltemplate.HTML {
			// #nosec G203 -- markup is sanitized with bluemonday immediately before output.
			return htmltemplate.HTML(builderHTMLPolicy.Sanitize(raw))
		},
	}
}

func splitClean(raw, sep string) []string {
	var out []string
	for _, part := range strings.Split(raw, sep) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func groupThousands(n float64) string {
	whole, frac, hasFrac := strings.Cut(fmtNum(math.Abs(n)), ".")
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if n < 0 {
		whole = "-" + whole
	}
	if hasFrac {
		whole += "." + frac
	}
	return whole
}

// renderBuilderWidget renders a built-in builder widget. Unknown types render nothing.
func renderBuilderWidget(widgetType string, props map[string]any, sheet *builderSheet) (string, error) {
	tmpl := builderWidgetTemplates.Lookup(widgetType)
	if tmpl == nil || widgetType == "builder" {
		return "", nil
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, builderWidgetData{Props: props, ID: sheet.nextID()}); err != nil {
		return "", fmt.Errorf("executing builder widget %q: %w", widgetType, err)
	}
	return buf.String(), nil
}

const builderWidgetSource = `
{{define "text_editor"}}<div class="zb-container zb-block-text"><p style="white-space:pre-line;column-gap:1.5rem;column-count:{{num .Props "columns" 1 1 3}}">{{propStr .Props "text" ""}}</p></div>{{end}}

{{define "divider"}}{{$line := printf "%dpx" (num .Props "weight" 1 1 50)}}<div class="zb-container" role="separator" style="display:flex;align-items:center;gap:0.75rem;margin-top:0.75rem;margin-bottom:0.75rem"><span style="flex:1;border-top:{{$line}} {{oneOf .Props "style" "solid" "dashed" "dotted" "double"}} {{color .Props "color" "#e2e8f0"}}"></span>{{with propStr .Props "label" ""}}<span>{{.}}</span><span style="flex:1;border-top:{{$line}} {{oneOf $.Props "style" "solid" "dashed" "dotted" "double"}} {{color $.Props "color" "#e2e8f0"}}"></span>{{end}}</div>{{end}}

{{define "icon"}}<div class="zb-container" style="line-height:1.1;font-size:{{num .Props "size" 40 8 400}}px;color:{{color .Props "color" "#0f172a"}};text-align:{{oneOf .Props "align" "center" "left" "right"}}">{{propStr .Props "symbol" "★"}}</div>{{end}}

{{define "icon_box"}}<div class="zb-container"><div style="padding:1.25rem;border:1px solid var(--color-border,#e2e8f0);border-radius:var(--radius,8px);background:var(--color-surface,#fff);text-align:{{oneOf .Props "align" "center" "left" "right"}}"><div style="font-size:1.75rem;margin-bottom:0.6rem">{{propStr .Props "icon" "⚡"}}</div><h3 style="margin:0 0 0.4rem">{{propStr .Props "title" ""}}</h3><p style="margin:0">{{propStr .Props "description" ""}}</p></div></div>{{end}}

{{define "image_box"}}<div class="zb-container"><div style="overflow:hidden;border:1px solid var(--color-border,#e2e8f0);border-radius:var(--radius,8px);background:var(--color-surface,#fff)">{{$src := propStr .Props "image" ""}}{{if linkable $src}}<img src="{{safeURL $src}}" alt="{{propStr .Props "title" ""}}" style="display:block;width:100%;height:auto" loading="lazy" />{{end}}<div style="padding:1rem"><h3 style="margin:0 0 0.25rem">{{propStr .Props "title" ""}}</h3><p style="margin:0">{{propStr .Props "description" ""}}</p></div></div></div>{{end}}

{{define "star_rating"}}{{$n := num .Props "rating" 5 0 5}}<div class="zb-container" style="display:flex;align-items:center;gap:0.5rem"><span role="img" aria-label="{{$n}} out of 5 stars" style="letter-spacing:2px;font-size:1.125rem;color:{{color .Props "color" "#f59e0b"}}">{{stars $n}}</span><span>{{propStr .Props "title" ""}}</span></div>{{end}}

{{define "image_carousel"}}{{with images .Props}}<div class="zb-container"><div role="region" aria-label="Image carousel" tabindex="0" style="display:grid;grid-auto-flow:column;gap:0.75rem;overflow-x:auto;scroll-snap-type:x mandatory;grid-auto-columns:calc(100% / {{num $.Props "columns" 3 1 4}} - 0.5rem)">{{range .}}{{if linkable .Src}}<img src="{{safeURL .Src}}" alt="{{.Alt}}" style="width:100%;height:100%;object-fit:cover;scroll-snap-align:start;border-radius:var(--radius,8px)" loading="lazy" />{{end}}{{end}}</div></div>{{end}}{{end}}

{{define "basic_gallery"}}{{with images .Props}}<div class="zb-container"><div style="display:grid;gap:0.65rem;grid-template-columns:repeat({{num $.Props "columns" 3 1 6}},minmax(0,1fr))">{{range .}}{{if linkable .Src}}<img src="{{safeURL .Src}}" alt="{{.Alt}}" style="width:100%;height:100%;aspect-ratio:4/3;object-fit:cover;border-radius:var(--radius,6px)" loading="lazy" />{{end}}{{end}}</div></div>{{end}}{{end}}

{{define "icon_list"}}<div class="zb-container"><ul style="list-style:none;margin:0;padding:0;display:grid;gap:0.5rem">{{range lines .Props "items"}}<li style="display:flex;gap:0.5rem"><strong aria-hidden="true" style="color:var(--color-primary,#0f172a)">{{propStr $.Props "icon" "✓"}}</strong><span>{{.}}</span></li>{{end}}</ul></div>{{end}}

{{define "counter"}}<div class="zb-container" style="text-align:center;padding-top:1rem;padding-bottom:1rem"><div style="font-size:2.375rem;font-weight:800;line-height:1.1;color:var(--color-primary,#0f172a)">{{propStr .Props "prefix" ""}}{{grouped .Props "value"}}{{propStr .Props "suffix" ""}}</div><div style="margin-top:0.4rem">{{propStr .Props "title" ""}}</div></div>{{end}}

{{define "progress_bar"}}{{$pct := num .Props "percentage" 0 0 100}}<div class="zb-container"><div style="display:flex;justify-content:space-between;font-weight:600;margin-bottom:0.35rem"><span>{{propStr .Props "title" ""}}</span><span>{{$pct}}%</span></div><div role="progressbar" aria-label="{{propStr .Props "title" "Progress"}}" aria-valuemin="0" aria-valuemax="100" aria-valuenow="{{$pct}}" style="height:10px;background:#e2e8f0;border-radius:999px;overflow:hidden"><div style="height:100%;border-radius:999px;background:{{color .Props "color" "#0f172a"}};width:{{$pct}}%"></div></div></div>{{end}}

{{define "testimonial"}}<div class="zb-container"><blockquote style="margin:0;padding:1.5rem;border:1px solid var(--color-border,#e2e8f0);border-radius:var(--radius,8px);background:var(--color-surface,#fff)"><p style="margin:0 0 1rem;font-style:italic">“{{propStr .Props "quote" ""}}”</p><footer style="display:flex;align-items:center;gap:0.65rem">{{$src := propStr .Props "avatar" ""}}{{if linkable $src}}<img src="{{safeURL $src}}" alt="" width="36" height="36" style="width:36px;height:36px;border-radius:50%;object-fit:cover" loading="lazy" />{{end}}<span><strong style="display:block">{{propStr .Props "author" ""}}</strong>{{propStr .Props "role" ""}}</span></footer></blockquote></div>{{end}}

{{define "tabs"}}<div class="zb-container"><div class="zb-tabs" style="position:relative;border:1px solid var(--color-border,#e2e8f0);border-radius:var(--radius,8px)"><input type="radio" id="{{.ID}}-1" name="{{.ID}}" checked /><label for="{{.ID}}-1">{{propStr .Props "tab1Title" "Tab 1"}}</label><input type="radio" id="{{.ID}}-2" name="{{.ID}}" /><label for="{{.ID}}-2">{{propStr .Props "tab2Title" "Tab 2"}}</label><input type="radio" id="{{.ID}}-3" name="{{.ID}}" /><label for="{{.ID}}-3">{{propStr .Props "tab3Title" "Tab 3"}}</label><div class="zb-tab-panels"><div>{{propStr .Props "tab1Content" ""}}</div><div>{{propStr .Props "tab2Content" ""}}</div><div>{{propStr .Props "tab3Content" ""}}</div></div></div></div>{{end}}

{{define "accordion"}}<div class="zb-container"><details open style="border:1px solid var(--color-border,#e2e8f0);border-radius:var(--radius,8px);padding:1rem;margin-bottom:0.5rem"><summary style="font-weight:600;cursor:pointer">{{propStr .Props "item1Title" ""}}</summary><p style="margin:0.5rem 0 0">{{propStr .Props "item1Body" ""}}</p></details><details style="border:1px solid var(--color-border,#e2e8f0);border-radius:var(--radius,8px);padding:1rem"><summary style="font-weight:600;cursor:pointer">{{propStr .Props "item2Title" ""}}</summary><p style="margin:0.5rem 0 0">{{propStr .Props "item2Body" ""}}</p></details></div>{{end}}

{{define "toggle"}}<div class="zb-container"><details style="border:1px solid var(--color-border,#e2e8f0);border-radius:var(--radius,8px);padding:1rem"><summary style="font-weight:600;cursor:pointer">{{propStr .Props "title" ""}}</summary><p style="margin:0.5rem 0 0">{{propStr .Props "body" ""}}</p></details></div>{{end}}

{{define "alert"}}{{$c := alert .Props}}<div class="zb-container"><div role="note" style="padding:0.9rem 1rem;border-radius:var(--radius,8px);background:{{$c.Background}};border:1px solid {{$c.Border}};color:{{$c.Text}}"><strong>{{propStr .Props "title" ""}}</strong><p style="margin:0.25rem 0 0">{{propStr .Props "description" ""}}</p></div></div>{{end}}

{{define "social_icons"}}<div class="zb-container" style="padding-top:0.5rem;padding-bottom:0.5rem;text-align:{{oneOf .Props "align" "center" "left" "right"}}">{{range links .Props "networks"}}{{if .URL}}<a href="{{safeURL .URL}}" rel="noopener noreferrer" style="display:inline-block;margin:0.2rem;padding:0.35rem 0.75rem;border:1px solid var(--color-border,#e2e8f0);border-radius:999px;font-size:0.8125rem;font-weight:600">{{.Label}}</a>{{else}}<span style="display:inline-block;margin:0.2rem;padding:0.35rem 0.75rem;border:1px solid var(--color-border,#e2e8f0);border-radius:999px;font-size:0.8125rem;font-weight:600">{{.Label}}</span>{{end}}{{end}}</div>{{end}}

{{define "video"}}{{$src := propStr .Props "url" ""}}{{if hostedVideo $src}}<div class="zb-container"><video src="{{safeURL $src}}" controls playsinline{{if propBool .Props "autoplay" false}} autoplay muted{{else}} preload="metadata"{{end}} style="display:block;width:100%;background:#0f172a;border-radius:var(--radius,8px);aspect-ratio:{{oneOf .Props "aspectRatio" "16/9" "4/3" "1/1" "21/9"}}"></video></div>{{else if linkable $src}}<div class="zb-container"><a href="{{safeURL $src}}" target="_blank" rel="noopener noreferrer" style="display:flex;align-items:center;justify-content:center;background:#0f172a;color:#f8fafc;border-radius:var(--radius,8px);aspect-ratio:{{oneOf .Props "aspectRatio" "16/9" "4/3" "1/1" "21/9"}}">▶ Watch video</a></div>{{end}}{{end}}

{{define "soundcloud"}}{{$src := propStr .Props "url" ""}}{{if linkable $src}}<div class="zb-container"><a href="{{safeURL $src}}" target="_blank" rel="noopener noreferrer" style="display:block;padding:1rem;border:1px solid #fed7aa;border-radius:var(--radius,8px);background:#fff7ed;color:#9a3412;font-weight:600">♫ {{propStr .Props "title" "Listen on SoundCloud"}}</a></div>{{end}}{{end}}

{{define "google_maps"}}{{$loc := propStr .Props "location" ""}}{{if $loc}}<div class="zb-container"><a href="{{mapsURL $loc}}" target="_blank" rel="noopener noreferrer" style="display:flex;align-items:center;justify-content:center;background:#e2e8f0;color:#334155;border-radius:var(--radius,8px);min-height:{{num .Props "height" 280 60 2000}}px">📍 {{$loc}}</a></div>{{end}}{{end}}

{{define "menu_anchor"}}{{with ident (propStr .Props "anchorId" "")}}<div id="{{.}}"></div>{{end}}{{end}}

{{define "html"}}<div class="zb-container">{{cleanHTML (propStr .Props "code" "")}}</div>{{end}}
`
