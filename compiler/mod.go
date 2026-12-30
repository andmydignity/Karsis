package compiler

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"karsis/syntax"
)

// KarsisMod represents parsed directives from karsis.mod.
type KarsisMod struct {
	Name     string
	Version  string
	Requires map[string]string
}

// LockEntry represents a single line in karsis.lock.
type LockEntry struct {
	Module  string
	Version string
	Hash    string // hex SHA-256 without "sha256:" prefix
}

// isValidModulePath validates a package/module path (either simple identifier like "crypto"
// or Go-style slash-separated path like "github.com/user/repo").
func isValidModulePath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") {
		return false
	}
	if strings.ContainsAny(p, "\\ \t\r\n:") {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." || seg == ".git" || strings.HasPrefix(seg, ".karsis-") {
			return false
		}
		for i := 0; i < len(seg); i++ {
			c := seg[i]
			ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
				(c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.'
			if !ok {
				return false
			}
		}
	}
	return true
}

// ParseKarsisMod reads and parses projectRoot/karsis.mod if present.
func ParseKarsisMod(projectRoot string) (KarsisMod, bool, error) {
	modPath := filepath.Join(projectRoot, "karsis.mod")
	data, err := os.ReadFile(modPath)
	if err != nil {
		if os.IsNotExist(err) {
			return KarsisMod{}, false, nil
		}
		return KarsisMod{}, false, err
	}
	m := KarsisMod{Requires: make(map[string]string)}
	seenName := false
	seenVersion := false
	for idx, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.Contains(line, "=") {
			parts := strings.SplitN(line, "=", 2)
			key := strings.TrimSpace(parts[0])
			rawVal := strings.TrimSpace(parts[1])
			if !strings.HasPrefix(rawVal, "\"") || !strings.HasSuffix(rawVal, "\"") || len(rawVal) < 2 {
				return m, true, fmt.Errorf("error: karsis.mod line %d: value for %q must be double-quoted", idx+1, key)
			}
			val := rawVal[1 : len(rawVal)-1]
			if key == "name" {
				if seenName {
					return m, true, fmt.Errorf("error: karsis.mod line %d: duplicate 'name' directive", idx+1)
				}
				if !syntax.IsValidIdent(val) {
					return m, true, fmt.Errorf("error: karsis.mod line %d: invalid package name %q", idx+1, val)
				}
				seenName = true
				m.Name = val
				continue
			}
			if key == "karsis" {
				if seenVersion {
					return m, true, fmt.Errorf("error: karsis.mod line %d: duplicate 'karsis' directive", idx+1)
				}
				seenVersion = true
				m.Version = val
				continue
			}
			return m, true, fmt.Errorf("error: karsis.mod line %d: unknown directive %q", idx+1, line)
		} else if strings.HasPrefix(line, "require ") {
			fields := strings.Fields(line)
			if len(fields) != 3 {
				return m, true, fmt.Errorf("error: karsis.mod line %d: malformed require directive %q", idx+1, line)
			}
			if !isValidModulePath(fields[1]) {
				return m, true, fmt.Errorf("error: karsis.mod line %d: invalid module path %q", idx+1, fields[1])
			}
			if !isValidVersionRef(fields[2]) {
				return m, true, fmt.Errorf("error: karsis.mod line %d: invalid version ref %q", idx+1, fields[2])
			}
			if _, dup := m.Requires[fields[1]]; dup {
				return m, true, fmt.Errorf("error: karsis.mod line %d: duplicate require directive for %q", idx+1, fields[1])
			}
			m.Requires[fields[1]] = fields[2]
		} else {
			return m, true, fmt.Errorf("error: karsis.mod line %d: unknown directive %q", idx+1, line)
		}
	}
	return m, true, nil
}

