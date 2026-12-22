package themes

import (
	"fmt"
	"hash/fnv"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Breakpoints match the visual builder's Desktop / Tablet / Mobile canvas modes.
const (
	mediaTablet      = "@media (max-width:1024px)"
	mediaMobile      = "@media (max-width:767px)"
	mediaOnlyDesktop = "@media (min-width:1025px)"
	mediaOnlyTablet  = "@media (min-width:768px) and (max-width:1024px)"
)

// builderBaseCSS supports builder elements without shipping any JavaScript. It is emitted only for
// layouts that contain containers, builder widgets, or per-element styles.
const builderBaseCSS = `.zb-el{position:relative;box-sizing:border-box}` +
	`.zb-builder-inner{position:relative;z-index:2;display:flex;flex-direction:column;gap:16px;width:100%;min-height:80px;box-sizing:border-box}` +
	`.zb-builder-inner>*{min-width:0}` +
	`.zb-builder-inner .zb-container{max-width:none;padding-left:0;padding-right:0}` +
	`.zb-builder-overlay{position:absolute;inset:0;pointer-events:none}` +
	`.zb-builder-shape{position:absolute;left:0;right:0;overflow:hidden;pointer-events:none;z-index:1}` +
	`.zb-builder-shape svg{display:block;width:100%;height:100%}` +
	`.zb-tabs>input{position:absolute;opacity:0;pointer-events:none}` +
	`.zb-tabs>label{display:inline-block;padding:.65rem 1.1rem;cursor:pointer;font-weight:500;border-bottom:2px solid transparent}` +
	`.zb-tabs>input:checked+label{font-weight:600;border-bottom-color:var(--color-primary,#0f172a)}` +
	`.zb-tabs>input:focus-visible+label{outline:2px solid var(--color-primary,#0f172a);outline-offset:2px}` +
	`.zb-tab-panels{border-top:1px solid var(--color-border,#e2e8f0);padding:1.1rem}` +
	`.zb-tab-panels>div{display:none}` +
	`.zb-tabs>input:nth-of-type(1):checked~.zb-tab-panels>:nth-child(1),` +
	`.zb-tabs>input:nth-of-type(2):checked~.zb-tab-panels>:nth-child(2),` +
	`.zb-tabs>input:nth-of-type(3):checked~.zb-tab-panels>:nth-child(3){display:block}` +
	`@keyframes zb-fadeIn{from{opacity:0}}` +
	`@keyframes zb-fadeInUp{from{opacity:0;transform:translateY(24px)}}` +
	`@keyframes zb-fadeInDown{from{opacity:0;transform:translateY(-24px)}}` +
	`@keyframes zb-zoomIn{from{opacity:0;transform:scale(.92)}}` +
	`@keyframes zb-slideInLeft{from{opacity:0;transform:translateX(-32px)}}` +
	`.zb-anim-fadeIn{animation:zb-fadeIn .6s ease-out both}` +
	`.zb-anim-fadeInUp{animation:zb-fadeInUp .6s ease-out both}` +
	`.zb-anim-fadeInDown{animation:zb-fadeInDown .6s ease-out both}` +
	`.zb-anim-zoomIn{animation:zb-zoomIn .6s ease-out both}` +
	`.zb-anim-slideInLeft{animation:zb-slideInLeft .6s ease-out both}` +
	`@media (prefers-reduced-motion:reduce){[class*="zb-anim-"]{animation:none}}`

var (
	cssColorRe    = regexp.MustCompile(`^(#[0-9a-fA-F]{3,8}|[a-zA-Z]{3,30}|(?:rgb|hsl)a?\([0-9.,%/\s]{1,60}\)|var\(--[a-zA-Z0-9-]{1,60}\))$`)
	cssWidthRe    = regexp.MustCompile(`^(auto|[0-9]{1,5}(\.[0-9]{1,3})?(px|%|rem|em|vw))$`)
	cssPositionRe = regexp.MustCompile(`^[a-z0-9% ]{1,30}$`)
	fontWeightRe  = regexp.MustCompile(`^([1-9]00|normal|bold)$`)
	identRe       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,63}$`)

	cssURLEscaper = strings.NewReplacer(
		`"`, "%22", `'`, "%27", "(", "%28", ")", "%29", `\`, "%5C",
		"<", "%3C", ">", "%3E", " ", "%20", "\n", "", "\r", "", "\t", "", "\f", "",
	)

	builderShadows = map[string]string{
		"sm": "0 1px 3px rgba(15,23,42,0.08)",
		"md": "0 4px 14px rgba(15,23,42,0.12)",
		"lg": "0 12px 28px rgba(15,23,42,0.16)",
		"xl": "0 20px 44px rgba(15,23,42,0.22)",
	}
	builderShapes = map[string]string{
		"waves":    "M0,32 C240,96 480,0 720,48 C960,96 1200,16 1440,64 L1440,100 L0,100 Z",
		"slant":    "M0,100 L1440,0 L1440,100 Z",
		"curve":    "M0,100 Q720,0 1440,100 Z",
		"triangle": "M0,100 L720,0 L1440,100 Z",
	}
)

