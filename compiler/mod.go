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

// VerifyLockfile checks vendored packages in deps/ against karsis.lock.
func VerifyLockfile(projectRoot string, requires map[string]string) error {
	libsDir := filepath.Join(projectRoot, "deps")
	var pkgDirs []string
	entries, err := os.ReadDir(libsDir)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
	} else {
		for _, e := range entries {
			if e.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("error: symlink prohibited at deps/%s", e.Name())
			}
			if e.IsDir() {
				pkgDirs = append(pkgDirs, e.Name())
			}
		}
	}
	lockPath := filepath.Join(projectRoot, "karsis.lock")
	data, lockErr := os.ReadFile(lockPath)
	if len(pkgDirs) == 0 && lockErr != nil && len(requires) == 0 {
		return nil
	}
	if lockErr != nil {
		return fmt.Errorf("error: deps/ is non-empty or karsis.mod has requires, but karsis.lock is missing")
	}
	locked, err := parseLockfile(data, requires)
	if err != nil {
		return err
	}
	presentPkgs := make(map[string]bool, len(pkgDirs))
	for _, pkg := range pkgDirs {
		presentPkgs[pkg] = true
	}
	for pkg := range locked {
		if !presentPkgs[pkg] {
			return fmt.Errorf("error: karsis.lock entry %q is missing from deps/", pkg)
		}
	}
	for pkg := range requires {
		if !presentPkgs[pkg] {
			return fmt.Errorf("error: karsis.mod require %q is missing from deps/", pkg)
		}
	}
	for _, pkg := range pkgDirs {
		expected, ok := locked[pkg]
		if !ok {
			return fmt.Errorf("error: vendored package %q not found in karsis.lock", pkg)
		}
		got, err := hashPackage(filepath.Join(libsDir, pkg), pkg)
		if err != nil {
			return err
		}
		if !strings.EqualFold(got, expected) {
			return fmt.Errorf("error: karsis.lock SHA-256 mismatch for %q (expected %s, got %s)", pkg, expected, got)
		}
	}
	return nil
}