func parseLockfile(data []byte, requires map[string]string) (map[string]string, error) {
	locked := make(map[string]string)
	for idx, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) != 3 || !strings.HasPrefix(parts[2], "sha256:") {
			return nil, fmt.Errorf("error: malformed line %d in karsis.lock: %q", idx+1, line)
		}
		if !isValidVersionRef(parts[1]) {
			return nil, fmt.Errorf("error: karsis.lock line %d: invalid version ref %q", idx+1, parts[1])
		}
		if _, dup := locked[parts[0]]; dup {
			return nil, fmt.Errorf("error: karsis.lock line %d: duplicate entry for %q", idx+1, parts[0])
		}
		locked[parts[0]] = strings.TrimPrefix(parts[2], "sha256:")
		if reqVer, ok := requires[parts[0]]; ok && parts[1] != reqVer {
			return nil, fmt.Errorf("error: karsis.lock line %d: package %q version %q does not match karsis.mod require %q", idx+1, parts[0], parts[1], reqVer)
		}
	}
	return locked, nil
}

func hashPackage(pkgRoot, pkg string) (string, error) {
	var rels []string
	err := filepath.WalkDir(pkgRoot, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() && filepath.Dir(p) == pkgRoot && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("error: symlink prohibited inside deps/%s: %s", pkg, p)
		}
		if !d.IsDir() && (filepath.Ext(p) == ".krs" || filepath.Ext(p) == ".krx") {
			rel, err := filepath.Rel(pkgRoot, p)
			if err != nil {
				return err
			}
			rels = append(rels, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(rels)
	h := sha256.New()
	for _, rel := range rels {
		b, err := os.ReadFile(filepath.Join(pkgRoot, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00%d\x00", rel, len(b))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// VerifyLockfile checks vendored packages in deps/ (including nested Go-style
// module paths like deps/github.com/user/repo) against karsis.lock.
func VerifyLockfile(projectRoot string, requires map[string]string) error {
	libsDir := filepath.Join(projectRoot, "deps")
	depsExists := false
	hasAnyDir := false
	if st, err := os.Lstat(libsDir); err == nil {
		if st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("error: symlink prohibited at deps/")
		}
		depsExists = st.IsDir()
	} else if !os.IsNotExist(err) {
		return err
	}

	lockPath := filepath.Join(projectRoot, "karsis.lock")
	data, lockErr := os.ReadFile(lockPath)
	if lockErr != nil && !os.IsNotExist(lockErr) {
		return fmt.Errorf("error: reading karsis.lock: %w", lockErr)
	}
	var locked map[string]string
	knownMods := make(map[string]bool, len(requires))
	for pkg := range requires {
		knownMods[pkg] = true
	}
	if lockErr == nil {
		var perr error
		locked, perr = parseLockfile(data, requires)
		if perr != nil {
			return perr
		}
		for pkg := range locked {
			knownMods[pkg] = true
		}
	}

	// Scan deps/ for symlinks and any directories containing .krs/.krx files.
	srcPkgDirs := make(map[string]bool)
	if depsExists {
		err := filepath.WalkDir(libsDir, func(p string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return werr
			}
			if p == libsDir {
				return nil
			}
			rel, err := filepath.Rel(libsDir, p)
			if err != nil {
				return err
			}
			relSlash := filepath.ToSlash(rel)
			if d.IsDir() {
				if d.Name() == ".git" && filepath.Dir(p) == libsDir {
					return filepath.SkipDir
				}
				if strings.HasPrefix(d.Name(), ".karsis-stage-") || strings.HasPrefix(d.Name(), ".karsis-bak-") {
					parentRel := filepath.ToSlash(filepath.Dir(rel))
					insideKnownMod := false
					for mod := range knownMods {
						if parentRel == mod || strings.HasPrefix(parentRel, mod+"/") {
							insideKnownMod = true
							break
						}
					}
					if !insideKnownMod {
						return filepath.SkipDir
					}
				}
			}
			if d.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("error: symlink prohibited at deps/%s", relSlash)
			}
			if d.IsDir() {
				hasAnyDir = true
			} else if filepath.Ext(p) == ".krs" || filepath.Ext(p) == ".krx" {
				dirRel := filepath.ToSlash(filepath.Dir(rel))
				if dirRel == "." {
					return fmt.Errorf("error: unexpected source file directly inside deps/: deps/%s", relSlash)
				}
				srcPkgDirs[dirRel] = true
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	if !hasAnyDir && lockErr != nil && len(requires) == 0 {
		return nil
	}
	if lockErr != nil {
		return fmt.Errorf("error: deps/ is non-empty or karsis.mod has requires, but karsis.lock is missing")
	}

	// Collect all expected module paths (union of locked and requires).
	expectedMods := make(map[string]bool, len(locked)+len(requires))
	for pkg := range locked {
		if !isValidModulePath(pkg) {
			return fmt.Errorf("error: invalid module path %q in karsis.lock", pkg)
		}
		expectedMods[pkg] = true
	}
	for pkg := range requires {
		if !isValidModulePath(pkg) {
			return fmt.Errorf("error: invalid module path %q in karsis.mod", pkg)
		}
		expectedMods[pkg] = true
	}

	for pkg := range locked {
		pkgDir := filepath.Join(libsDir, filepath.FromSlash(pkg))
		if !isDir(pkgDir) {
			return fmt.Errorf("error: karsis.lock entry %q is missing from deps/", pkg)
		}
	}
	for pkg := range requires {
		pkgDir := filepath.Join(libsDir, filepath.FromSlash(pkg))
		if !isDir(pkgDir) {
			return fmt.Errorf("error: karsis.mod require %q is missing from deps/", pkg)
		}
	}

	// Ensure every source-containing directory under deps/ belongs to a locked module.
	for dirRel := range srcPkgDirs {
		covered := false
		for mod := range expectedMods {
			if dirRel == mod || strings.HasPrefix(dirRel, mod+"/") {
				covered = true
				break
			}
		}
		if !covered {
			return fmt.Errorf("error: vendored package %q not found in karsis.lock", dirRel)
		}
	}

	// Verify SHA-256 hash of every expected module.
	var modList []string
	for pkg := range expectedMods {
		modList = append(modList, pkg)
	}
	sort.Strings(modList)
	for _, pkg := range modList {
		expected, ok := locked[pkg]
		if !ok {
			return fmt.Errorf("error: vendored package %q not found in karsis.lock", pkg)
		}
		got, err := hashPackage(filepath.Join(libsDir, filepath.FromSlash(pkg)), pkg)
		if err != nil {
			return err
		}
		if !strings.EqualFold(got, expected) {
			return fmt.Errorf("error: karsis.lock SHA-256 mismatch for %q (expected %s, got %s)", pkg, expected, got)
		}
	}
	return nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// WriteKarsisMod writes karsis.mod in canonical sorted format.
func WriteKarsisMod(projectRoot string, m KarsisMod) error {
	var b strings.Builder
	if m.Name != "" {
		fmt.Fprintf(&b, "name = %q\n", m.Name)
	}
	if m.Version != "" {
		fmt.Fprintf(&b, "karsis = %q\n", m.Version)
	}
	if len(m.Requires) > 0 {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		keys := make([]string, 0, len(m.Requires))
		for k := range m.Requires {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "require %s %s\n", k, m.Requires[k])
		}
	}
	return writeFileAtomic(filepath.Join(projectRoot, "karsis.mod"), []byte(b.String()), 0o644)
}

// WriteLockfile writes karsis.lock in canonical sorted format.
func WriteLockfile(projectRoot string, entries []LockEntry) error {
	sorted := make([]LockEntry, len(entries))
	copy(sorted, entries)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Module < sorted[j].Module
	})
	var b strings.Builder
	for _, e := range sorted {
		fmt.Fprintf(&b, "%s %s sha256:%s\n", e.Module, e.Version, e.Hash)
	}
	return writeFileAtomic(filepath.Join(projectRoot, "karsis.lock"), []byte(b.String()), 0o644)
}
