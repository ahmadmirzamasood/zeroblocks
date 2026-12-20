package importer

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// MaxXMLUploadBytes caps WXR XML upload size at 50 MiB.
const MaxXMLUploadBytes int64 = 50 << 20

// ErrMalformedXML is returned when the uploaded XML cannot be parsed as a valid WXR document.
var ErrMalformedXML = errors.New("malformed WXR XML")

// WXRDocument holds the streamed result of a WordPress eXtended RSS (.xml) export.
type WXRDocument struct {
	SiteTitle  string
	SiteURL    string
	WXRVersion string
	Authors    []WXRAuthor
	Categories []WXRCategory
	Tags       []WXRTag
	Terms      []WXRTerm
	Items      []WXRItem
}

// WXRAuthor represents a <wp:author> record.
type WXRAuthor struct {
	ID          string
	Login       string
	Email       string
	DisplayName string
	FirstName   string
	LastName    string
}

// WXRCategory represents a <wp:category> record.
type WXRCategory struct {
	TermID      string
	Slug        string
	ParentSlug  string
	Name        string
	Description string
}

// WXRTag represents a <wp:tag> record.
type WXRTag struct {
	TermID      string
	Slug        string
	Name        string
	Description string
}

// WXRTerm represents a generic <wp:term> record (such as nav_menu).
type WXRTerm struct {
	TermID      string
	Taxonomy    string
	Slug        string
	ParentSlug  string
	Name        string
	Description string
}

// WXRItemCategory represents a <category domain="..." nicename="..."> tag on an item.
type WXRItemCategory struct {
	Domain   string
	Nicename string
	Name     string
}

// WXRComment represents a <wp:comment> record attached to an item.
type WXRComment struct {
	ID          string
	Author      string
	AuthorEmail string
	AuthorURL   string
	Date        string
	DateGMT     string
	Content     string
	Approved    string
	ParentID    string
	Type        string
}

// WXRItem represents an <item> (post, page, attachment, nav_menu_item, etc.).
type WXRItem struct {
	PostID        string
	Title         string
	Link          string
	PubDate       string
	Creator       string
	GUID          string
	Description   string
	ContentHTML   string
	ExcerptHTML   string
	PostDate      string
	PostDateGMT   string
	PostName      string
	Status        string
	PostParent    string
	MenuOrder     int
	PostType      string
	AttachmentURL string
	Categories    []WXRItemCategory
	PostMeta      map[string]string
	Comments      []WXRComment
}

// PreviewCounts summarizes entities found in a WXR export during dry-run preview.
type PreviewCounts struct {
	Posts      int `json:"posts"`
	Pages      int `json:"pages"`
	Drafts     int `json:"drafts"`
	Categories int `json:"categories"`
	Tags       int `json:"tags"`
	Authors    int `json:"authors"`
	Menus      int `json:"menus"`
	MenuItems  int `json:"menu_items"`
	Comments   int `json:"comments"`
	MediaURLs  int `json:"media_urls"`
}

// Preview is returned by the dry-run preview endpoint without touching the database.
type Preview struct {
	SiteTitle          string                `json:"site_title"`
	SiteURL            string                `json:"site_url"`
	WXRVersion         string                `json:"wxr_version"`
	Counts             PreviewCounts         `json:"counts"`
	MediaURLs          []string              `json:"media_urls"`
	ShortcodesDetected []ShortcodeOccurrence `json:"shortcodes_detected"`
	Warnings           []string              `json:"warnings"`
}

var imgSrcAttrRe = regexp.MustCompile(`(?i)<img\b[^>]*\bsrc\s*=\s*["']([^"']+)["']`)

