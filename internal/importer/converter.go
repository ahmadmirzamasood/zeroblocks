package importer

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"golang.org/x/net/html"
)

// ShortcodeOccurrence records an unsupported WordPress shortcode or dynamic plugin block
// encountered during import so it can be surfaced in the structured Migration Report.
type ShortcodeOccurrence struct {
	Shortcode string `json:"shortcode"`
	Raw       string `json:"raw"`
	ItemTitle string `json:"item_title"`
	ItemSlug  string `json:"item_slug"`
	Action    string `json:"action"`
}

type tiptapDocument struct {
	Version int        `json:"version"`
	Editor  string     `json:"editor"`
	Doc     tiptapNode `json:"doc"`
}

type tiptapNode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text,omitempty"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Marks   []tiptapMark   `json:"marks,omitempty"`
	Content []tiptapNode   `json:"content,omitempty"`
}

type tiptapMark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

var (
	// Matches WordPress Gutenberg block comments: <!-- wp:name {...} --> and <!-- /wp:name -->
	gutenbergCommentRe = regexp.MustCompile(`(?s)<!--\s*/?wp:([a-zA-Z0-9_/-]+)(?:\s+\{.*?\})?\s*/?-->`)
	// Matches [caption ...]...[/caption] so inner image/text is preserved.
	captionShortcodeRe = regexp.MustCompile(`(?is)\[caption[^\]]*\](.*?)\[/caption\]`)
	// Matches paired shortcodes: [name ...]...[/name]
	pairedShortcodeRe = regexp.MustCompile(`(?is)\[([a-zA-Z][a-zA-Z0-9_-]*)(?:\s[^\]]*)?\](.*?)\[/([a-zA-Z][a-zA-Z0-9_-]*)\]`)
	// Matches self-closing shortcodes: [name ...]
	singleShortcodeRe = regexp.MustCompile(`\[([a-zA-Z][a-zA-Z0-9_-]*)(?:\s[^\]]*)?/?\]`)
)

var (
	htmlSanitizer    = buildHTMLSanitizer()
	commentSanitizer = bluemonday.StrictPolicy()
)

func buildHTMLSanitizer() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowElements("figure", "figcaption", "section", "article")
	p.AllowAttrs("alt", "src", "title", "width", "height").OnElements("img")
	p.AllowAttrs("href", "title", "rel").OnElements("a")
	p.AllowRelativeURLs(true)
	return p
}

// SanitizeCommentBody strips all HTML tags from an imported comment body using bluemonday.
func SanitizeCommentBody(raw string) string {
	return strings.TrimSpace(commentSanitizer.Sanitize(raw))
}

// DetectUnsupportedShortcodes scans contentHTML for WordPress shortcodes and non-core
// dynamic Gutenberg plugin blocks without mutating the input.
func DetectUnsupportedShortcodes(contentHTML, itemTitle, itemSlug string) []ShortcodeOccurrence {
	var found []ShortcodeOccurrence

	// Check for non-core namespaced Gutenberg blocks (e.g. <!-- wp:gravityforms/form /-->).
	for _, m := range gutenbergCommentRe.FindAllStringSubmatch(contentHTML, -1) {
		if len(m) < 2 {
			continue
		}
		blockName := m[1]
		if strings.Contains(blockName, "/") && !strings.HasPrefix(blockName, "core/") && !strings.HasPrefix(m[0], "<!-- /") {
			found = append(found, ShortcodeOccurrence{
				Shortcode: "wp:" + blockName,
				Raw:       truncateSnippet(m[0], 140),
				ItemTitle: itemTitle,
				ItemSlug:  itemSlug,
				Action:    "stripped_block_comment",
			})
		}
	}

	// Ignore [caption] which is unwrapped cleanly.
	cleaned := captionShortcodeRe.ReplaceAllString(contentHTML, "$1")
	cleaned = gutenbergCommentRe.ReplaceAllString(cleaned, "")

	// Detect paired shortcodes first.
	for _, m := range pairedShortcodeRe.FindAllStringSubmatch(cleaned, -1) {
		if len(m) < 4 {
			continue
		}
		if !strings.EqualFold(m[1], m[3]) {
			continue
		}
		found = append(found, ShortcodeOccurrence{
			Shortcode: m[1],
			Raw:       truncateSnippet(m[0], 140),
			ItemTitle: itemTitle,
			ItemSlug:  itemSlug,
			Action:    "stripped_from_body",
		})
	}
	cleaned = pairedShortcodeRe.ReplaceAllStringFunc(cleaned, func(match string) string {
		m := pairedShortcodeRe.FindStringSubmatch(match)
		if len(m) >= 4 && strings.EqualFold(m[1], m[3]) {
			return ""
		}
		return match
	})

	// Detect self-closing / standalone shortcodes.
	for _, m := range singleShortcodeRe.FindAllStringSubmatch(cleaned, -1) {
		if len(m) < 2 {
			continue
		}
		found = append(found, ShortcodeOccurrence{
			Shortcode: m[1],
			Raw:       truncateSnippet(m[0], 140),
			ItemTitle: itemTitle,
			ItemSlug:  itemSlug,
			Action:    "stripped_from_body",
		})
	}

	return found
}

