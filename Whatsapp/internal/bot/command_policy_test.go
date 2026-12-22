package bot

import (
	"pibot/shared/core/control"
	"testing"
)

func TestCommandCatalogMatchesWARegistry(t *testing.T) {
	service := &Service{}
	actual := map[string]FeatureSpec{}
	for _, spec := range service.commandSpecs() {
		actual[spec.Name] = spec
	}
	for _, item := range control.CommandCatalog() {
		spec, ok := actual[item.Name]
		if !ok || spec.FeatureKey != item.Feature || string(spec.Scope) != item.Scope {
			t.Errorf("mismatched command %s: %+v", item.Name, item)
		}
		if spec.AdminOnly && item.MinRole != "admin" {
			t.Errorf("admin role not preserved for %s", item.Name)
		}
		delete(actual, item.Name)
	}
	for name := range actual {
		t.Errorf("WA command missing from catalog: %s", name)
	}
}