// ParseWXR streams a WordPress WXR XML export token-by-token using encoding/xml.Decoder.
func ParseWXR(r io.Reader) (*WXRDocument, error) {
	if r == nil {
		return nil, fmt.Errorf("%w: empty reader", ErrMalformedXML)
	}

	dec := xml.NewDecoder(io.LimitReader(r, MaxXMLUploadBytes+1))
	dec.Strict = true

	doc := &WXRDocument{}
	var (
		seenRSS     bool
		seenChannel bool
		inChannel   bool
	)

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrMalformedXML, err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			local := strings.ToLower(t.Name.Local)
			if !seenRSS {
				if local != "rss" {
					return nil, fmt.Errorf("%w: expected <rss> root element, got <%s>", ErrMalformedXML, t.Name.Local)
				}
				seenRSS = true
				continue
			}

			if !inChannel {
				if local == "channel" {
					seenChannel = true
					inChannel = true
				}
				continue
			}

			// Inside <channel>
			switch local {
			case "title":
				val, err := readElementText(dec)
				if err != nil {
					return nil, err
				}
				doc.SiteTitle = strings.TrimSpace(val)
			case "link":
				val, err := readElementText(dec)
				if err != nil {
					return nil, err
				}
				if doc.SiteURL == "" {
					doc.SiteURL = strings.TrimSpace(val)
				}
			case "base_site_url", "base_blog_url":
				val, err := readElementText(dec)
				if err != nil {
					return nil, err
				}
				if trimmed := strings.TrimSpace(val); trimmed != "" {
					doc.SiteURL = trimmed
				}
			case "wxr_version":
				val, err := readElementText(dec)
				if err != nil {
					return nil, err
				}
				doc.WXRVersion = strings.TrimSpace(val)
			case "author":
				author, err := decodeAuthor(dec)
				if err != nil {
					return nil, err
				}
				doc.Authors = append(doc.Authors, author)
			case "category":
				cat, err := decodeCategory(dec)
				if err != nil {
					return nil, err
				}
				doc.Categories = append(doc.Categories, cat)
			case "tag":
				tag, err := decodeTag(dec)
				if err != nil {
					return nil, err
				}
				doc.Tags = append(doc.Tags, tag)
			case "term":
				term, err := decodeTerm(dec)
				if err != nil {
					return nil, err
				}
				doc.Terms = append(doc.Terms, term)
			case "item":
				item, err := decodeItem(dec)
				if err != nil {
					return nil, err
				}
				doc.Items = append(doc.Items, item)
			default:
				if err := dec.Skip(); err != nil {
					return nil, fmt.Errorf("%w: %w", ErrMalformedXML, err)
				}
			}

		case xml.EndElement:
			if inChannel && strings.EqualFold(t.Name.Local, "channel") {
				inChannel = false
			}
		}
	}

	if !seenRSS || !seenChannel {
		return nil, fmt.Errorf("%w: missing <rss><channel> structure", ErrMalformedXML)
	}

	return doc, nil
}

// BuildPreview computes dry-run preview statistics from a parsed WXRDocument without touching the DB.
func BuildPreview(doc *WXRDocument) Preview {
	preview := Preview{
		SiteTitle:          doc.SiteTitle,
		SiteURL:            doc.SiteURL,
		WXRVersion:         doc.WXRVersion,
		MediaURLs:          []string{},
		ShortcodesDetected: []ShortcodeOccurrence{},
		Warnings:           []string{},
	}

	authorLogins := make(map[string]bool, len(doc.Authors))
	for _, a := range doc.Authors {
		key := strings.ToLower(strings.TrimSpace(a.Login))
		if key != "" {
			authorLogins[key] = true
		}
	}

	catSlugs := make(map[string]bool, len(doc.Categories))
	for _, c := range doc.Categories {
		if s := strings.TrimSpace(c.Slug); s != "" {
			catSlugs[s] = true
		}
	}
	tagSlugs := make(map[string]bool, len(doc.Tags))
	for _, tg := range doc.Tags {
		if s := strings.TrimSpace(tg.Slug); s != "" {
			tagSlugs[s] = true
		}
	}

	menuSlugs := make(map[string]bool)
	for _, term := range doc.Terms {
		if term.Taxonomy == "nav_menu" && strings.TrimSpace(term.Slug) != "" {
			menuSlugs[term.Slug] = true
		}
	}

	mediaSeen := make(map[string]bool)
	addMediaURL := func(raw string) {
		u := strings.TrimSpace(raw)
		if u == "" {
			return
		}
		parsed, err := url.Parse(u)
		if err != nil {
			return
		}
		scheme := strings.ToLower(parsed.Scheme)
		if scheme != "http" && scheme != "https" {
			return
		}
		if !mediaSeen[u] {
			mediaSeen[u] = true
			preview.MediaURLs = append(preview.MediaURLs, u)
		}
	}

	for _, item := range doc.Items {
		if creator := strings.ToLower(strings.TrimSpace(item.Creator)); creator != "" {
			authorLogins[creator] = true
		}

		for _, c := range item.Categories {
			switch c.Domain {
			case "category":
				if s := strings.TrimSpace(c.Nicename); s != "" {
					catSlugs[s] = true
				}
			case "post_tag":
				if s := strings.TrimSpace(c.Nicename); s != "" {
					tagSlugs[s] = true
				}
			case "nav_menu":
				if s := strings.TrimSpace(c.Nicename); s != "" {
					menuSlugs[s] = true
				}
			}
		}

		switch item.PostType {
		case "post":
			if isDraftStatus(item.Status) {
				preview.Counts.Drafts++
			} else if item.Status != "trash" && item.Status != "auto-draft" {
				preview.Counts.Posts++
			}
			preview.Counts.Comments += len(item.Comments)
			for _, u := range ExtractImageURLs(item.ContentHTML) {
				addMediaURL(u)
			}
			sc := DetectUnsupportedShortcodes(item.ContentHTML, item.Title, item.PostName)
			preview.ShortcodesDetected = append(preview.ShortcodesDetected, sc...)

		case "page":
			if isDraftStatus(item.Status) {
				preview.Counts.Drafts++
			} else if item.Status != "trash" && item.Status != "auto-draft" {
				preview.Counts.Pages++
			}
			preview.Counts.Comments += len(item.Comments)
			for _, u := range ExtractImageURLs(item.ContentHTML) {
				addMediaURL(u)
			}
			sc := DetectUnsupportedShortcodes(item.ContentHTML, item.Title, item.PostName)
			preview.ShortcodesDetected = append(preview.ShortcodesDetected, sc...)

		case "attachment":
			if item.AttachmentURL != "" {
				addMediaURL(item.AttachmentURL)
			} else if item.GUID != "" {
				addMediaURL(item.GUID)
			}

		case "nav_menu_item":
			preview.Counts.MenuItems++
		}
	}

	preview.Counts.Authors = len(authorLogins)
	preview.Counts.Categories = len(catSlugs)
	preview.Counts.Tags = len(tagSlugs)
	preview.Counts.Menus = len(menuSlugs)
	preview.Counts.MediaURLs = len(preview.MediaURLs)

	if len(preview.ShortcodesDetected) > 0 {
		preview.Warnings = append(preview.Warnings,
			fmt.Sprintf("Detected %d unsupported shortcode(s); they will be logged in the Migration Report.", len(preview.ShortcodesDetected)))
	}

	return preview
}