// builderSheet collects the scoped CSS for one rendered layout fragment.
type builderSheet struct {
	prefix string
	count  int
	used   bool
	css    strings.Builder
}

func newBuilderSheet(layout []byte) *builderSheet {
	h := fnv.New32a()
	_, _ = h.Write(layout)
	return &builderSheet{prefix: "zb-" + strconv.FormatUint(uint64(h.Sum32()), 36)}
}

// nextID returns an identifier unique within the page, stable across renders of the same layout.
func (s *builderSheet) nextID() string {
	s.used = true
	s.count++
	return fmt.Sprintf("%s-%d", s.prefix, s.count)
}

func (s *builderSheet) rule(media, selector string, decls []string) {
	if len(decls) == 0 {
		return
	}
	body := selector + "{" + strings.Join(decls, ";") + "}"
	if media != "" {
		body = media + "{" + body + "}"
	}
	s.css.WriteString(body)
}

func (s *builderSheet) styleTag() string {
	if !s.used {
		return ""
	}
	return "<style>" + builderBaseCSS + s.css.String() + "</style>\n"
}

func mapProp(m map[string]any, key string) map[string]any {
	v, _ := m[key].(map[string]any)
	return v
}

func strProp(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return strings.TrimSpace(v)
}

// numProp reads a finite number stored as a JSON number or numeric string.
func numProp(m map[string]any, key string) (float64, bool) {
	var n float64
	switch v := m[key].(type) {
	case float64:
		n = v
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return 0, false
		}
		n = parsed
	default:
		return 0, false
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false
	}
	return n, true
}

func clampNum(n, low, high float64) float64 { return math.Max(low, math.Min(high, n)) }

