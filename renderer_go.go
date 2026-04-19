package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/jung-kurt/gofpdf"
	"golang.org/x/net/html"
)

type goRenderer struct{}

func (r *goRenderer) render(_ context.Context, cfg config, htmlContent, baseDir string) ([]byte, error) {
	w, h, err := resolveDimensions(cfg)
	if err != nil {
		return nil, err
	}

	// resolveDimensions already swaps w/h for landscape, always declare portrait
	// and supply the (possibly swapped) dimensions directly.
	pdf := gofpdf.NewCustom(&gofpdf.InitType{
		OrientationStr: "P",
		UnitStr:        "mm",
		Size:           gofpdf.SizeType{Wd: w * 25.4, Ht: h * 25.4},
	})
	pdf.SetMargins(cfg.marginLeft*25.4, cfg.marginTop*25.4, cfg.marginRight*25.4)
	pdf.SetAutoPageBreak(true, cfg.marginBottom*25.4)
	pdf.AddPage()

	doc, err := html.Parse(strings.NewReader(htmlContent))
	if err != nil {
		return nil, fmt.Errorf("HTML parse error: %w", err)
	}

	cssRules := extractCSSRules(doc, baseDir)

	ws := &walkState{
		pdf:         pdf,
		baseDir:     baseDir,
		lineHeight:  6.0,
		cssRules:    cssRules,
		cur:         computedStyle{fontSize: 11.0},
		atLineStart: true,
	}
	ws.applyStyle()
	ws.walk(doc)

	if pdf.Error() != nil {
		return nil, fmt.Errorf("PDF generation error: %w", pdf.Error())
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("PDF output error: %w", err)
	}
	return buf.Bytes(), nil
}

// ─── computed style ───────────────────────────────────────────────────────────

// computedStyle holds the resolved visual properties at any point in the tree.
// It is pushed/popped as a stack so changes unwind correctly on element exit.
type computedStyle struct {
	fontSize float64
	bold     bool
	italic   bool
	r, g, b  int // text colour (RGB 0-255)
}

// ─── CSS types ────────────────────────────────────────────────────────────────

// cssDecl is the parsed form of a CSS declaration block.
// Fields use a "set" sentinel so unspecified properties don't overwrite inherited values.
type cssDecl struct {
	fontSize  float64 // 0 = not set
	boldSet   bool
	bold      bool
	italicSet bool
	italic    bool
	colorSet  bool
	r, g, b   int
}

type cssRule struct {
	selector string
	decl     cssDecl
}

// ─── CSS extraction ───────────────────────────────────────────────────────────

// extractCSSRules walks the parsed HTML document, loads all <link rel="stylesheet">
// files from disk and collects all <style> blocks, then parses the combined text.
func extractCSSRules(doc *html.Node, baseDir string) []cssRule {
	var cssTexts []string

	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "link":
				if strings.EqualFold(htmlAttr(n, "rel"), "stylesheet") {
					href := htmlAttr(n, "href")
					if href != "" &&
						!strings.HasPrefix(href, "http://") &&
						!strings.HasPrefix(href, "https://") {
						cssPath := href
						if !filepath.IsAbs(href) && baseDir != "" {
							cssPath = filepath.Join(baseDir, href)
						}
						if data, err := os.ReadFile(cssPath); err == nil {
							cssTexts = append(cssTexts, string(data))
						}
					}
				}
			case "style":
				var sb strings.Builder
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if c.Type == html.TextNode {
						sb.WriteString(c.Data)
					}
				}
				if sb.Len() > 0 {
					cssTexts = append(cssTexts, sb.String())
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)

	var rules []cssRule
	for _, text := range cssTexts {
		rules = append(rules, parseCSS(text)...)
	}
	return rules
}

// ─── CSS parser ───────────────────────────────────────────────────────────────

var cssCommentRe = regexp.MustCompile(`(?s)/\*.*?\*/`)

// parseCSS converts a CSS text into a slice of rules.
// Handles: element, .class, #id, combined selectors, comma-separated selectors.
// Does NOT handle: pseudo-classes, descendant combinators, media queries, @rules.
func parseCSS(text string) []cssRule {
	text = cssCommentRe.ReplaceAllString(text, "")

	var rules []cssRule
	depth, start := 0, 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				block := text[start : i+1]
				if brace := strings.IndexByte(block, '{'); brace >= 0 {
					selectorText := strings.TrimSpace(block[:brace])
					declText := strings.TrimSpace(block[brace+1:])
					decl := parseCSSDecl(declText)
					for _, sel := range strings.Split(selectorText, ",") {
						if sel = strings.TrimSpace(sel); sel != "" {
							rules = append(rules, cssRule{selector: sel, decl: decl})
						}
					}
				}
				start = i + 1
			}
		}
	}
	return rules
}

