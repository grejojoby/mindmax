package providers

import (
	"errors"
	"testing"
)

func TestPermissionsAreIndependentAndDefaultDeny(t *testing.T) {
	capabilities := []Capability{Text, Audio, Embeddings, AgentActions}
	policies := []Policy{{ExternalText: true}, {ExternalAudio: true}, {ExternalEmbeddings: true}, {ExternalAgentActions: true}}
	for i, policy := range policies {
		for j, capability := range capabilities {
			err := policy.Check(capability)
			if (err == nil) != (i == j) {
				t.Fatalf("permission %d incorrectly authorizes %s: %v", i, capability, err)
			}
		}
	}
	for _, capability := range append(capabilities, Capability("future_unknown")) {
		if !errors.Is((Policy{}).Check(capability), ErrPolicy) {
			t.Fatal("default policy must deny every capability")
		}
	}
	if !errors.Is((Policy{true, true, true, true}).Check("unknown"), ErrPolicy) {
		t.Fatal("unknown capability must fail closed")
	}
}
