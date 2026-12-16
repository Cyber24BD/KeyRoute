package discovery

import "testing"

func TestDetectHeuristics(t *testing.T) {
	cases := []struct {
		id       string
		vision   bool
		thinking bool
		context  int
	}{
		{"claude-sonnet-4-20250514", true, true, 200_000},
		{"deepseek-reasoner", false, true, 128_000},
		{"deepseek-chat", false, false, 128_000},
		{"gemini-2.5-flash", true, true, 1_048_576},
		{"gpt-4o-mini", true, false, 128_000},
		{"qwen3-coder", false, true, 262_144},
	}
	for _, c := range cases {
		d := Detect(c.id, Metadata{})
		if d.Vision != c.vision || d.Thinking != c.thinking || d.Context != c.context {
			t.Errorf("%s: got vision=%v thinking=%v ctx=%d, want vision=%v thinking=%v ctx=%d (source=%s)",
				c.id, d.Vision, d.Thinking, d.Context, c.vision, c.thinking, c.context, d.Source)
		}
	}
}

func TestDetectPrefersProviderMetadata(t *testing.T) {
	vision := true
	tools := false
	d := Detect("some-custom-model", Metadata{
		ContextLength: 500_000,
		OutputLength:  20_000,
		Vision:        &vision,
		Tools:         &tools,
		InputPrice:    1.5,
		OutputPrice:   6,
	})
	if d.Context != 500_000 || d.Output != 20_000 || !d.Vision || d.Tools {
		t.Fatalf("metadata not applied: %+v", d)
	}
	if d.InputPrice != 1.5 || d.OutputPrice != 6 {
		t.Fatalf("pricing metadata not applied: %+v", d)
	}
	if d.Source != "provider_metadata" {
		t.Fatalf("source = %q, want provider_metadata", d.Source)
	}
}

func TestDetectEmbeddingModelHasNoTools(t *testing.T) {
	d := Detect("text-embedding-3-small", Metadata{})
	if d.Tools {
		t.Fatalf("embedding model should not have tools enabled: %+v", d)
	}
}
