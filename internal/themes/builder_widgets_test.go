package themes_test

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/ahmadmirzamasood/zeroblocks/internal/themes"
)

// renderHomeBlocks publishes blocks as the home template and returns the public HTML.
func renderHomeBlocks(t *testing.T, blocksJSON string) string {
	t.Helper()
	svc, _, _ := newTestThemeService(t)
	ctx := context.Background()
	_, err := svc.UpsertTemplate(ctx, adminPrincipal(), "journal", themes.SlotHome, themes.UpsertTemplateInput{
		Name:   "Builder Test",
		Layout: json.RawMessage(`{"version":1,"editor":"visual","content":` + blocksJSON + `}`),
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("UpsertTemplate: %v", err)
	}
	res, err := svc.RenderPublicPath(ctx, "/")
	if err != nil {
		t.Fatalf("RenderPublicPath(/): %v", err)
	}
	return string(res.HTML)
}

func assertContains(t *testing.T, html string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(html, want) {
			t.Errorf("rendered HTML missing %q\n%s", want, html)
		}
	}
}

func assertNotContains(t *testing.T, html string, bads ...string) {
	t.Helper()
	for _, bad := range bads {
		if strings.Contains(html, bad) {
			t.Errorf("rendered HTML unexpectedly contains %q\n%s", bad, html)
		}
	}
}

func TestBuilderWidgetsPublishTheirContent(t *testing.T) {
	tests := []struct {
		name   string
		blocks string
		want   []string
	}{
		{"heading tag", `[{"type":"heading","props":{"text":"Big","tag":"h1"}}]`, []string{"<h1>Big</h1>"}},
		{"heading h6", `[{"type":"heading","props":{"text":"Tiny","tag":"h6"}}]`, []string{"<h6>Tiny</h6>"}},
		{"heading legacy level", `[{"type":"heading","props":{"text":"Old","level":"h3"}}]`, []string{"<h3>Old</h3>"}},
		{"spacer height", `[{"type":"spacer","props":{"height":72}}]`, []string{"height:72px"}},
		{"spacer legacy size", `[{"type":"spacer","props":{"size":"lg"}}]`, []string{"zb-spacer-lg"}},
		{"button size and outline", `[{"type":"button","props":{"label":"Go","url":"/x","size":"lg","variant":"outline"}}]`, []string{`href="/x"`, "padding:0.8rem 1.6rem", "background:transparent"}},
		{"text columns", `[{"type":"text_editor","props":{"text":"Body","columns":"2"}}]`, []string{"Body", "column-count:2"}},
		{"divider", `[{"type":"divider","props":{"style":"dashed","color":"#ff0000","weight":3,"label":"Or"}}]`, []string{"3px dashed #ff0000", "Or"}},
		{"icon", `[{"type":"icon","props":{"symbol":"A","size":64,"color":"#00ff00","align":"right"}}]`, []string{"font-size:64px", "color:#00ff00", "text-align:right"}},
		{"stars", `[{"type":"star_rating","props":{"rating":3,"title":"Fine"}}]`, []string{"★★★☆☆", "Fine"}},
		{"gallery", `[{"type":"basic_gallery","props":{"columns":4,"images":"/media/a.jpg\n/media/b.jpg"}}]`, []string{`src="/media/a.jpg"`, `src="/media/b.jpg"`, "repeat(4,minmax(0,1fr))"}},
		{"carousel", `[{"type":"image_carousel","props":{"columns":2,"slides":"One, Two","images":"/media/a.jpg\n/media/b.jpg"}}]`, []string{`src="/media/a.jpg"`, `alt="Two"`}},
		{"counter", `[{"type":"counter","props":{"value":12500,"suffix":"+","title":"Sites"}}]`, []string{"12,500&#43;", "Sites"}},
		{"progress clamps", `[{"type":"progress_bar","props":{"percentage":250,"title":"P"}}]`, []string{"width:100%", ">100%<"}},
		{"testimonial avatar", `[{"type":"testimonial","props":{"quote":"Q","author":"Al","role":"CTO","avatar":"/media/al.jpg"}}]`, []string{"Q", "Al", "CTO", `src="/media/al.jpg"`}},
		{"every tab", `[{"type":"tabs","props":{"tab1Title":"T1","tab1Content":"C1","tab2Title":"T2","tab2Content":"C2","tab3Title":"T3","tab3Content":"C3"}}]`, []string{"T1", "C1", "T2", "C2", "T3", "C3"}},
		{"alert type", `[{"type":"alert","props":{"type":"danger","title":"Stop"}}]`, []string{"#fef2f2", "Stop"}},
		{"social links", `[{"type":"social_icons","props":{"networks":"GitHub|https://github.com/x, Mastodon"}}]`, []string{`href="https://github.com/x"`, "GitHub", "Mastodon"}},
		{"soundcloud", `[{"type":"soundcloud","props":{"url":"https://soundcloud.com/a/b","title":"Track"}}]`, []string{`href="https://soundcloud.com/a/b"`, "Track"}},
		{"hosted video", `[{"type":"video","props":{"url":"/media/v.mp4","aspectRatio":"4/3"}}]`, []string{`<video`, `src="/media/v.mp4"`, "aspect-ratio:4/3"}},
		{"external video", `[{"type":"video","props":{"url":"https://youtu.be/abc"}}]`, []string{`href="https://youtu.be/abc"`}},
		{"maps", `[{"type":"google_maps","props":{"location":"Lahore & Co","height":300}}]`, []string{"https://www.google.com/maps/search/", "Lahore", "min-height:300px"}},
		{"html", `[{"type":"html","props":{"code":"<div class=\"box\"><strong>Hi</strong></div>"}}]`, []string{`<div class="box"><strong>Hi</strong></div>`}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assertContains(t, renderHomeBlocks(t, tc.blocks), tc.want...)
		})
	}
}

