package llm

import (
	"context"
	"testing"
)

func TestParseChatUsageWithCost(t *testing.T) {
	body := []byte(`{"choices":[{"message":{"content":"ciao"}}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15,"cost":0.00042}}`)
	text, images, u, err := parseChat(body)
	if err != nil {
		t.Fatalf("parseChat: %v", err)
	}
	if text != "ciao" || len(images) != 0 {
		t.Fatalf("contenuto inatteso: %q %v", text, images)
	}
	if !u.CostKnown || u.Cost != 0.00042 || u.TotalTokens != 15 {
		t.Fatalf("usage inatteso: %+v", u)
	}

	c := &UsageCounter{}
	ctx := WithUsage(context.Background(), c)
	countRequest(ctx)
	addUsage(ctx, u)
	snap := c.Snapshot()
	if snap.Requests != 1 || snap.CostedRequests != 1 || snap.CostUSD != 0.00042 {
		t.Fatalf("contatore inatteso: %+v", snap)
	}
}

func TestParseChatUsageWithoutCost(t *testing.T) {
	body := []byte(`{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
	_, _, u, err := parseChat(body)
	if err != nil {
		t.Fatalf("parseChat: %v", err)
	}
	if u.CostKnown {
		t.Fatalf("costo marcato come noto senza campo cost: %+v", u)
	}
	c := &UsageCounter{}
	ctx := WithUsage(context.Background(), c)
	countRequest(ctx)
	addUsage(ctx, u)
	snap := c.Snapshot()
	if snap.Requests != 1 || snap.CostedRequests != 0 {
		t.Fatalf("contatore inatteso: %+v", snap)
	}
}

func TestParseChatError(t *testing.T) {
	body := []byte(`{"error":{"message":"chiave non valida"}}`)
	if _, _, _, err := parseChat(body); err == nil {
		t.Fatal("errore del provider ignorato")
	}
}

func TestCountRequestWithoutUsage(t *testing.T) {
	c := &UsageCounter{}
	ctx := WithUsage(context.Background(), c)
	countRequest(ctx)
	snap := c.Snapshot()
	if snap.Requests != 1 || snap.CostedRequests != 0 {
		t.Fatalf("contatore inatteso: %+v", snap)
	}
}

func TestParseCitations(t *testing.T) {
	body := []byte(`{"choices":[{"message":{"content":"ok","annotations":[{"type":"url_citation","url_citation":{"url":"https://example.org/a","title":"A"}},{"type":"url_citation","url_citation":{"url":"https://example.org/b","title":"B"}}]}}]}`)
	cites := parseCitations(body)
	if len(cites) != 2 || cites[0].URL != "https://example.org/a" || cites[0].Title != "A" {
		t.Fatalf("citazioni inattese: %+v", cites)
	}
	c := &CitationCollector{}
	ctx := WithCitations(context.Background(), c)
	addCitations(ctx, cites)
	addCitations(ctx, cites) // dedup
	if got := c.URLs(); len(got) != 2 {
		t.Fatalf("collettore citazioni: %v", got)
	}
}
