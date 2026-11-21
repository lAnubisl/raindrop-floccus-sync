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
	seenDecl, seenType, seenRoot, closed, seenComment := false, false, false, false, false
	ids := map[int64]bool{}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return invalid()
		}
		switch t := tok.(type) {
		case xml.ProcInst:
			if seenDecl || seenRoot || seenType || t.Target != "xml" || !declarationPattern.Match(t.Inst) {
				return invalid()
			}
			seenDecl = true
		case xml.Directive:
			if !seenDecl || seenType || seenRoot || !doctypePattern.Match(t) {
				return invalid()
			}
			seenType = true
		case xml.CharData:
			if strings.TrimSpace(string(t)) != "" {
				return invalid()
			}
		case xml.StartElement:
			if !seenDecl || !seenType || seenRoot || t.Name.Space != "" || t.Name.Local != "xbel" {
				return invalid()
			}
			seenRoot = true
			attrs, err := xbelAttributes(t, "version")
			if err != nil || attrs["version"] != "1.0" {
				return invalid()
			}
			for {
				child, err := d.Token()
				if err != nil {
					return invalid()
				}
				switch c := child.(type) {
				case xml.Comment:
					match := highestPattern.FindStringSubmatch(string(c))
					if seenComment || len(match) != 2 {
						return invalid()
					}
					n, err := strconv.ParseInt(match[1], 10, 64)
					if err != nil || n > MaximumFloccusID {
						return invalid()
					}
					doc.HighestID = n
					seenComment = true
				case xml.CharData:
					if strings.TrimSpace(string(c)) != "" {
						return invalid()
					}
				case xml.StartElement:
					item, err := readXbelItem(d, c, ids, 0)
					if err != nil {
						return invalid()
					}
					doc.Items = append(doc.Items, item)
				case xml.EndElement:
					closed = true
				default:
					return invalid()
				}
				if closed {
					break
				}
			}
		default:
			return invalid()
		}
	}
	if !closed || !seenComment {
		return invalid()
	}
	for id := range ids {
		if id > doc.HighestID {
			return invalid()
		}
	}
	return doc, nil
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
	switch start.Name.Local {
	case "folder":
		item.IsFolder = true
		if depth >= 128 {
			return item, bad
		}
	case "bookmark":
		names = append(names, "href")
	default:
		return item, bad
	}
	attrs, err := xbelAttributes(start, names...)
	if err != nil {
		return item, err
	}
	if !regexp.MustCompile(`^[0-9]+$`).MatchString(attrs["id"]) {
		return item, bad
	}
	item.ID, err = strconv.ParseInt(attrs["id"], 10, 64)
	if err != nil || item.ID <= 0 || item.ID > MaximumFloccusID || ids[item.ID] {
		return item, bad
	}
	ids[item.ID] = true
	if !item.IsFolder {
		item.URL = attrs["href"]
		if strings.TrimSpace(item.URL) == "" {
			return item, bad
		}
	}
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
				if t.Name.Space != "" || t.Name.Local != "title" || len(t.Attr) != 0 {
					return item, bad
				}
				var title strings.Builder
				for {
					v, err := d.Token()
					if err != nil {
						return item, err
					}
					if _, ok := v.(xml.EndElement); ok {
						break
					}
					txt, ok := v.(xml.CharData)
					if !ok {
						return item, bad
					}
					title.Write(txt)
				}
				item.Title = title.String()
				hasTitle = true
			} else {
				if !item.IsFolder {
					return item, bad
				}
				child, err := readXbelItem(d, t, ids, depth+1)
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
	var validate func([]models.XbelItem, int) error
	validate = func(items []models.XbelItem, depth int) error {
		for _, item := range items {
			if item.ID <= 0 || item.ID > doc.HighestID || ids[item.ID] || !validXMLString(item.Title) {
				return bad
			}
			ids[item.ID] = true
			if item.IsFolder {
				if depth >= 128 || item.Children == nil || item.URL != "" {
					return bad
				}
				if err := validate(item.Children, depth+1); err != nil {
					return err
				}
			} else if strings.TrimSpace(item.URL) == "" || !validXMLString(item.URL) || len(item.Children) != 0 {
				return bad
			}
		}
		return nil
	}
	return validate(doc.Items, 0)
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
