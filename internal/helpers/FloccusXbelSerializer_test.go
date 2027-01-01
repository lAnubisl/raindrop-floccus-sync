package helpers

import "testing"

func TestParseBookmarkInsideFolder(t *testing.T) {
	input := xbelDeclaration + "\n" + xbelDoctype + `
<xbel version="1.0">
<!-- - highestId : 2 : for Floccus bookmark sync browser extension -->
<folder id="1"><title>Docs</title>
<bookmark id="2" href="https://example.org/"><title>Example</title></bookmark>
</folder>
</xbel>`
	doc, err := (FloccusXbelSerializer{}).Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Items) != 1 || !doc.Items[0].IsFolder || doc.Items[0].ID != 1 || len(doc.Items[0].Children) != 1 {
		t.Fatalf("unexpected folder: %+v", doc.Items)
	}
	child := doc.Items[0].Children[0]
	if child.IsFolder || child.ID != 2 || child.URL != "https://example.org/" || child.Title != "Example" {
		t.Fatalf("unexpected bookmark: %+v", child)
	}
}