func TestBuilderContainerPublishesCanvasStyles(t *testing.T) {
	html := renderHomeBlocks(t, `[{"type":"container","props":{
		"_layout":{"display":"flex","flexDirection":{"desktop":"row","mobile":"column"},"justifyContent":"space-between","alignItems":"center","flexWrap":"wrap","gap":{"desktop":24,"mobile":8},"minHeight":200,"contentWidth":"boxed","maxWidth":900},
		"_style":{
			"padding":{"desktop":{"top":40},"tablet":{"top":20},"mobile":{"top":10}},
			"margin":{"desktop":{"bottom":12}},
			"background":{"type":"gradient","gradientColorA":"#111111","gradientColorB":"#222222","gradientAngle":90,"overlayColor":"#000000","overlayOpacity":0.5},
			"border":{"type":"solid","width":2,"color":"#333333","radius":6,"shadow":"md"},
			"shapeDivider":{"bottom":"waves"},
			"filters":{"blur":2,"blendMode":"multiply"},
			"motion":{"entranceAnimation":"fadeInUp"}},
		"_advanced":{"anchorId":"intro","customClass":"promo wide","hideTablet":true,"positioning":{"position":"relative","zIndex":5}}
	},"children":[{"type":"container","props":{"_layout":{"display":"grid","gridColumns":{"desktop":3,"mobile":1}}},"children":[{"type":"heading","props":{"text":"Nested","tag":"h4"}}]}]}]`)

	assertContains(t, html,
		"flex-direction:row", "flex-direction:column", "justify-content:space-between", "align-items:center",
		"flex-wrap:wrap", "gap:24px", "gap:8px", "min-height:200px", "max-width:900px",
		"padding-top:40px", "padding-top:20px", "padding-top:10px", "margin-bottom:12px",
		"linear-gradient(90deg,#111111,#222222)", "opacity:0.5",
		"border:2px solid #333333", "border-radius:6px", "box-shadow:", "<svg", "blur(2px)", "mix-blend-mode:multiply",
		"zb-anim-fadeInUp", "prefers-reduced-motion", `id="intro"`, "promo wide", "z-index:5",
		"grid-template-columns:repeat(3,minmax(0,1fr))", "grid-template-columns:repeat(1,minmax(0,1fr))",
		"<h4>Nested</h4>", "@media (max-width:1024px)", "@media (max-width:767px)",
		"@media (min-width:768px) and (max-width:1024px)",
	)
}

func TestBuilderStylesApplyToWidgetsAndThemeBlocks(t *testing.T) {
	html := renderHomeBlocks(t, `[
		{"type":"icon_box","props":{"title":"A","_style":{"padding":{"desktop":{"left":33}}}}},
		{"type":"hero","props":{"heading":"H","_advanced":{"hideMobile":true}}}]`)
	assertContains(t, html, "padding-left:33px", "display:none")

	// Element classes must be unique so one element's rules never leak onto another.
	classes := regexp.MustCompile(`class="zb-el (zb-[a-z0-9]+-\d+)`).FindAllStringSubmatch(html, -1)
	if len(classes) != 2 || classes[0][1] == classes[1][1] {
		t.Fatalf("expected two distinct element classes, got %v", classes)
	}
}

func TestBuilderRejectsInjection(t *testing.T) {
	html := renderHomeBlocks(t, `[
		{"type":"video","props":{"url":"javascript:alert(1)"}},
		{"type":"soundcloud","props":{"url":"javascript:alert(2)"}},
		{"type":"social_icons","props":{"networks":"X|javascript:alert(3)"}},
		{"type":"image_box","props":{"image":"javascript:alert(4)","title":"<script>t()</script>"}},
		{"type":"html","props":{"code":"<img src=x onerror=alert(5)><script>alert(6)</script><p onclick=\"x()\">ok</p>"}},
		{"type":"menu_anchor","props":{"anchorId":"a\" onmouseover=\"evil()"}},
		{"type":"star_rating","props":{"color":"red;position:fixed;inset:0"}},
		{"type":"icon","props":{"align":"left;evil:1","color":"url(//evil.test/c)"}},
		{"type":"container","props":{
			"_layout":{"flexDirection":{"desktop":"row;evil:1"},"justifyContent":"x}body{evil:1"},
			"_style":{"background":{"type":"classic","color":"red}</style><script>s()</script>","image":"/a.png\");breakout:1;x:url(\""},
				"border":{"type":"solid;evil:1","width":1,"color":"red;evil:1"}},
			"_advanced":{"anchorId":"\"><script>i()</script>","customClass":"ok \"><script>c()</script>"}},
		 "children":[]}]`)
	assertNotContains(t, html,
		"javascript:", "<script", "onerror", "onclick", "onmouseover=", "evil:1", "position:fixed", "evil.test",
	)
	// The background image payload must stay percent-encoded inside one quoted url() token.
	assertContains(t, html, "ok</p>", `url("/a.png%22%29;breakout:1;x:url%28%22")`)
}

func TestLayoutsWithoutBuilderElementsAreUnchanged(t *testing.T) {
	html := renderHomeBlocks(t, `[{"type":"hero","props":{"heading":"Plain"}}]`)
	assertNotContains(t, html, "zb-el", "zb-anim", "zb-builder")
}