// parseCSSDecl converts a CSS declaration block (the part inside { }) into a cssDecl.
func parseCSSDecl(text string) cssDecl {
	var d cssDecl
	for _, prop := range strings.Split(text, ";") {
		key, val, ok := strings.Cut(strings.TrimSpace(prop), ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(strings.ToLower(key))
		val = strings.TrimSpace(val)
		switch key {
		case "font-size":
			if fs := parseFontSize(val); fs > 0 {
				d.fontSize = fs
			}
		case "font-weight":
			d.boldSet = true
			switch val {
			case "bold", "bolder", "700", "800", "900":
				d.bold = true
			default:
				d.bold = false
			}
		case "font-style":
			d.italicSet = true
			d.italic = val == "italic" || val == "oblique"
		case "color":
			if cr, cg, cb, ok := parseCSSColor(val); ok {
				d.colorSet, d.r, d.g, d.b = true, cr, cg, cb
			}
		}
	}
	return d
}

func parseFontSize(val string) float64 {
	switch val {
	case "xx-small":
		return 7
	case "x-small":
		return 9
	case "small":
		return 10
	case "medium":
		return 12
	case "large":
		return 14
	case "x-large":
		return 18
	case "xx-large":
		return 24
	}
	for _, suffix := range []string{"px", "pt", "em", "rem"} {
		if strings.HasSuffix(val, suffix) {
			v, _ := strconv.ParseFloat(strings.TrimSuffix(val, suffix), 64)
			switch suffix {
			case "px":
				return v * 0.75 // 96 dpi: 1px = 0.75pt
			case "pt":
				return v
			case "em", "rem":
				return v * 12
			}
		}
	}
	return 0
}

var namedColors = map[string][3]int{
	"black": {0, 0, 0}, "white": {255, 255, 255}, "red": {255, 0, 0},
	"green": {0, 128, 0}, "blue": {0, 0, 255}, "yellow": {255, 255, 0},
	"orange": {255, 165, 0}, "purple": {128, 0, 128}, "pink": {255, 192, 203},
	"gray": {128, 128, 128}, "grey": {128, 128, 128}, "navy": {0, 0, 128},
	"teal": {0, 128, 128}, "lime": {0, 255, 0}, "aqua": {0, 255, 255},
	"cyan": {0, 255, 255}, "magenta": {255, 0, 255}, "fuchsia": {255, 0, 255},
	"silver": {192, 192, 192}, "maroon": {128, 0, 0}, "olive": {128, 128, 0},
	"transparent": {255, 255, 255},
}

func parseCSSColor(s string) (r, g, b int, ok bool) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "#") {
		hex := s[1:]
		switch len(hex) {
		case 3:
			r1, e1 := strconv.ParseInt(string([]byte{hex[0], hex[0]}), 16, 32)
			g1, e2 := strconv.ParseInt(string([]byte{hex[1], hex[1]}), 16, 32)
			b1, e3 := strconv.ParseInt(string([]byte{hex[2], hex[2]}), 16, 32)
			if e1 == nil && e2 == nil && e3 == nil {
				return int(r1), int(g1), int(b1), true
			}
		case 6:
			r1, e1 := strconv.ParseInt(hex[0:2], 16, 32)
			g1, e2 := strconv.ParseInt(hex[2:4], 16, 32)
			b1, e3 := strconv.ParseInt(hex[4:6], 16, 32)
			if e1 == nil && e2 == nil && e3 == nil {
				return int(r1), int(g1), int(b1), true
			}
		}
		return 0, 0, 0, false
	}
	if strings.HasPrefix(s, "rgb(") {
		inner := strings.TrimSuffix(strings.TrimPrefix(s, "rgb("), ")")
		parts := strings.Split(inner, ",")
		if len(parts) == 3 {
			rv, e1 := strconv.Atoi(strings.TrimSpace(parts[0]))
			gv, e2 := strconv.Atoi(strings.TrimSpace(parts[1]))
			bv, e3 := strconv.Atoi(strings.TrimSpace(parts[2]))
			if e1 == nil && e2 == nil && e3 == nil {
				return rv, gv, bv, true
			}
		}
		return 0, 0, 0, false
	}
	if c, found := namedColors[strings.ToLower(s)]; found {
		return c[0], c[1], c[2], true
	}
	return 0, 0, 0, false
}