// ConvertHTMLToCanonicalJSON converts WordPress HTML / Gutenberg block markup into
// ZeroBlocks' canonical Tiptap/ProseMirror JSON layout tree after:
//  1. Recording and stripping unsupported shortcodes & Gutenberg block comments
//  2. Rewriting downloaded media URLs
//  3. Sanitizing HTML via bluemonday
func ConvertHTMLToCanonicalJSON(
	rawHTML string,
	urlRewrites map[string]string,
	itemTitle string,
	itemSlug string,
) (json.RawMessage, []ShortcodeOccurrence, error) {
	shortcodes := DetectUnsupportedShortcodes(rawHTML, itemTitle, itemSlug)

	// 1. Unwrap [caption] shortcodes so embedded images remain intact.
	processed := captionShortcodeRe.ReplaceAllString(rawHTML, "$1")

	// 2. Strip Gutenberg block comments.
	processed = gutenbergCommentRe.ReplaceAllString(processed, "\n")

	// 3. Strip unsupported paired and single shortcodes.
	processed = pairedShortcodeRe.ReplaceAllStringFunc(processed, func(match string) string {
		m := pairedShortcodeRe.FindStringSubmatch(match)
		if len(m) >= 4 && strings.EqualFold(m[1], m[3]) {
			return ""
		}
		return match
	})
	processed = singleShortcodeRe.ReplaceAllString(processed, "")

	// 4. Rewrite downloaded media URLs.
	for oldURL, newURL := range urlRewrites {
		if oldURL != "" && newURL != "" {
			processed = strings.ReplaceAll(processed, oldURL, newURL)
		}
	}

	// 5. Sanitize HTML with bluemonday before parsing into canonical JSON blocks.
	sanitized := htmlSanitizer.Sanitize(processed)

	// 6. Parse sanitized HTML into Tiptap canonical JSON nodes.
	blocks := parseSanitizedHTMLToBlocks(sanitized)
	if len(blocks) == 0 {
		blocks = []tiptapNode{{Type: "paragraph"}}
	}

	doc := tiptapDocument{
		Version: 1,
		Editor:  "document",
		Doc: tiptapNode{
			Type:    "doc",
			Content: blocks,
		},
	}

	encoded, err := json.Marshal(doc)
	if err != nil {
		return nil, shortcodes, err
	}
	return json.RawMessage(encoded), shortcodes, nil
}

func parseSanitizedHTMLToBlocks(sanitized string) []tiptapNode {
	root, err := html.Parse(strings.NewReader("<body>" + sanitized + "</body>"))
	if err != nil {
		text := strings.TrimSpace(sanitized)
		if text == "" {
			return nil
		}
		return []tiptapNode{{
			Type:    "paragraph",
			Content: []tiptapNode{{Type: "text", Text: text}},
		}}
	}

	body := findBodyNode(root)
	if body == nil {
		return nil
	}

	var blocks []tiptapNode
	var inlineBuf []tiptapNode

	flushInline := func() {
		if len(inlineBuf) == 0 {
			return
		}
		trimmed := trimInlineNodes(inlineBuf)
		if len(trimmed) > 0 {
			blocks = append(blocks, tiptapNode{
				Type:    "paragraph",
				Content: trimmed,
			})
		}
		inlineBuf = nil
	}

	for c := body.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case html.TextNode:
			if strings.TrimSpace(c.Data) == "" {
				continue
			}
			// Split classic WP double-newline paragraphs when raw text wasn't wrapped in <p>.
			parts := strings.Split(strings.ReplaceAll(c.Data, "\r\n", "\n"), "\n\n")
			if len(parts) > 1 {
				flushInline()
				for _, part := range parts {
					if t := strings.TrimSpace(part); t != "" {
						blocks = append(blocks, tiptapNode{
							Type:    "paragraph",
							Content: []tiptapNode{{Type: "text", Text: t}},
						})
					}
				}
			} else {
				inlineBuf = append(inlineBuf, tiptapNode{Type: "text", Text: c.Data})
			}

		case html.ElementNode:
			tag := strings.ToLower(c.Data)
			if isBlockElement(tag) {
				flushInline()
				blocks = append(blocks, convertBlockElement(c)...)
			} else if tag == "img" {
				flushInline()
				if imgNode, ok := convertImageElement(c); ok {
					blocks = append(blocks, imgNode)
				}
			} else {
				inlineBuf = append(inlineBuf, collectInlineNodes(c, nil)...)
			}
		}
	}
	flushInline()

	return blocks
}

