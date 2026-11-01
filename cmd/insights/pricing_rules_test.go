package main

import "testing"

func TestPricingCacheCreation1hDerivation(t *testing.T) {
	rules, err := parsePricingRules([]byte(`version: 1
default:
  input: 1
models:
  m:
    input: 10
    cache_creation: 12
`), "test")
	if err != nil {
		t.Fatalf("parsePricingRules: %v", err)
	}
	price, ok := rules.matchPrice("m")
	if !ok {
		t.Fatal("matchPrice returned false")
	}
	if price.CacheCreation != 12 || price.CacheCreation1h < 19.19 || price.CacheCreation1h > 19.21 {
		t.Fatalf("cache creation=%f 1h=%f, want 12/19.2", price.CacheCreation, price.CacheCreation1h)
	}
}

func TestPricingMatchesProviderPrefixedModel(t *testing.T) {
	rules, err := parsePricingRules([]byte(`version: 1
default:
  input: 1
models:
  m:
    input: 10
`), "test")
	if err != nil {
		t.Fatalf("parsePricingRules: %v", err)
	}
	for _, model := range []string{"m", "vendor/m"} {
		price, _ := rules.matchPrice(model)
		if price.Input != 10 {
			t.Fatalf("%s input=%f, want 10 (prefix stripped)", model, price.Input)
		}
	}
	if price, _ := rules.matchPrice("vendor/other"); price.Input != 1 {
		t.Fatalf("unknown model input=%f, want default 1", price.Input)
	}
}
