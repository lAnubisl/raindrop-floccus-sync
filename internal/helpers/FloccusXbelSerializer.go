package helpers

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"raindrop-floccus-sync/internal/models"
)

type FloccusXbelSerializer struct{}

const xbelDeclaration = `<?xml version="1.0" encoding="UTF-8"?>`
const xbelDoctype = `<!DOCTYPE xbel PUBLIC "+//IDN python.org//DTD XML Bookmark Exchange Language 1.0//EN//XML" "http://pyxml.sourceforge.net/topics/dtds/xbel.dtd">`

var highestPattern = regexp.MustCompile(`^\s*-\s*highestId\s*:\s*([0-9]+)\s*:\s*for Floccus bookmark sync browser extension\s*$`)
var declarationPattern = regexp.MustCompile(`^version\s*=\s*["']1\.0["']\s+encoding\s*=\s*["'](?i:UTF-8)["']\s*$`)
var doctypePattern = regexp.MustCompile(`^DOCTYPE\s+xbel\s+PUBLIC\s+["']\+//IDN python.org//DTD XML Bookmark Exchange Language 1.0//EN//XML["']\s+["']http://pyxml.sourceforge.net/topics/dtds/xbel.dtd["']\s*$`)

func (FloccusXbelSerializer) Parse(content string) (models.XbelDocument, error) {
	doc := models.XbelDocument{Items: []models.XbelItem{}}
	invalid := func() (models.XbelDocument, error) {
		return doc, models.Fatal("The XBEL document is invalid or unsupported.")
	}
	if len(content) == 0 || len(content) > 16*1024*1024 || strings.Contains(content, "<![CDATA[") {
		return invalid()
	}
	d := xml.NewDecoder(strings.NewReader(content))
	parsed, err := parseXbelDocument(d)
	if err != nil {
		return invalid()
	}
	return parsed, nil
}
func parseXbelDocument(d *xml.Decoder) (models.XbelDocument, error) {
	doc := models.XbelDocument{Items: []models.XbelItem{}}
	seenDecl, seenType, seenRoot, closed, seenComment := false, false, false, false, false
	ids := map[int64]bool{}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return doc, err
		}
		rootClosed, err := handleXbelTopLevelToken(d, tok, &doc, ids, &seenDecl, &seenType, &seenRoot, &seenComment)
		if err != nil {
			return doc, err
		}
		closed = closed || rootClosed
	}
	if !closed || !seenComment {
		return doc, models.Fatal("unfinished document")
	}
	for id := range ids {
		if id > doc.HighestID {
			return doc, models.Fatal("ID above highest ID")
		}
	}
	return doc, nil
}
func handleXbelTopLevelToken(d *xml.Decoder, tok xml.Token, doc *models.XbelDocument, ids map[int64]bool, seenDecl, seenType, seenRoot, seenComment *bool) (bool, error) {
	switch t := tok.(type) {
	case xml.ProcInst:
		return false, handleXbelDeclaration(t, seenDecl, seenRoot, seenType)
	case xml.Directive:
		if err := handleXbelDoctype(t, *seenDecl, *seenRoot, seenType); err != nil {
			return false, err
		}
		return false, nil
	case xml.CharData:
		if strings.TrimSpace(string(t)) != "" {
			return false, models.Fatal("unexpected text")
		}
	case xml.StartElement:
		return handleXbelRoot(d, t, doc, ids, seenDecl, seenType, seenRoot, seenComment)
	}
	return false, models.Fatal("unsupported token")
}
func handleXbelDeclaration(inst xml.ProcInst, seenDecl, seenRoot, seenType *bool) error {
	if *seenDecl || *seenRoot || *seenType || inst.Target != "xml" || !declarationPattern.Match(inst.Inst) {
		return models.Fatal("invalid declaration")
	}
	*seenDecl = true
	return nil
}
func handleXbelDoctype(directive xml.Directive, seenDecl, seenRoot bool, seenType *bool) error {
	if !seenDecl || *seenType || seenRoot || !doctypePattern.Match(directive) {
		return models.Fatal("invalid doctype")
	}
	*seenType = true
	return nil
}
func handleXbelRoot(d *xml.Decoder, start xml.StartElement, doc *models.XbelDocument, ids map[int64]bool, seenDecl, seenType, seenRoot, seenComment *bool) (bool, error) {
	if !*seenDecl || !*seenType || *seenRoot || start.Name.Space != "" || start.Name.Local != "xbel" {
		return false, models.Fatal("invalid root")
	}
	*seenRoot = true
	attrs, err := xbelAttributes(start, "version")
	if err != nil || attrs["version"] != "1.0" {
		return false, models.Fatal("invalid root attributes")
	}
	closed, commentSeen, err := readXbelRoot(d, doc, ids, *seenComment)
	*seenComment = commentSeen
	return closed, err
}
func readXbelRoot(d *xml.Decoder, doc *models.XbelDocument, ids map[int64]bool, seenComment bool) (bool, bool, error) {
	closed := false
	for !closed {
		child, err := d.Token()
		if err != nil {
			return false, seenComment, err
		}
		switch c := child.(type) {
		case xml.Comment:
			seenComment, err = readHighestIDComment(c, doc, seenComment)
			if err != nil {
				return false, seenComment, err
			}
		case xml.CharData:
			if strings.TrimSpace(string(c)) != "" {
				return false, seenComment, models.Fatal("unexpected root text")
			}
		case xml.StartElement:
			item, err := readXbelItem(d, c, ids, 0)
			if err != nil {
				return false, seenComment, err
			}
			doc.Items = append(doc.Items, item)
		case xml.EndElement:
			closed = true
		default:
			return false, seenComment, models.Fatal("unsupported root token")
		}
	}
	return closed, seenComment, nil
}
func readHighestIDComment(comment xml.Comment, doc *models.XbelDocument, seen bool) (bool, error) {
	match := highestPattern.FindStringSubmatch(string(comment))
	if seen || len(match) != 2 {
		return seen, models.Fatal("invalid highest ID comment")
	}
	id, err := strconv.ParseInt(match[1], 10, 64)
	if err != nil || id > MaximumFloccusID {
		return seen, models.Fatal("invalid highest ID")
	}
	doc.HighestID = id
	return true, nil
}

