package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestR8CheckAndPublishDetectsUnsavedSiblingBuffer(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "karsis.mod"), []byte("name = \"app\"\nkarsis = \"0.5\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(dir, "main.krs")
	helperPath := filepath.Join(dir, "helper.krs")
	mainSrc := "package main\nfn main() i32 {\n    return helper()\n}\n"
	helperDisk := "package main\nfn helper() i32 {\n    return 1\n}\n"
	helperUnsavedBroken := "package main\nfn other() i32 {\n    return 1\n}\n"

	if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(helperPath, []byte(helperDisk), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	s := newServer()
	s.out = &out
	mainURI := "file://" + mainPath
	helperURI := "file://" + helperPath
	s.docs[mainURI] = mainSrc // matches disk!
	s.docs[helperURI] = helperUnsavedBroken

	s.checkAndPublish(mainURI)

	raw := out.String()
	idx := strings.Index(raw, "{")
	if idx < 0 {
		t.Fatalf("expected JSON-RPC notification, got %q", raw)
	}
	var notif struct {
		Method string `json:"method"`
		Params struct {
			URI         string          `json:"uri"`
			Diagnostics []lspDiagnostic `json:"diagnostics"`
		} `json:"params"`
	}
	if err := json.Unmarshal([]byte(raw[idx:]), &notif); err != nil {
		t.Fatalf("failed to parse publishDiagnostics: %v\nraw=%s", err, raw)
	}
	if len(notif.Params.Diagnostics) == 0 {
		t.Fatalf("expected diagnostics when unsaved sibling removes helper(), got none")
	}
}

func TestR8CheckInMemoryPrescansSiblingTypes(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.krs")
	typesPath := filepath.Join(dir, "types.krs")
	mainSrc := `package main
fn main() i32 {
    Pair p = Pair{1, 2}
    return p.a
}
`
	typesSrc := `package main
struct Pair {
    i32 a
    i32 b
}
`
	if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(typesPath, []byte(typesSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	s := newServer()
	prog, astFiles, diags := s.checkInMemory(mainPath, mainSrc, "main", "main", "app")
	if prog == nil || len(astFiles) != 2 {
		t.Fatalf("expected prescanned sibling struct Pair to parse & check cleanly, got prog=%v files=%d diags=%+v", prog != nil, len(astFiles), diags)
	}
}

func TestR8CheckInMemoryRejectsMixedKrsAndKrx(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.krs")
	sibPath := filepath.Join(dir, "extra.krx")
	mainSrc := "package main\nfn main() i32 { return 0 }\n"
	sibSrc := "package main\nfn foo() i32 { return 1 }\n"
	if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sibPath, []byte(sibSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	s := newServer()
	prog, _, diags := s.checkInMemory(mainPath, mainSrc, "main", "main", "app")
	if prog != nil {
		t.Fatalf("expected mixed .krs/.krx package to fail checkInMemory")
	}
	found := false
	for _, d := range diags {
		if strings.Contains(d.Message, "cannot mix .krs and .krx") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected 'cannot mix .krs and .krx' diagnostic, got %+v", diags)
	}
}

func TestR8CheckInMemoryCategorizesVRA(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.krs")
	src := `package main
fn f(i32 x) i32 {
    return 1 / x
}
fn main() i32 {
    return f(0)
}
`
	if err := os.WriteFile(mainPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	s := newServer()
	_, _, diags := s.checkInMemory(mainPath, src, "main", "main", "single")
	found := false
	for _, d := range diags {
		if strings.HasPrefix(d.Message, "VRA:") {
			found = true
			if d.Category != "vra" {
				t.Fatalf("expected VRA diagnostic category 'vra', got %q", d.Category)
			}
		}
	}
	if !found {
		t.Fatalf("expected VRA diagnostic, got %+v", diags)
	}
}