func findBodyNode(n *html.Node) *html.Node {
	if n.Type == html.ElementNode && strings.EqualFold(n.Data, "body") {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findBodyNode(c); found != nil {
			return found
		}
	}
	return nil
}

func isBlockElement(tag string) bool {
	switch tag {
	case "p", "h1", "h2", "h3", "h4", "h5", "h6",
		"ul", "ol", "blockquote", "pre", "hr",
		"figure", "div", "section", "article":
		return true
	default:
		return false
	}
}

func convertBlockElement(n *html.Node) []tiptapNode {
	tag := strings.ToLower(n.Data)
	switch tag {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		lvl, _ := strconv.Atoi(tag[1:])
		if lvl < 1 || lvl > 6 {
			lvl = 2
		}
		inlines := trimInlineNodes(collectInlineNodes(n, nil))
		if len(inlines) == 0 {
			return nil
		}
		return []tiptapNode{{
			Type:    "heading",
			Attrs:   map[string]any{"level": lvl},
			Content: inlines,
		}}

	case "p":
		var out []tiptapNode
		var inlineBuf []tiptapNode
		flush := func() {
			trimmed := trimInlineNodes(inlineBuf)
			if len(trimmed) > 0 {
				out = append(out, tiptapNode{Type: "paragraph", Content: trimmed})
			}
			inlineBuf = nil
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && strings.EqualFold(c.Data, "img") {
				flush()
				if imgNode, ok := convertImageElement(c); ok {
					out = append(out, imgNode)
				}
				continue
			}
			inlineBuf = append(inlineBuf, collectInlineNodes(c, nil)...)
		}
		flush()
		return out

	case "ul", "ol":
		listType := "bulletList"
		if tag == "ol" {
			listType = "orderedList"
		}
		var items []tiptapNode
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && strings.EqualFold(c.Data, "li") {
				inlines := trimInlineNodes(collectInlineNodes(c, nil))
				if len(inlines) > 0 {
					items = append(items, tiptapNode{
						Type: "listItem",
						Content: []tiptapNode{{
							Type:    "paragraph",
							Content: inlines,
						}},
					})
				}
			}
		}
		if len(items) == 0 {
			return nil
		}
		return []tiptapNode{{Type: listType, Content: items}}

	case "blockquote":
		var inner []tiptapNode
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && isBlockElement(strings.ToLower(c.Data)) {
				inner = append(inner, convertBlockElement(c)...)
			} else {
				inlines := trimInlineNodes(collectInlineNodes(c, nil))
				if len(inlines) > 0 {
					inner = append(inner, tiptapNode{Type: "paragraph", Content: inlines})
				}
			}
		}
		if len(inner) == 0 {
			return nil
		}
		return []tiptapNode{{Type: "blockquote", Content: inner}}

	case "pre":
		codeText := extractRawText(n)
		if strings.TrimSpace(codeText) == "" {
			return nil
		}
		return []tiptapNode{{
			Type:    "codeBlock",
			Content: []tiptapNode{{Type: "text", Text: codeText}},
		}}

	case "hr":
		return []tiptapNode{{Type: "horizontalRule"}}

	case "figure":
		var out []tiptapNode
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && strings.EqualFold(c.Data, "img") {
				if imgNode, ok := convertImageElement(c); ok {
					out = append(out, imgNode)
				}
			} else if c.Type == html.ElementNode && strings.EqualFold(c.Data, "a") {
				for gc := c.FirstChild; gc != nil; gc = gc.NextSibling {
					if gc.Type == html.ElementNode && strings.EqualFold(gc.Data, "img") {
						if imgNode, ok := convertImageElement(gc); ok {
							out = append(out, imgNode)
						}
					}
				}
			} else if c.Type == html.ElementNode && strings.EqualFold(c.Data, "figcaption") {
				inlines := trimInlineNodes(collectInlineNodes(c, []tiptapMark{{Type: "italic"}}))
				if len(inlines) > 0 {
					out = append(out, tiptapNode{Type: "paragraph", Content: inlines})
				}
			}
		}
		return out

	default:
		// div, section, article: recursively flatten block children.
		var out []tiptapNode
		var inlineBuf []tiptapNode
		flush := func() {
			trimmed := trimInlineNodes(inlineBuf)
			if len(trimmed) > 0 {
				out = append(out, tiptapNode{Type: "paragraph", Content: trimmed})
			}
			inlineBuf = nil
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && isBlockElement(strings.ToLower(c.Data)) {
				flush()
				out = append(out, convertBlockElement(c)...)
			} else if c.Type == html.ElementNode && strings.EqualFold(c.Data, "img") {
				flush()
				if imgNode, ok := convertImageElement(c); ok {
					out = append(out, imgNode)
				}
			} else {
				inlineBuf = append(inlineBuf, collectInlineNodes(c, nil)...)
			}
		}
		flush()
		return out
	}
}