func xbelAttributes(start xml.StartElement, names ...string) (map[string]string, error) {
	attrs := map[string]string{}
	for _, a := range start.Attr {
		if a.Name.Space != "" {
			return nil, fmt.Errorf("namespaced attribute")
		}
		if _, ok := attrs[a.Name.Local]; ok {
			return nil, fmt.Errorf("duplicate attribute")
		}
		attrs[a.Name.Local] = a.Value
	}
	if len(attrs) != len(names) {
		return nil, fmt.Errorf("unsupported attribute")
	}
	for _, name := range names {
		if _, ok := attrs[name]; !ok {
			return nil, fmt.Errorf("missing attribute")
		}
	}
	return attrs, nil
}
func readXbelItem(d *xml.Decoder, start xml.StartElement, ids map[int64]bool, depth int) (models.XbelItem, error) {
	item := models.XbelItem{Children: []models.XbelItem{}}
	bad := fmt.Errorf("invalid XBEL item")
	if start.Name.Space != "" {
		return item, bad
	}
	names := []string{"id"}
	if err := configureXbelItemKind(start.Name.Local, depth, &item, &names); err != nil {
		return item, err
	}
	attrs, err := xbelAttributes(start, names...)
	if err != nil {
		return item, err
	}
	if err := readXbelItemIdentity(attrs, ids, &item); err != nil {
		return item, err
	}
	return readXbelItemContents(d, ids, depth, item)
}
func configureXbelItemKind(name string, depth int, item *models.XbelItem, names *[]string) error {
	switch name {
	case "folder":
		item.IsFolder = true
		if depth >= 128 {
			return fmt.Errorf("invalid XBEL item")
		}
	case "bookmark":
		*names = append(*names, "href")
	default:
		return fmt.Errorf("invalid XBEL item")
	}
	return nil
}
func readXbelItemIdentity(attrs map[string]string, ids map[int64]bool, item *models.XbelItem) error {
	bad := fmt.Errorf("invalid XBEL item")
	if !regexp.MustCompile(`^[0-9]+$`).MatchString(attrs["id"]) {
		return bad
	}
	id, err := strconv.ParseInt(attrs["id"], 10, 64)
	if err != nil || id <= 0 || id > MaximumFloccusID || ids[id] {
		return bad
	}
	item.ID = id
	ids[id] = true
	if item.IsFolder {
		return nil
	}
	item.URL = attrs["href"]
	if strings.TrimSpace(item.URL) == "" {
		return bad
	}
	return nil
}
func readXbelItemContents(d *xml.Decoder, ids map[int64]bool, depth int, item models.XbelItem) (models.XbelItem, error) {
	bad := fmt.Errorf("invalid XBEL item")
	hasTitle := false
	for {
		tok, err := d.Token()
		if err != nil {
			return item, err
		}
		switch t := tok.(type) {
		case xml.CharData:
			if strings.TrimSpace(string(t)) != "" {
				return item, bad
			}
		case xml.StartElement:
			if !hasTitle {
				title, err := readXbelItemTitle(d, t)
				if err != nil {
					return item, err
				}
				item.Title = title
				hasTitle = true
			} else {
				child, err := readXbelItemChild(d, t, ids, depth, item.IsFolder)
				if err != nil {
					return item, err
				}
				item.Children = append(item.Children, child)
			}
		case xml.EndElement:
			if !hasTitle {
				return item, bad
			}
			return item, nil
		default:
			return item, bad
		}
	}
}
func readXbelItemTitle(d *xml.Decoder, start xml.StartElement) (string, error) {
	if start.Name.Space != "" || start.Name.Local != "title" || len(start.Attr) != 0 {
		return "", fmt.Errorf("invalid XBEL item")
	}
	var title strings.Builder
	for {
		tok, err := d.Token()
		if err != nil {
			return "", err
		}
		if _, ok := tok.(xml.EndElement); ok {
			return title.String(), nil
		}
		text, ok := tok.(xml.CharData)
		if !ok {
			return "", fmt.Errorf("invalid XBEL item")
		}
		title.Write(text)
	}
}
func readXbelItemChild(d *xml.Decoder, start xml.StartElement, ids map[int64]bool, depth int, isFolder bool) (models.XbelItem, error) {
	item := models.XbelItem{}
	if !isFolder {
		return item, fmt.Errorf("invalid XBEL item")
	}
	if start.Name.Space != "" || start.Name.Local != "folder" {
		return item, fmt.Errorf("invalid XBEL item")
	}
	return readXbelItem(d, start, ids, depth+1)
}
func (s FloccusXbelSerializer) Serialize(doc models.XbelDocument) (string, error) {
	if err := validateXbelDocument(doc); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(xbelDeclaration + "\n" + xbelDoctype + "\n<xbel version=\"1.0\">\n")
	fmt.Fprintf(&b, "<!--- highestId :%d: for Floccus bookmark sync browser extension -->\n", doc.HighestID)
	var write func(models.XbelItem, int)
	write = func(item models.XbelItem, depth int) {
		indent := strings.Repeat("  ", depth)
		b.WriteString(indent)
		if item.IsFolder {
			fmt.Fprintf(&b, "<folder id=\"%d\">\n", item.ID)
		} else {
			fmt.Fprintf(&b, "<bookmark href=\"%s\" id=\"%d\">\n", escapeXML(item.URL), item.ID)
		}
		b.WriteString(indent + "  <title>" + escapeXML(item.Title) + "</title>\n")
		for _, child := range item.Children {
			write(child, depth+1)
		}
		if item.IsFolder {
			b.WriteString(indent + "</folder>\n")
		} else {
			b.WriteString(indent + "</bookmark>\n")
		}
	}
	for _, item := range doc.Items {
		write(item, 0)
	}
	b.WriteString("</xbel>")
	result := b.String()
	if _, err := s.Parse(result); err != nil {
		return "", err
	}
	return result, nil
}
func validateXbelDocument(doc models.XbelDocument) error {
	bad := models.Fatal("The XBEL model contains invalid IDs, text or folder structure.")
	if doc.Items == nil || doc.HighestID < 0 || doc.HighestID > MaximumFloccusID {
		return bad
	}
	ids := map[int64]bool{}
	return validateXbelItems(doc.Items, 0, doc.HighestID, ids, bad)
}
func validateXbelItems(items []models.XbelItem, depth int, highestID int64, ids map[int64]bool, bad error) error {
	for _, item := range items {
		if err := validateXbelItem(item, depth, highestID, ids, bad); err != nil {
			return err
		}
	}
	return nil
}
func validateXbelItem(item models.XbelItem, depth int, highestID int64, ids map[int64]bool, bad error) error {
	if item.ID <= 0 || item.ID > highestID || ids[item.ID] || !validXMLString(item.Title) {
		return bad
	}
	ids[item.ID] = true
	if item.IsFolder {
		return validateXbelFolder(item, depth, highestID, ids, bad)
	}
	if strings.TrimSpace(item.URL) == "" || !validXMLString(item.URL) || len(item.Children) != 0 {
		return bad
	}
	return nil
}
func validateXbelFolder(item models.XbelItem, depth int, highestID int64, ids map[int64]bool, bad error) error {
	if depth >= 128 || item.Children == nil || item.URL != "" {
		return bad
	}
	return validateXbelItems(item.Children, depth+1, highestID, ids, bad)
}
func validXMLString(value string) bool {
	if !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if !(r == 9 || r == 10 || r == 13 || r >= 0x20 && r <= 0xD7FF || r >= 0xE000 && r <= 0xFFFD || r >= 0x10000 && r <= 0x10FFFF) {
			return false
		}
	}
	return true
}
func escapeXML(value string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(value))
	return strings.NewReplacer("&#34;", "&quot;", "&#39;", "&apos;").Replace(b.String())
}