// ─── CSS selector matching ────────────────────────────────────────────────────

// nodeMatchesSelector returns true if node n matches the given simple CSS selector.
// Supported: *, tagname, .class, #id, tagname.class, tagname#id.
func nodeMatchesSelector(n *html.Node, sel string) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if sel == "*" {
		return true
	}
	var selTag, selClass, selID string
	s := sel
	if idx := strings.IndexByte(s, '#'); idx >= 0 {
		selID = s[idx+1:]
		if dot := strings.IndexByte(selID, '.'); dot >= 0 {
			selID = selID[:dot]
		}
		s = s[:idx]
	}
	if idx := strings.IndexByte(s, '.'); idx >= 0 {
		selClass = s[idx+1:]
		s = s[:idx]
	}
	selTag = strings.ToLower(s)

	if selTag != "" && selTag != n.Data {
		return false
	}
	if selClass != "" {
		found := false
		for _, c := range strings.Fields(htmlAttr(n, "class")) {
			if c == selClass {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if selID != "" && htmlAttr(n, "id") != selID {
		return false
	}
	return true
}

// mergeDecl applies a cssDecl onto a computedStyle, only overwriting fields that
// were explicitly set in the declaration.
func mergeDecl(s computedStyle, d cssDecl) computedStyle {
	if d.fontSize > 0 {
		s.fontSize = d.fontSize
	}
	if d.boldSet {
		s.bold = d.bold
	}
	if d.italicSet {
		s.italic = d.italic
	}
	if d.colorSet {
		s.r, s.g, s.b = d.r, d.g, d.b
	}
	return s
}

// applyMatchingRules applies all CSS rules that match n into the given style.
func applyMatchingRules(s computedStyle, n *html.Node, rules []cssRule) computedStyle {
	for _, rule := range rules {
		if nodeMatchesSelector(n, rule.selector) {
			s = mergeDecl(s, rule.decl)
		}
	}
	return s
}

// applyInlineStyle parses the node's style="" attribute and merges it (highest priority).
func applyInlineStyle(s computedStyle, n *html.Node) computedStyle {
	if attr := htmlAttr(n, "style"); attr != "" {
		s = mergeDecl(s, parseCSSDecl(attr))
	}
	return s
}

// ─── walk state ───────────────────────────────────────────────────────────────

type walkState struct {
	pdf         *gofpdf.Fpdf
	baseDir     string
	lineHeight  float64
	cssRules    []cssRule
	styleStack  []computedStyle
	cur         computedStyle
	inHead      bool
	inPre       bool
	listDepth   int
	ordered     []bool
	liCount     []int
	atLineStart bool
	imgCounter  int // ensures unique in-memory image names
}

// applyStyle pushes the current computedStyle into the PDF engine.
func (s *walkState) applyStyle() {
	style := ""
	if s.cur.bold {
		style += "B"
	}
	if s.cur.italic {
		style += "I"
	}
	s.pdf.SetFont("Helvetica", style, s.cur.fontSize)
	s.pdf.SetTextColor(s.cur.r, s.cur.g, s.cur.b)
}

func (s *walkState) pushStyle() {
	s.styleStack = append(s.styleStack, s.cur)
}

func (s *walkState) popStyle() {
	if len(s.styleStack) == 0 {
		return
	}
	s.cur = s.styleStack[len(s.styleStack)-1]
	s.styleStack = s.styleStack[:len(s.styleStack)-1]
	s.applyStyle()
}

func (s *walkState) walk(n *html.Node) {
	switch n.Type {
	case html.DocumentNode:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			s.walk(c)
		}
	case html.ElementNode:
		skipChildren := s.enter(n)
		if !skipChildren {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				s.walk(c)
			}
		}
		s.exit(n)
	case html.TextNode:
		if s.inHead {
			return
		}
		text := n.Data
		if !s.inPre {
			text = strings.Join(strings.Fields(text), " ")
			if s.atLineStart {
				text = strings.TrimLeft(text, " ")
			}
		}
		if text == "" {
			return
		}
		s.pdf.Write(s.lineHeight, text)
		s.atLineStart = false
	}
}

