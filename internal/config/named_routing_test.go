package config

import "testing"

func TestNamedRoutingDomains(t *testing.T) {
	for _, tt := range []struct {
		domain string
		valid  bool
	}{
		{"example.test", true}, {"sub.example.test", true}, {"xn--sample.test", true},
		{"", false}, {"localhost", false}, {"Example.test", false}, {"example.test.", false},
		{"https://example.test", false}, {"example.test:3000", false}, {"*.example.test", false},
		{"-example.test", false}, {"example_.test", false}, {"example..test", false},
	} {
		t.Run(tt.domain, func(t *testing.T) {
			if err := ValidateRoutingDomain(tt.domain); (err == nil) != tt.valid {
				t.Fatalf("%q: %v", tt.domain, err)
			}
		})
	}
}

func TestNamedRoutingConfigMergeDoesNotAlias(t *testing.T) {
	base := &ExternalComposeConfig{Agent: &AgentStackConfig{TemplatePath: "stacks/template.yml", NamedRouting: &NamedRoutingConfig{BaseDomain: "example.test"}}}
	var merged *ExternalComposeConfig
	mergeExternalComposeConfig(&merged, base)
	merged.Agent.NamedRouting.BaseDomain = "changed.test"
	if base.Agent.NamedRouting.BaseDomain != "example.test" {
		t.Fatal("merged named config aliases input")
	}
}
