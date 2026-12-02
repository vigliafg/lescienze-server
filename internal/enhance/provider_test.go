package enhance

import "testing"

func TestParseUpdateStripsMarkdown(t *testing.T) {
	raw := `{"summary":"Testo [fonte](https://example.org/a) **grassetto** https://example.org/b","sources":["https://example.org/a"],"notes":[{"after_paragraph":1,"text":"Nota [link](https://example.org/c) **ok**","sources":["https://example.org/c"]}]}`
	summary, notes, sources, err := parseUpdate(raw)
	if err != nil {
		t.Fatal(err)
	}
	if summary != "Testo fonte grassetto" {
		t.Fatalf("summary: %q", summary)
	}
	if len(notes) != 1 || notes[0].Text != "Nota link ok" {
		t.Fatalf("notes: %+v", notes)
	}
	if len(sources) != 1 || sources[0] != "https://example.org/a" {
		t.Fatalf("sources: %v", sources)
	}
}