// enter handles the opening of an HTML element.
// Returns true when children should be skipped entirely.
func (s *walkState) enter(n *html.Node) (skipChildren bool) {
	// Elements whose subtrees we never render.
	switch n.Data {
	case "head", "script", "style":
		s.inHead = true
		return true
	}

	// Snapshot parent style, then apply CSS rules + inline styles.
	s.pushStyle()
	s.cur = applyMatchingRules(s.cur, n, s.cssRules)
	s.cur = applyInlineStyle(s.cur, n)

	// parentFontSize is used to detect whether CSS already overrode the heading size.
	parentFontSize := s.styleStack[len(s.styleStack)-1].fontSize

	switch n.Data {
	// ── headings ──────────────────────────────────────────────────────────────
	case "h1":
		s.startBlock()
		if s.cur.fontSize == parentFontSize {
			s.cur.fontSize = 22
		}
		s.cur.bold = true
	case "h2":
		s.startBlock()
		if s.cur.fontSize == parentFontSize {
			s.cur.fontSize = 18
		}
		s.cur.bold = true
	case "h3":
		s.startBlock()
		if s.cur.fontSize == parentFontSize {
			s.cur.fontSize = 15
		}
		s.cur.bold = true
	case "h4":
		s.startBlock()
		if s.cur.fontSize == parentFontSize {
			s.cur.fontSize = 13
		}
		s.cur.bold = true
	case "h5":
		s.startBlock()
		if s.cur.fontSize == parentFontSize {
			s.cur.fontSize = 11
		}
		s.cur.bold = true
	case "h6":
		s.startBlock()
		if s.cur.fontSize == parentFontSize {
			s.cur.fontSize = 10
		}
		s.cur.bold, s.cur.italic = true, true

	// ── block containers ──────────────────────────────────────────────────────
	case "p", "div", "section", "article", "header", "footer",
		"nav", "main", "aside", "blockquote", "figure", "figcaption":
		s.startBlock()

	// ── inline formatting ─────────────────────────────────────────────────────
	case "b", "strong":
		s.cur.bold = true
	case "i", "em":
		s.cur.italic = true

	// ── line breaks ───────────────────────────────────────────────────────────
	case "br":
		s.pdf.Ln(s.lineHeight)
		s.atLineStart = true

	// ── horizontal rule ───────────────────────────────────────────────────────
	case "hr":
		s.startBlock()
		marginL, _, marginR, _ := s.pdf.GetMargins()
		pageW, _ := s.pdf.GetPageSize()
		y := s.pdf.GetY()
		s.pdf.Line(marginL, y, pageW-marginR, y)
		s.pdf.Ln(s.lineHeight * 0.5)
		s.atLineStart = true

	// ── monospace ─────────────────────────────────────────────────────────────
	case "pre":
		s.startBlock()
		s.inPre = true
		s.pdf.SetFont("Courier", "", s.cur.fontSize)
		return false
	case "code":
		s.pdf.SetFont("Courier", "", s.cur.fontSize)
		return false

	// ── lists ─────────────────────────────────────────────────────────────────
	case "ul":
		s.startBlock()
		s.listDepth++
		s.ordered = append(s.ordered, false)
		s.liCount = append(s.liCount, 0)
	case "ol":
		s.startBlock()
		s.listDepth++
		s.ordered = append(s.ordered, true)
		s.liCount = append(s.liCount, 0)
	case "li":
		s.pdf.Ln(s.lineHeight * 0.3)
		marginL, _, _, _ := s.pdf.GetMargins()
		s.pdf.SetX(marginL + float64(s.listDepth)*7.0)
		s.applyStyle()
		if len(s.ordered) > 0 && s.ordered[len(s.ordered)-1] {
			s.liCount[len(s.liCount)-1]++
			s.pdf.Write(s.lineHeight, fmt.Sprintf("%d. ", s.liCount[len(s.liCount)-1]))
		} else {
			s.pdf.Write(s.lineHeight, "\u2022 ")
		}
		s.atLineStart = false
		return false

	// ── images ────────────────────────────────────────────────────────────────
	case "img":
		s.renderImage(n)
		return true

	// ── table ─────────────────────────────────────────────────────────────────
	case "table":
		s.startBlock()
	case "tr":
		s.pdf.Ln(s.lineHeight)
		s.atLineStart = true
	case "th":
		s.cur.bold = true
		s.applyStyle()
		s.pdf.Write(s.lineHeight, " | ")
		s.atLineStart = false
		return false
	case "td":
		s.applyStyle()
		s.pdf.Write(s.lineHeight, " | ")
		s.atLineStart = false
		return false
	}

	s.applyStyle()
	return false
}

