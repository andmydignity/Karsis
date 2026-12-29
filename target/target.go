package target

import (
	"fmt"
	"sort"
	"sync"

	"karsis/diag"
	"karsis/ir"
	"karsis/sema"
)

// Profile declares the capabilities, metrics, and lexical constraints of a target language.
type Profile struct {
	Name    string
	Aliases []string

	// Capability flags
	IsLowLevel               bool
	SupportsMetal            bool
	SupportsSecretCT         bool
	SupportsKarex            bool
	SupportsStreams          bool
	SupportsLibExport        bool
	HasGarbageCollector      bool
	RequiresMonomorphization bool

	// Target machine/ABI metrics
	Metrics sema.TargetMetrics

	// Target-specific reserved identifiers & prefixes
	ReservedKeywords map[string]bool
	ReservedPrefixes []string
}

// Artifact represents a single generated output file (in-memory, decoupled from disk).
type Artifact struct {
	RelPath string // relative to output root, using '/' separators
	Content string
	Kind    string // e.g. "header", "source", "secret", "runtime", "asm"
}

// ArtifactSet holds all generated files for a compilation unit or project.
type ArtifactSet struct {
	Files []Artifact
}

// Add appends an artifact to the set.
func (a *ArtifactSet) Add(relPath, kind, content string) {
	a.Files = append(a.Files, Artifact{
		RelPath: relPath,
		Kind:    kind,
		Content: content,
	})
}

// EmitOptions configures target code emission.
type EmitOptions struct {
	Mode        string // "single", "app", "lib"
	Target      string // target triple, e.g. "x86_64-linux-gnu"
	LibName     string
	MaxStreams  int
	MaxCPUs     int
	MaxFDs      int
	MaxStack    int // max allowed worst-case call-stack bytes (0 = disabled)
	Hardened    bool
	SelfTest    bool
	Metal       bool
	PointerTags string // "none", "tbi", "lam48", "lam57", "uai"
	BaseName    string // fallback header base name in single-file --mode=lib
}

// CoreDefs maps Karsis built-in types and runtime primitives to a target language.
type CoreDefs interface {
	TypeName(t *sema.Type) string
	RuntimeArtifacts(opts EmitOptions) []Artifact
}

// StdlibProvider supplies target-specific implementations of Karsis stdlib modules.
type StdlibProvider interface {
	SupportsModule(mod string) bool
	BridgeArtifacts(usedModules []string, opts EmitOptions) []Artifact
}

// Backend is the pluggable interface implemented by each target language under targets/<lang>.
type Backend interface {
	Profile() Profile
	CoreDefs() CoreDefs
	Stdlib() StdlibProvider

	// Validate performs target-specific checks (reserved words, ABI limits, capability gating).
	Validate(prog *ir.Program, opts EmitOptions) []diag.Diagnostic

	// EmitSingle emits artifacts for --mode=single.
	EmitSingle(prog *ir.Program, opts EmitOptions) (*ArtifactSet, error)

	// EmitPackage emits artifacts for a single package in --mode=app or --mode=lib.
	EmitPackage(prog *ir.Program, opts EmitOptions) (*ArtifactSet, error)
}

// Toolchain is optionally implemented by backends that can invoke a native compiler (gcc, rustc, go).
type Toolchain interface {
	Build(artifacts *ArtifactSet, outDir, outBin string, opts EmitOptions, hasSecret bool) error
}

var (
	regMu    sync.RWMutex
	registry = make(map[string]Backend)
	aliases  = make(map[string]string)
)

// Register adds a target backend to the global registry.
func Register(b Backend) {
	p := b.Profile()
	regMu.Lock()
	defer regMu.Unlock()
	registry[p.Name] = b
	for _, a := range p.Aliases {
		aliases[a] = p.Name
	}
}

// Get returns a registered backend by canonical name or alias.
func Get(name string) (Backend, error) {
	regMu.RLock()
	defer regMu.RUnlock()
	if b, ok := registry[name]; ok {
		return b, nil
	}
	if canon, ok := aliases[name]; ok {
		if b, ok := registry[canon]; ok {
			return b, nil
		}
	}
	return nil, fmt.Errorf("unknown target backend %q (available: %v)", name, listLocked())
}

// List returns the sorted names of all registered backends.
func List() []string {
	regMu.RLock()
	defer regMu.RUnlock()
	return listLocked()
}

func listLocked() []string {
	names := make([]string, 0, len(registry))
	for k := range registry {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}
