package media

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
)

var (
	// ErrFileTooLarge is returned when an upload exceeds the configured max byte cap.
	ErrFileTooLarge = errors.New("uploaded file exceeds maximum size limit")
	// ErrUnsupportedMediaType is returned when magic-byte sniffing rejects the file type.
	ErrUnsupportedMediaType = errors.New("unsupported or spoofed media type")
	// ErrUnsafeSVG is returned when an SVG cannot be safely parsed/sanitized.
	ErrUnsafeSVG = errors.New("invalid or unsafe SVG document")
)

// allowedExtByMIME maps allowlisted sniffed MIME types to safe canonical extensions.
var allowedExtByMIME = map[string]string{
	"image/jpeg":      ".jpg",
	"image/png":       ".png",
	"image/gif":       ".gif",
	"image/webp":      ".webp",
	"image/svg+xml":   ".svg",
	"application/pdf": ".pdf",
}

// DetectMIME inspects magic bytes (never file extensions or client headers) and returns
// an allowlisted canonical MIME type, or ErrUnsupportedMediaType if disallowed/spoofed.
func DetectMIME(data []byte) (string, error) {
	if len(data) == 0 {
		return "", ErrUnsupportedMediaType
	}

	// Explicit magic-byte checks for supported binary formats.
	if len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF {
		return "image/jpeg", nil
	}
	if len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}) {
		return "image/png", nil
	}
	if len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))) {
		return "image/gif", nil
	}
	if len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return "image/webp", nil
	}
	if len(data) >= 5 && bytes.Equal(data[:5], []byte("%PDF-")) {
		return "application/pdf", nil
	}

	// Reject obvious scripts/HTML/PHP before considering SVG.
	trimmed := bytes.TrimSpace(data)
	lowerHead := strings.ToLower(string(trimmed[:min(len(trimmed), 512)]))
	if strings.Contains(lowerHead, "<?php") ||
		strings.Contains(lowerHead, "<html") ||
		strings.Contains(lowerHead, "<!doctype html") {
		return "", ErrUnsupportedMediaType
	}

	// Detect SVG strictly by verifying XML structure starts with an <svg> root element.
	if looksLikeSVG(trimmed) {
		return "image/svg+xml", nil
	}

	// Secondary stdlib sniff check: never accept anything outside the allowlist.
	sniffed := http.DetectContentType(data[:min(len(data), 512)])
	if semi := strings.Index(sniffed, ";"); semi > 0 {
		sniffed = strings.TrimSpace(sniffed[:semi])
	}
	if _, ok := allowedExtByMIME[sniffed]; ok {
		return sniffed, nil
	}
	return "", ErrUnsupportedMediaType
}

func looksLikeSVG(trimmed []byte) bool {
	if len(trimmed) < 4 || trimmed[0] != '<' {
		return false
	}
	dec := xml.NewDecoder(bytes.NewReader(trimmed))
	for {
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			return strings.EqualFold(t.Name.Local, "svg")
		case xml.ProcInst, xml.Comment, xml.CharData, xml.Directive:
			continue
		default:
			return false
		}
	}
}

var forbiddenSVGElements = map[string]bool{
	"script":           true,
	"foreignobject":    true,
	"iframe":           true,
	"object":           true,
	"embed":            true,
	"applet":           true,
	"meta":             true,
	"link":             true,
	"base":             true,
	"form":             true,
	"input":            true,
	"textarea":         true,
	"button":           true,
	"audio":            true,
	"video":            true,
	"handler":          true,
	"animate":          true,
	"animatemotion":    true,
	"animatetransform": true,
	"set":              true,
}

// SanitizeSVG parses raw SVG XML and strips scripts, event handlers, foreignObject,
// dangerous URI schemes, and DOCTYPE/entity directives.
func SanitizeSVG(raw []byte) ([]byte, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = true

	var out bytes.Buffer
	enc := xml.NewEncoder(&out)

	sawRootSVG := false
	skipDepth := 0

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, ErrUnsafeSVG
		}

		switch t := tok.(type) {
		case xml.Directive:
			// Strip DOCTYPE / ENTITY directives to prevent XXE/entity expansion.
			continue
		case xml.ProcInst:
			// Strip processing instructions (including xml-stylesheet, php, etc.).
			continue
		case xml.Comment:
			continue
		case xml.StartElement:
			local := strings.ToLower(t.Name.Local)
			if skipDepth > 0 || forbiddenSVGElements[local] {
				skipDepth++
				continue
			}
			if !sawRootSVG {
				if local != "svg" {
					return nil, ErrUnsafeSVG
				}
				sawRootSVG = true
			}
			cleanElem := xml.StartElement{
				Name: t.Name,
				Attr: sanitizeSVGAttrs(t.Attr),
			}
			if err := enc.EncodeToken(cleanElem); err != nil {
				return nil, ErrUnsafeSVG
			}
		case xml.EndElement:
			if skipDepth > 0 {
				skipDepth--
				continue
			}
			if err := enc.EncodeToken(t); err != nil {
				return nil, ErrUnsafeSVG
			}
		case xml.CharData:
			if skipDepth > 0 {
				continue
			}
			if err := enc.EncodeToken(t.Copy()); err != nil {
				return nil, ErrUnsafeSVG
			}
		}
	}

	if !sawRootSVG {
		return nil, ErrUnsafeSVG
	}
	if err := enc.Flush(); err != nil {
		return nil, ErrUnsafeSVG
	}
	return out.Bytes(), nil
}

func sanitizeSVGAttrs(attrs []xml.Attr) []xml.Attr {
	clean := make([]xml.Attr, 0, len(attrs))
	for _, a := range attrs {
		name := strings.ToLower(strings.TrimSpace(a.Name.Local))
		if name == "" || strings.HasPrefix(name, "on") {
			continue
		}
		val := strings.TrimSpace(a.Value)
		lowerVal := strings.ToLower(val)

		// Block dangerous schemes in href / xlink:href / src / action.
		if name == "href" || name == "src" || name == "action" || name == "from" || name == "to" || name == "values" {
			if strings.HasPrefix(lowerVal, "javascript:") ||
				strings.HasPrefix(lowerVal, "vbscript:") ||
				strings.HasPrefix(lowerVal, "data:") ||
				strings.HasPrefix(lowerVal, "http://") ||
				strings.HasPrefix(lowerVal, "https://") ||
				strings.HasPrefix(lowerVal, "//") {
				continue
			}
		}

		// Block javascript/expression/url in inline styles.
		if name == "style" {
			if strings.Contains(lowerVal, "javascript:") ||
				strings.Contains(lowerVal, "expression(") ||
				strings.Contains(lowerVal, "url(") ||
				strings.Contains(lowerVal, "@import") {
				continue
			}
		}

		clean = append(clean, a)
	}
	return clean
}

// SanitizeDisplayFilename strips directory components and control characters for safe DB display.
func SanitizeDisplayFilename(name string) string {
	base := filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	var b strings.Builder
	for _, r := range base {
		if r >= 32 && r != 127 && r != '/' && r != '\\' {
			b.WriteRune(r)
		}
	}
	res := strings.TrimSpace(b.String())
	if res == "" || res == "." || res == ".." {
		return "upload"
	}
	if len(res) > 180 {
		res = res[:180]
	}
	return res
}
