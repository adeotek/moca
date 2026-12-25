package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestModelsCacheV5VisionRoundTrip(t *testing.T) {
	if modelsCacheVersion != 5 {
		t.Fatalf("modelsCacheVersion = %d, want 5 (adds CachedModel.Vision)", modelsCacheVersion)
	}
	c, _ := newTestCache(t)
	if err := c.Put("ollama", "http://localhost:11434", "none", []CachedModel{{ID: "llava:7b", Vision: true}}); err != nil {
		t.Fatal(err)
	}
	models, found, fresh := c.Load("ollama", "http://localhost:11434", "none")
	if !found || !fresh || len(models) != 1 || !models[0].Vision {
		t.Fatalf("Vision did not survive the cache round-trip: found=%v fresh=%v %+v", found, fresh, models)
	}
	// The JSON shape is additive (omitempty): a text-only row stays lean.
	b, err := json.Marshal(CachedModel{ID: "text-only"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "vision") {
		t.Fatalf("text-only CachedModel must omit vision: %s", b)
	}
}

func TestOllamaCapabilitiesVision(t *testing.T) {
	m, _, _ := modelFromShow("llava:7b", ollamaShow{Capabilities: []string{"completion", "tools", "vision"}}, true, 0)
	if !m.SupportsVision {
		t.Fatalf("ollama capabilities vision: %+v", m)
	}
	m, _, _ = modelFromShow("llama3.1:8b", ollamaShow{Capabilities: []string{"completion", "tools"}}, true, 0)
	if m.SupportsVision {
		t.Fatalf("ollama without vision capability must stay text-only: %+v", m)
	}
}

func TestFetchVisionCapabilities(t *testing.T) {
	// Anthropic: capabilities.image_input.supported.
	srv := jsonServer(t, nil, func(*http.Request) (int, string) {
		return 200, `{"data":[
			{"id":"claude-a","max_input_tokens":200000,"max_tokens":64000,
			 "capabilities":{"image_input":{"supported":true},"thinking":{"types":{"enabled":{"supported":true}}}}},
			{"id":"claude-b","max_input_tokens":200000,"max_tokens":64000,
			 "capabilities":{"image_input":{"supported":false},"thinking":{"types":{"enabled":{"supported":true}}}}}],
			"has_more":false}`
	})
	ant, err := fetchAnthropicModels(context.Background(), srv.Client(), srv.URL, http.Header{})
	if err != nil {
		t.Fatal(err)
	}
	if len(ant) != 2 || !ant[0].Vision || ant[1].Vision {
		t.Fatalf("anthropic vision: %+v", ant)
	}

	// OpenRouter: architecture.input_modalities contains "image".
	orSrv := jsonServer(t, nil, func(*http.Request) (int, string) {
		return 200, `{"data":[
			{"id":"vendor/vision","context_length":400000,"supported_parameters":["tools"],
			 "architecture":{"input_modalities":["text","image"]}},
			{"id":"vendor/text","context_length":400000,"supported_parameters":["tools"],
			 "architecture":{"input_modalities":["text"]}}]}`
	})
	or, err := fetchOpenRouterModels(context.Background(), orSrv.Client(), orSrv.URL, http.Header{})
	if err != nil {
		t.Fatal(err)
	}
	if len(or) != 2 || !or[0].Vision || or[1].Vision {
		t.Fatalf("openrouter vision: %+v", or)
	}

	// OpenAI subscription: input_modalities contains "image".
	sub := jsonServer(t, nil, func(*http.Request) (int, string) {
		return 200, `{"models":[
			{"slug":"gpt-6-astra","context_window":400000,"supported_reasoning_levels":[{"effort":"low"}],
			 "input_modalities":["text","image"]},
			{"slug":"gpt-6-luna","context_window":272000,"supported_reasoning_levels":[{"effort":"low"}],
			 "input_modalities":["text"]}]}`
	})
	subModels, err := fetchOpenAIModels(context.Background(), sub.Client(), sub.URL, http.Header{})
	if err != nil {
		t.Fatal(err)
	}
	if len(subModels) != 2 || !subModels[0].Vision || subModels[1].Vision {
		t.Fatalf("openai subscription vision: %+v", subModels)
	}

	// OpenAI-compatible: top-level modalities.input and the two capability
	// shapes, each read independently; missing stays fail-closed false.
	compat := jsonServer(t, nil, func(*http.Request) (int, string) {
		return 200, `{"data":[
			{"id":"mod","modalities":{"input":["text","image"]}},
			{"id":"cap-bool","capabilities":{"input":{"image":true}}},
			{"id":"cap-obj","capabilities":{"input":{"image":{"supported":true}}}},
			{"id":"img-input","capabilities":{"image_input":{"supported":true}}},
			{"id":"img-input-bare","capabilities":{"image_input":true}},
			{"id":"img-input-false","capabilities":{"image_input":{"supported":false}}},
			{"id":"img-input-false-bare","capabilities":{"image_input":false}},
			{"id":"none"}]}`
	})
	got, err := fetchOpenAICompatibleModels(context.Background(), compat.Client(), compat.URL, http.Header{})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]CachedModel{}
	for _, m := range got {
		byID[m.ID] = m
	}
	want := map[string]bool{"mod": true, "cap-bool": true, "cap-obj": true,
		"img-input": true, "img-input-bare": true, "img-input-false": false, "img-input-false-bare": false, "none": false}
	for id, w := range want {
		if byID[id].Vision != w {
			t.Errorf("%s Vision = %v, want %v", id, byID[id].Vision, w)
		}
	}
}

func TestVisionQuirksAndFallbacks(t *testing.T) {
	if q, ok := quirkFor("anthropic", "claude-opus-5-5"); !ok || !q.Vision {
		t.Fatalf("curated claude row must fill vision when omitted: %+v", q)
	}
	for _, id := range []string{"gpt-6-astra", "gpt-6-luna"} {
		q, ok := quirkFor("openai", id)
		if !ok || !q.Vision || !q.FillGaps {
			t.Fatalf("%s quirk: ok=%v %+v", id, ok, q)
		}
	}
	if m := applyQuirk(Model{Provider: "openai", ID: "gpt-6-luna"}, quirk{Vision: true}, false); !m.SupportsVision {
		t.Fatal("applyQuirk must set SupportsVision")
	}
	byKey := map[string]Model{}
	for _, m := range fallbackCatalog {
		byKey[m.Provider+"/"+m.ID] = m
	}
	for _, key := range []string{"anthropic/claude-sonnet-5-5", "openai/gpt-6-luna"} {
		if !byKey[key].SupportsVision {
			t.Errorf("fallback %s must be vision-capable", key)
		}
	}
	if byKey["opencode-go/deepseek-v4.1-flash"].SupportsVision {
		t.Error("fallback deepseek route must stay text-only")
	}
}

func TestModelFromCachedCopiesVision(t *testing.T) {
	m := modelFromCached("p", CachedModel{ID: "vision-x", Vision: true}, 0)
	if !m.SupportsVision {
		t.Fatal("modelFromCached dropped Vision")
	}
	m = modelFromCached("p", CachedModel{ID: "plain-x"}, 0)
	if m.SupportsVision {
		t.Fatal("modelFromCached must default Vision false")
	}
}
