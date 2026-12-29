package target

import (
	"reflect"
	"strings"
	"testing"

	"karsis/diag"
	"karsis/ir"
)

type stubBackend struct {
	profile Profile
}

func (s *stubBackend) Profile() Profile                                          { return s.profile }
func (s *stubBackend) CoreDefs() CoreDefs                                        { return nil }
func (s *stubBackend) Stdlib() StdlibProvider                                    { return nil }
func (s *stubBackend) Validate(_ *ir.Program, _ EmitOptions) []diag.Diagnostic   { return nil }
func (s *stubBackend) EmitSingle(_ *ir.Program, _ EmitOptions) (*ArtifactSet, error) {
	return &ArtifactSet{}, nil
}
func (s *stubBackend) EmitPackage(_ *ir.Program, _ EmitOptions) (*ArtifactSet, error) {
	return &ArtifactSet{}, nil
}

func TestArtifactSetAdd(t *testing.T) {
	var set ArtifactSet
	set.Add("a/b.h", "header", "#pragma once\n")
	set.Add("a/b.c", "source", "int x;\n")
	if len(set.Files) != 2 {
		t.Fatalf("expected 2 artifacts, got %d", len(set.Files))
	}
	want := []Artifact{
		{RelPath: "a/b.h", Kind: "header", Content: "#pragma once\n"},
		{RelPath: "a/b.c", Kind: "source", Content: "int x;\n"},
	}
	if !reflect.DeepEqual(set.Files, want) {
		t.Fatalf("got %+v, want %+v", set.Files, want)
	}
}

func TestRegistryRegisterGetList(t *testing.T) {
	regMu.Lock()
	origReg := make(map[string]Backend, len(registry))
	for k, v := range registry {
		origReg[k] = v
	}
	origAliases := make(map[string]string, len(aliases))
	for k, v := range aliases {
		origAliases[k] = v
	}
	registry = make(map[string]Backend)
	aliases = make(map[string]string)
	regMu.Unlock()
	t.Cleanup(func() {
		regMu.Lock()
		registry = origReg
		aliases = origAliases
		regMu.Unlock()
	})

	bZ := &stubBackend{profile: Profile{Name: "zeta", Aliases: []string{"z", "z-alias"}}}
	bA := &stubBackend{profile: Profile{Name: "alpha", Aliases: []string{"a"}}}
	Register(bZ)
	Register(bA)

	// List must be sorted.
	gotList := List()
	wantList := []string{"alpha", "zeta"}
	if !reflect.DeepEqual(gotList, wantList) {
		t.Fatalf("List() = %v, want %v", gotList, wantList)
	}

	// Canonical name lookup.
	if b, err := Get("zeta"); err != nil || b != bZ {
		t.Fatalf("Get(zeta) = (%v, %v), want (%v, nil)", b, err, bZ)
	}
	// Alias lookup.
	if b, err := Get("z-alias"); err != nil || b != bZ {
		t.Fatalf("Get(z-alias) = (%v, %v), want (%v, nil)", b, err, bZ)
	}
	if b, err := Get("a"); err != nil || b != bA {
		t.Fatalf("Get(a) = (%v, %v), want (%v, nil)", b, err, bA)
	}
	// Unknown error includes available list.
	if _, err := Get("missing"); err == nil {
		t.Fatalf("expected error for unknown backend")
	} else if !strings.Contains(err.Error(), "missing") || !strings.Contains(err.Error(), "alpha") {
		t.Fatalf("unexpected error message: %v", err)
	}
}