// exit handles the closing of an HTML element.
func (s *walkState) exit(n *html.Node) {
	switch n.Data {
	case "head", "script", "style":
		s.inHead = false
		return // no style frame was pushed for these
	}

	switch n.Data {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		s.endBlock()
	case "p", "div", "section", "article", "header", "footer",
		"nav", "main", "aside", "blockquote", "figure", "figcaption":
		if !s.atLineStart {
			s.pdf.Ln(s.lineHeight)
		}
		s.pdf.Ln(s.lineHeight * 0.5)
		s.atLineStart = true
	case "pre":
		s.inPre = false
		s.endBlock()
	case "ul", "ol":
		s.listDepth--
		if len(s.ordered) > 0 {
			s.ordered = s.ordered[:len(s.ordered)-1]
			s.liCount = s.liCount[:len(s.liCount)-1]
		}
		s.pdf.Ln(s.lineHeight * 0.5)
		s.atLineStart = true
	case "li":
		if !s.atLineStart {
			s.pdf.Ln(s.lineHeight * 0.3)
		}
		s.atLineStart = true
	case "tr":
		s.pdf.Write(s.lineHeight, " |")
		s.pdf.Ln(s.lineHeight)
		s.atLineStart = true
	}

	s.popStyle() // restores parent computedStyle and updates PDF engine
}

func (s *walkState) startBlock() {
	if !s.atLineStart {
		s.pdf.Ln(s.lineHeight)
		s.atLineStart = true
	}
}

func (s *walkState) endBlock() {
	if !s.atLineStart {
		s.pdf.Ln(s.lineHeight)
	}
	s.atLineStart = true
}

// ─── image rendering ──────────────────────────────────────────────────────────

// renderImage loads an image entirely into memory (from a local file or a
// base64 data URI), registers it with gofpdf, and places it in the PDF.
// Remote http/https URLs are skipped.
func (s *walkState) renderImage(n *html.Node) {
	src := htmlAttr(n, "src")
	if src == "" {
		return
	}

	var imgData []byte
	var imgType string

	switch {
	case strings.HasPrefix(src, "data:"):
		// data:image/<type>;base64,<payload>
		semi := strings.IndexByte(src, ';')
		if semi < 0 {
			return
		}
		mime := src[5:semi] // e.g. "image/png"
		rest := src[semi+1:]
		if !strings.HasPrefix(rest, "base64,") {
			return
		}
		decoded, err := base64.StdEncoding.DecodeString(rest[7:])
		if err != nil {
			return
		}
		imgData = decoded
		imgType = normaliseImageType(strings.TrimPrefix(mime, "image/"))

	case strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://"):
		return // skip remote URLs

	default:
		imgPath := src
		if !filepath.IsAbs(src) && s.baseDir != "" {
			imgPath = filepath.Join(s.baseDir, src)
		}
		data, err := os.ReadFile(imgPath)
		if err != nil {
			return
		}
		imgData = data
		imgType = normaliseImageType(strings.TrimPrefix(filepath.Ext(imgPath), "."))
	}

	if len(imgData) == 0 {
		return
	}

	imgCfg, _, err := image.DecodeConfig(bytes.NewReader(imgData))
	if err != nil {
		return
	}

	// Scale from pixels (96 DPI assumed) to mm, clamped to the printable width.
	imgW := float64(imgCfg.Width) / 96.0 * 25.4
	imgH := float64(imgCfg.Height) / 96.0 * 25.4
	pageW, _ := s.pdf.GetPageSize()
	marginL, _, marginR, _ := s.pdf.GetMargins()
	if maxW := pageW - marginL - marginR; imgW > maxW {
		imgH *= maxW / imgW
		imgW = maxW
	}

	s.imgCounter++
	imgName := fmt.Sprintf("__img_%d__", s.imgCounter)
	s.pdf.RegisterImageOptionsReader(imgName,
		gofpdf.ImageOptions{ImageType: imgType},
		bytes.NewReader(imgData))

	s.startBlock()
	s.pdf.ImageOptions(imgName,
		s.pdf.GetX(), s.pdf.GetY(),
		imgW, imgH,
		true, // flow — advance Y after image
		gofpdf.ImageOptions{ImageType: imgType},
		0, "")
	s.atLineStart = true
}

// normaliseImageType converts common file-extension / MIME sub-type strings
// to the uppercase form that gofpdf expects ("JPEG", "PNG", "GIF").
func normaliseImageType(raw string) string {
	switch strings.ToUpper(raw) {
	case "JPG", "JPEG":
		return "JPEG"
	case "PNG":
		return "PNG"
	case "GIF":
		return "GIF"
	default:
		return strings.ToUpper(raw)
	}
}

// ─── helpers ─────────────────────────────────────────────────────────────────

// htmlAttr returns the value of the named attribute, or "" if absent.
func htmlAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