// ExtractImageURLs returns all http(s) <img src="..."> URLs referenced in an HTML fragment.
func ExtractImageURLs(htmlStr string) []string {
	matches := imgSrcAttrRe.FindAllStringSubmatch(htmlStr, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	var urls []string
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		u := strings.TrimSpace(m[1])
		if u == "" || seen[u] {
			continue
		}
		if strings.HasPrefix(strings.ToLower(u), "http://") || strings.HasPrefix(strings.ToLower(u), "https://") {
			seen[u] = true
			urls = append(urls, u)
		}
	}
	return urls
}

func isDraftStatus(wpStatus string) bool {
	s := strings.ToLower(strings.TrimSpace(wpStatus))
	return s == "draft" || s == "pending" || s == "private"
}

func readElementText(dec *xml.Decoder) (string, error) {
	var b strings.Builder
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", fmt.Errorf("%w: %w", ErrMalformedXML, err)
		}
		switch t := tok.(type) {
		case xml.CharData:
			b.Write(t)
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		}
	}
	return b.String(), nil
}

func decodeAuthor(dec *xml.Decoder) (WXRAuthor, error) {
	var a WXRAuthor
	for {
		tok, err := dec.Token()
		if err != nil {
			return a, fmt.Errorf("%w: %w", ErrMalformedXML, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			val, err := readElementText(dec)
			if err != nil {
				return a, err
			}
			val = strings.TrimSpace(val)
			switch strings.ToLower(t.Name.Local) {
			case "author_id":
				a.ID = val
			case "author_login":
				a.Login = val
			case "author_email":
				a.Email = val
			case "author_display_name":
				a.DisplayName = val
			case "author_first_name":
				a.FirstName = val
			case "author_last_name":
				a.LastName = val
			}
		case xml.EndElement:
			return a, nil
		}
	}
}

func decodeCategory(dec *xml.Decoder) (WXRCategory, error) {
	var c WXRCategory
	for {
		tok, err := dec.Token()
		if err != nil {
			return c, fmt.Errorf("%w: %w", ErrMalformedXML, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			val, err := readElementText(dec)
			if err != nil {
				return c, err
			}
			val = strings.TrimSpace(val)
			switch strings.ToLower(t.Name.Local) {
			case "term_id":
				c.TermID = val
			case "category_nicename":
				c.Slug = val
			case "category_parent":
				c.ParentSlug = val
			case "cat_name":
				c.Name = val
			case "category_description":
				c.Description = val
			}
		case xml.EndElement:
			return c, nil
		}
	}
}

func decodeTag(dec *xml.Decoder) (WXRTag, error) {
	var tg WXRTag
	for {
		tok, err := dec.Token()
		if err != nil {
			return tg, fmt.Errorf("%w: %w", ErrMalformedXML, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			val, err := readElementText(dec)
			if err != nil {
				return tg, err
			}
			val = strings.TrimSpace(val)
			switch strings.ToLower(t.Name.Local) {
			case "term_id":
				tg.TermID = val
			case "tag_slug":
				tg.Slug = val
			case "tag_name":
				tg.Name = val
			case "tag_description":
				tg.Description = val
			}
		case xml.EndElement:
			return tg, nil
		}
	}
}

func decodeTerm(dec *xml.Decoder) (WXRTerm, error) {
	var tm WXRTerm
	for {
		tok, err := dec.Token()
		if err != nil {
			return tm, fmt.Errorf("%w: %w", ErrMalformedXML, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			val, err := readElementText(dec)
			if err != nil {
				return tm, err
			}
			val = strings.TrimSpace(val)
			switch strings.ToLower(t.Name.Local) {
			case "term_id":
				tm.TermID = val
			case "term_taxonomy":
				tm.Taxonomy = val
			case "term_slug":
				tm.Slug = val
			case "term_parent":
				tm.ParentSlug = val
			case "term_name":
				tm.Name = val
			case "term_description":
				tm.Description = val
			}
		case xml.EndElement:
			return tm, nil
		}
	}
}

func decodeItem(dec *xml.Decoder) (WXRItem, error) {
	item := WXRItem{
		PostMeta: make(map[string]string),
	}
	for {
		tok, err := dec.Token()
		if err != nil {
			return item, fmt.Errorf("%w: %w", ErrMalformedXML, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			local := strings.ToLower(t.Name.Local)
			space := strings.ToLower(t.Name.Space)

			switch local {
			case "postmeta":
				k, v, err := decodePostMeta(dec)
				if err != nil {
					return item, err
				}
				if k != "" {
					item.PostMeta[k] = v
				}
			case "comment":
				cm, err := decodeComment(dec)
				if err != nil {
					return item, err
				}
				item.Comments = append(item.Comments, cm)
			case "category":
				var domain, nicename string
				for _, attr := range t.Attr {
					switch strings.ToLower(attr.Name.Local) {
					case "domain":
						domain = strings.TrimSpace(attr.Value)
					case "nicename":
						nicename = strings.TrimSpace(attr.Value)
					}
				}
				name, err := readElementText(dec)
				if err != nil {
					return item, err
				}
				item.Categories = append(item.Categories, WXRItemCategory{
					Domain:   domain,
					Nicename: nicename,
					Name:     strings.TrimSpace(name),
				})
			case "encoded":
				val, err := readElementText(dec)
				if err != nil {
					return item, err
				}
				if strings.Contains(space, "excerpt") {
					item.ExcerptHTML = val
				} else {
					item.ContentHTML = val
				}
			default:
				val, err := readElementText(dec)
				if err != nil {
					return item, err
				}
				trimmed := strings.TrimSpace(val)
				switch local {
				case "title":
					item.Title = trimmed
				case "link":
					item.Link = trimmed
				case "pubdate":
					item.PubDate = trimmed
				case "creator":
					item.Creator = trimmed
				case "guid":
					item.GUID = trimmed
				case "description":
					item.Description = trimmed
				case "post_id":
					item.PostID = trimmed
				case "post_date":
					item.PostDate = trimmed
				case "post_date_gmt":
					item.PostDateGMT = trimmed
				case "post_name":
					item.PostName = trimmed
				case "status":
					item.Status = trimmed
				case "post_parent":
					item.PostParent = trimmed
				case "menu_order":
					if n, convErr := strconv.Atoi(trimmed); convErr == nil {
						item.MenuOrder = n
					}
				case "post_type":
					item.PostType = trimmed
				case "attachment_url":
					item.AttachmentURL = trimmed
				}
			}
		case xml.EndElement:
			return item, nil
		}
	}
}

func decodePostMeta(dec *xml.Decoder) (string, string, error) {
	var key, val string
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", "", fmt.Errorf("%w: %w", ErrMalformedXML, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			txt, err := readElementText(dec)
			if err != nil {
				return "", "", err
			}
			switch strings.ToLower(t.Name.Local) {
			case "meta_key":
				key = strings.TrimSpace(txt)
			case "meta_value":
				val = strings.TrimSpace(txt)
			}
		case xml.EndElement:
			return key, val, nil
		}
	}
}

func decodeComment(dec *xml.Decoder) (WXRComment, error) {
	var cm WXRComment
	for {
		tok, err := dec.Token()
		if err != nil {
			return cm, fmt.Errorf("%w: %w", ErrMalformedXML, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			txt, err := readElementText(dec)
			if err != nil {
				return cm, err
			}
			trimmed := strings.TrimSpace(txt)
			switch strings.ToLower(t.Name.Local) {
			case "comment_id":
				cm.ID = trimmed
			case "comment_author":
				cm.Author = trimmed
			case "comment_author_email":
				cm.AuthorEmail = trimmed
			case "comment_author_url":
				cm.AuthorURL = trimmed
			case "comment_date":
				cm.Date = trimmed
			case "comment_date_gmt":
				cm.DateGMT = trimmed
			case "comment_content":
				cm.Content = txt
			case "comment_approved":
				cm.Approved = trimmed
			case "comment_parent":
				cm.ParentID = trimmed
			case "comment_type":
				cm.Type = trimmed
			}
		case xml.EndElement:
			return cm, nil
		}
	}
}