func fmtNum(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

func enumOr(val, fallback string, allowed ...string) string {
	for _, a := range allowed {
		if val == a {
			return val
		}
	}
	return fallback
}

// cssColor returns val only when it is a plain CSS color, so it can never add declarations.
func cssColor(val, fallback string) string {
	val = strings.TrimSpace(val)
	if cssColorRe.MatchString(val) {
		return val
	}
	return fallback
}

// cssImageURL returns a url("...") token for an allowlisted URL, or "".
func cssImageURL(raw string) string {
	safe := sanitizeURL(raw)
	if strings.HasPrefix(safe, "#") || strings.HasPrefix(strings.ToLower(safe), "mailto:") {
		return ""
	}
	return `url("` + cssURLEscaper.Replace(safe) + `")`
}

func cssIdent(val string) string {
	val = strings.TrimSpace(val)
	if identRe.MatchString(val) {
		return val
	}
	return ""
}

func cssClasses(val string) string {
	var out []string
	for _, c := range strings.Fields(val) {
		if cssIdent(c) != "" {
			out = append(out, c)
		}
	}
	return strings.Join(out, " ")
}

// responsive writes one rule per breakpoint that defines a value; the cascade handles inheritance.
func (s *builderSheet) responsive(selector string, decls func(viewport string) []string) {
	s.rule("", selector, decls("desktop"))
	s.rule(mediaTablet, selector, decls("tablet"))
	s.rule(mediaMobile, selector, decls("mobile"))
}

func spacingDecls(kind string, box map[string]any) []string {
	unit := enumOr(strProp(box, "unit"), "px", "px", "%", "rem")
	low := 0.0
	if kind == "margin" {
		low = -2000
	}
	var out []string
	for _, side := range []string{"top", "right", "bottom", "left"} {
		if n, ok := numProp(box, side); ok {
			out = append(out, fmt.Sprintf("%s-%s:%s%s", kind, side, fmtNum(clampNum(n, low, 2000)), unit))
		}
	}
	return out
}

func backgroundDecls(bg map[string]any) []string {
	switch strProp(bg, "type") {
	case "classic":
		var out []string
		if c := cssColor(strProp(bg, "color"), ""); c != "" {
			out = append(out, "background-color:"+c)
		}
		if img := cssImageURL(strProp(bg, "image")); img != "" {
			pos := strProp(bg, "position")
			if !cssPositionRe.MatchString(pos) {
				pos = "center"
			}
			out = append(out, "background-image:"+img, "background-repeat:no-repeat", "background-position:"+pos,
				"background-size:"+enumOr(strProp(bg, "size"), "cover", "cover", "contain", "auto"))
		}
		return out
	case "gradient":
		angle := 135.0
		if n, ok := numProp(bg, "gradientAngle"); ok {
			angle = clampNum(n, -360, 360)
		}
		return []string{fmt.Sprintf("background-image:linear-gradient(%sdeg,%s,%s)", fmtNum(angle),
			cssColor(strProp(bg, "gradientColorA"), "#0f172a"), cssColor(strProp(bg, "gradientColorB"), "#334155"))}
	}
	return nil
}

func borderDecls(border map[string]any) []string {
	var out []string
	line := enumOr(strProp(border, "type"), "", "solid", "dashed", "dotted", "double")
	if w, ok := numProp(border, "width"); ok && w > 0 && line != "" {
		out = append(out, fmt.Sprintf("border:%spx %s %s", fmtNum(clampNum(w, 0, 100)), line, cssColor(strProp(border, "color"), "#cbd5e1")))
	}
	if r, ok := numProp(border, "radius"); ok && r > 0 {
		out = append(out, fmt.Sprintf("border-radius:%spx", fmtNum(clampNum(r, 0, 1000))))
	}
	if sh, ok := builderShadows[strProp(border, "shadow")]; ok {
		out = append(out, "box-shadow:"+sh)
	}
	return out
}

func filterDecls(filters map[string]any) []string {
	var parts, out []string
	if n, ok := numProp(filters, "blur"); ok && n > 0 {
		parts = append(parts, fmt.Sprintf("blur(%spx)", fmtNum(clampNum(n, 0, 100))))
	}
	for _, name := range []string{"brightness", "contrast", "saturate"} {
		if n, ok := numProp(filters, name); ok && n != 100 {
			parts = append(parts, fmt.Sprintf("%s(%s%%)", name, fmtNum(clampNum(n, 0, 400))))
		}
	}
	if len(parts) > 0 {
		out = append(out, "filter:"+strings.Join(parts, " "))
	}
	if blend := enumOr(strProp(filters, "blendMode"), "", "multiply", "screen", "overlay", "darken", "lighten"); blend != "" {
		out = append(out, "mix-blend-mode:"+blend)
	}
	return out
}

// builderElement is the resolved wrapper for one styled block.
type builderElement struct {
	id      string // unique class name
	anchor  string
	classes string
}

// element registers the scoped CSS for props' _style and _advanced settings.
func (s *builderSheet) element(props map[string]any) builderElement {
	style, adv := mapProp(props, "_style"), mapProp(props, "_advanced")
	el := builderElement{id: s.nextID(), anchor: cssIdent(strProp(adv, "anchorId"))}
	sel := "." + el.id
	pos := mapProp(adv, "positioning")

	base := backgroundDecls(mapProp(style, "background"))
	base = append(base, borderDecls(mapProp(style, "border"))...)
	base = append(base, filterDecls(mapProp(style, "filters"))...)
	if c := cssColor(strProp(style, "textColor"), ""); c != "" {
		base = append(base, "color:"+c)
	}
	if w := strProp(style, "fontWeight"); fontWeightRe.MatchString(w) {
		base = append(base, "font-weight:"+w)
	}
	if n, ok := numProp(style, "lineHeight"); ok && n > 0 {
		base = append(base, "line-height:"+fmtNum(clampNum(n, 0, 10)))
	}
	if p := enumOr(strProp(pos, "position"), "", "relative", "absolute", "fixed"); p != "" {
		base = append(base, "position:"+p)
	}
	if n, ok := numProp(pos, "zIndex"); ok {
		base = append(base, fmt.Sprintf("z-index:%d", int(clampNum(n, -9999, 9999))))
	}
	if w := strProp(pos, "width"); cssWidthRe.MatchString(w) {
		base = append(base, "width:"+w)
	}
	s.rule("", sel, base)

	s.responsive(sel, func(vp string) []string {
		out := spacingDecls("padding", mapProp(mapProp(style, "padding"), vp))
		out = append(out, spacingDecls("margin", mapProp(mapProp(style, "margin"), vp))...)
		if a := enumOr(strProp(mapProp(style, "textAlign"), vp), "", "left", "center", "right", "justify"); a != "" {
			out = append(out, "text-align:"+a)
		}
		if n, ok := numProp(mapProp(style, "fontSize"), vp); ok && n > 0 {
			out = append(out, fmt.Sprintf("font-size:%spx", fmtNum(clampNum(n, 1, 500))))
		}
		if n, ok := numProp(mapProp(pos, "order"), vp); ok {
			out = append(out, fmt.Sprintf("order:%d", int(clampNum(n, -999, 999))))
		}
		return out
	})

	for _, v := range [][2]string{{"hideDesktop", mediaOnlyDesktop}, {"hideTablet", mediaOnlyTablet}, {"hideMobile", mediaMobile}} {
		if hide, _ := adv[v[0]].(bool); hide {
			s.rule(v[1], sel, []string{"display:none"})
		}
	}

	classes := []string{"zb-el", el.id}
	if a := enumOr(strProp(mapProp(style, "motion"), "entranceAnimation"), "", "fadeIn", "fadeInUp", "fadeInDown", "zoomIn", "slideInLeft"); a != "" {
		classes = append(classes, "zb-anim-"+a)
	}
	if c := cssClasses(strProp(adv, "customClass")); c != "" {
		classes = append(classes, c)
	}
	el.classes = strings.Join(classes, " ")
	return el
}

// containerLayout registers flex/grid CSS for a container's inner box.
func (s *builderSheet) containerLayout(id string, layout map[string]any) {
	sel := "." + id + ">.zb-builder-inner"
	grid := strProp(layout, "display") == "grid"

	base := []string{"align-items:" + enumOr(strProp(layout, "alignItems"), "stretch", "flex-start", "center", "flex-end")}
	if grid {
		base = append(base, "display:grid")
		if _, ok := numProp(mapProp(layout, "gridColumns"), "desktop"); !ok {
			base = append(base, "grid-template-columns:repeat(2,minmax(0,1fr))")
		}
	} else {
		base = append(base,
			"justify-content:"+enumOr(strProp(layout, "justifyContent"), "flex-start", "center", "flex-end", "space-between", "space-around"),
			"flex-wrap:"+enumOr(strProp(layout, "flexWrap"), "nowrap", "wrap"))
	}
	if n, ok := numProp(layout, "minHeight"); ok && n > 0 {
		base = append(base, fmt.Sprintf("min-height:%spx", fmtNum(clampNum(n, 0, 5000))))
	}
	if strProp(layout, "contentWidth") == "boxed" {
		width := 1140.0
		if n, ok := numProp(layout, "maxWidth"); ok && n > 0 {
			width = clampNum(n, 1, 10000)
		}
		base = append(base, fmt.Sprintf("max-width:%spx", fmtNum(width)), "margin-left:auto", "margin-right:auto")
	}
	s.rule("", sel, base)

	s.responsive(sel, func(vp string) []string {
		var out []string
		if grid {
			if n, ok := numProp(mapProp(layout, "gridColumns"), vp); ok {
				out = append(out, fmt.Sprintf("grid-template-columns:repeat(%d,minmax(0,1fr))", int(clampNum(n, 1, 12))))
			}
		} else if d := enumOr(strProp(mapProp(layout, "flexDirection"), vp), "", "row", "column", "row-reverse", "column-reverse"); d != "" {
			out = append(out, "flex-direction:"+d)
		}
		if n, ok := numProp(mapProp(layout, "gap"), vp); ok {
			out = append(out, fmt.Sprintf("gap:%spx", fmtNum(clampNum(n, 0, 1000))))
		}
		return out
	})
}

func (e builderElement) open(tag string) string {
	id := ""
	if e.anchor != "" {
		id = fmt.Sprintf(` id="%s"`, e.anchor)
	}
	return fmt.Sprintf(`<%s class="%s"%s>`, tag, e.classes, id)
}

func hasBuilderStyles(props map[string]any) bool {
	return len(mapProp(props, "_style")) > 0 || len(mapProp(props, "_advanced")) > 0
}

// wrapStyled applies a block's builder style settings, leaving unstyled blocks untouched.
func (s *builderSheet) wrapStyled(props map[string]any, blockHTML string) string {
	if !hasBuilderStyles(props) {
		return blockHTML
	}
	return s.element(props).open("div") + blockHTML + "</div>"
}

func (s *builderSheet) container(props map[string]any, childrenHTML string) string {
	el := s.element(props)
	s.containerLayout(el.id, mapProp(props, "_layout"))
	style := mapProp(props, "_style")

	var b strings.Builder
	b.WriteString(el.open("section"))
	bg := mapProp(style, "background")
	if c := cssColor(strProp(bg, "overlayColor"), ""); c != "" {
		opacity := 0.35
		if n, ok := numProp(bg, "overlayOpacity"); ok {
			opacity = clampNum(n, 0, 1)
		}
		fmt.Fprintf(&b, `<div class="zb-builder-overlay" style="background-color:%s;opacity:%s"></div>`, c, fmtNum(opacity))
	}
	divider := mapProp(style, "shapeDivider")
	for _, side := range []string{"top", "bottom"} {
		path, ok := builderShapes[strProp(divider, side)]
		if !ok {
			continue
		}
		height := 36.0
		if n, ok := numProp(divider, side+"Height"); ok && n > 0 {
			height = clampNum(n, 1, 1000)
		}
		flip := ""
		if side == "top" {
			flip = ";transform:rotate(180deg)"
		}
		fmt.Fprintf(&b, `<div class="zb-builder-shape" aria-hidden="true" style="%s:0;height:%spx%s"><svg viewBox="0 0 1440 100" preserveAspectRatio="none"><path d="%s" fill="%s"/></svg></div>`,
			side, fmtNum(height), flip, path, cssColor(strProp(divider, side+"Color"), "#ffffff"))
	}
	b.WriteString(`<div class="zb-builder-inner">`)
	b.WriteString(childrenHTML)
	b.WriteString(`</div></section>`)
	return b.String()
}