func convertImageElement(n *html.Node) (tiptapNode, bool) {
	src := strings.TrimSpace(getAttr(n, "src"))
	if src == "" {
		return tiptapNode{}, false
	}
	alt := strings.TrimSpace(getAttr(n, "alt"))
	return tiptapNode{
		Type: "image",
		Attrs: map[string]any{
			"src": src,
			"alt": alt,
		},
	}, true
}

func collectInlineNodes(n *html.Node, marks []tiptapMark) []tiptapNode {
	switch n.Type {
	case html.TextNode:
		if n.Data == "" {
			return nil
		}
		node := tiptapNode{Type: "text", Text: n.Data}
		if len(marks) > 0 {
			cp := make([]tiptapMark, len(marks))
			copy(cp, marks)
			node.Marks = cp
		}
		return []tiptapNode{node}

	case html.ElementNode:
		tag := strings.ToLower(n.Data)
		if tag == "br" {
			return []tiptapNode{{Type: "hardBreak"}}
		}
		nextMarks := marks
		switch tag {
		case "strong", "b":
			nextMarks = appendMark(marks, tiptapMark{Type: "bold"})
		case "em", "i":
			nextMarks = appendMark(marks, tiptapMark{Type: "italic"})
		case "s", "del", "strike":
			nextMarks = appendMark(marks, tiptapMark{Type: "strike"})
		case "code":
			nextMarks = appendMark(marks, tiptapMark{Type: "code"})
		case "a":
			href := strings.TrimSpace(getAttr(n, "href"))
			if href != "" {
				nextMarks = appendMark(marks, tiptapMark{
					Type:  "link",
					Attrs: map[string]any{"href": href},
				})
			}
		}
		var out []tiptapNode
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			out = append(out, collectInlineNodes(c, nextMarks)...)
		}
		return out
	}
	return nil
}

func appendMark(existing []tiptapMark, m tiptapMark) []tiptapMark {
	out := make([]tiptapMark, 0, len(existing)+1)
	out = append(out, existing...)
	out = append(out, m)
	return out
}

func trimInlineNodes(nodes []tiptapNode) []tiptapNode {
	if len(nodes) == 0 {
		return nil
	}
	hasContent := false
	for _, n := range nodes {
		if n.Type != "text" || strings.TrimSpace(n.Text) != "" {
			hasContent = true
			break
		}
	}
	if !hasContent {
		return nil
	}
	return nodes
}

func extractRawText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if cur.Type == html.TextNode {
			b.WriteString(cur.Data)
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func getAttr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, name) {
			return a.Val
		}
	}
	return ""
}

func truncateSnippet(s string, maxLen int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > maxLen {
		return s[:maxLen] + "..."
	}
	return s
}
