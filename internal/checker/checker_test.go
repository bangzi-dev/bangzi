package checker

import (
	"testing"

	"github.com/bangzi-dev/bangzi/internal/model"
)

func TestRegistryResolvesBuiltInKinds(t *testing.T) {
	r := NewRegistry()
	for _, kind := range []model.MonitorKind{model.KindHTTP, model.KindTCP, model.KindICMP, model.KindDNS} {
		c, ok := r.Get(kind)
		if !ok || c == nil {
			t.Fatalf("Get(%q) = (%v, %v), want a checker", kind, c, ok)
		}
	}
}

func TestRegistryRejectsExternalKinds(t *testing.T) {
	r := NewRegistry()
	for _, kind := range []model.MonitorKind{model.KindPush, model.KindPlugin, model.MonitorKind("nope")} {
		if _, ok := r.Get(kind); ok {
			t.Fatalf("Get(%q) resolved, want not found", kind)
		}
	}
}
