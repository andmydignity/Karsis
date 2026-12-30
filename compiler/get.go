package compiler

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// GetOptions configures optional behavior for GetPackage.
type GetOptions struct {
	// RepoURL overrides the default "https://<module>.git" clone URL (useful for mirrors/tests).
	RepoURL string
}

// GetPackage fetches a Go-style remote module (e.g. "github.com/user/repo@v0.1.0")
// into projectRoot/deps/<module>, strips .git, and updates karsis.mod and karsis.lock.
func GetPackage(projectRoot, spec string, opts ...GetOptions) (LockEntry, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return LockEntry{}, fmt.Errorf("error: git is required for 'karsis get' but was not found in PATH")
	}
	if strings.HasPrefix(spec, "-") {
		return LockEntry{}, fmt.Errorf("error: invalid module spec %q", spec)
	}
	modPath, reqVer := splitModSpec(spec)
	if !isValidModulePath(modPath) {
		return LockEntry{}, fmt.Errorf("error: invalid module path %q", modPath)
	}
	if !strings.Contains(modPath, "/") {
		return LockEntry{}, fmt.Errorf("error: remote module path %q must include host/owner/repo", modPath)
	}
	if strings.Contains(spec, "@") && reqVer == "" {
		return LockEntry{}, fmt.Errorf("error: empty version ref in module spec %q", spec)
	}
	if reqVer != "" && !isValidVersionRef(reqVer) {
		return LockEntry{}, fmt.Errorf("error: invalid version ref %q", reqVer)
	}

	m, found, err := ParseKarsisMod(projectRoot)
	if err != nil {
		return LockEntry{}, err
	}
	if !found {
		return LockEntry{}, fmt.Errorf("error: no karsis.mod found in %s (create one first)", projectRoot)
	}
	if m.Requires == nil {
		m.Requires = make(map[string]string)
	}
	for other := range m.Requires {
		if other == modPath {
			continue
		}
		if strings.HasPrefix(other, modPath+"/") {
			return LockEntry{}, fmt.Errorf("error: module path %q overlaps existing required nested module %q", modPath, other)
		}
		if strings.HasPrefix(modPath, other+"/") {
			return LockEntry{}, fmt.Errorf("error: module path %q is nested inside existing required module %q", modPath, other)
		}
	}

	repoURL := "https://" + modPath + ".git"
	if len(opts) > 0 && opts[0].RepoURL != "" {
		repoURL = opts[0].RepoURL
	}

	tmpDir, err := os.MkdirTemp("", "karsis-get-*")
	if err != nil {
		return LockEntry{}, err
	}
	defer os.RemoveAll(tmpDir)

	cloneDir := filepath.Join(tmpDir, "repo")
	if err := gitClone(repoURL, cloneDir, reqVer); err != nil {
		return LockEntry{}, err
	}

	resolvedVer := reqVer
	if resolvedVer == "" {
		out, err := gitCmd(cloneDir, "rev-parse", "--short=12", "HEAD")
		if err != nil {
			return LockEntry{}, fmt.Errorf("error: resolve HEAD commit for %q: %w", modPath, err)
		}
		resolvedVer = strings.TrimSpace(out)
	}

	// Remove .git so vendored deps/ stays clean and contains no nested repo.
	if err := os.RemoveAll(filepath.Join(cloneDir, ".git")); err != nil {
		return LockEntry{}, err
	}

	destDir := filepath.Join(projectRoot, "deps", filepath.FromSlash(modPath))
	if err := checkNoSymlinkComponents(projectRoot, "deps/"+modPath); err != nil {
		return LockEntry{}, err
	}
	parentDir := filepath.Dir(destDir)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return LockEntry{}, err
	}
	stageDir, err := os.MkdirTemp(parentDir, ".karsis-stage-*")
	if err != nil {
		return LockEntry{}, err
	}
	var (
		installed  bool
		finalized  bool
		hadPrev    bool
		bakParent  string
		bakDir     string
		modFile    = filepath.Join(projectRoot, "karsis.mod")
		prevMod    []byte
		hadPrevMod bool
		modWritten bool
	)
	defer func() {
		if !finalized && modWritten {
			if hadPrevMod {
				_ = writeFileAtomic(modFile, prevMod, 0o644)
			} else {
				_ = os.Remove(modFile)
			}
		}
		if !installed {
			_ = os.RemoveAll(stageDir)
			return
		}
		if !finalized {
			_ = os.RemoveAll(destDir)
			if hadPrev {
				_ = os.Rename(bakDir, destDir)
			}
		}
		if bakParent != "" {
			_ = os.RemoveAll(bakParent)
		}
	}()
	if err := copyDirNoSymlinks(cloneDir, stageDir, modPath); err != nil {
		return LockEntry{}, err
	}
	if _, err := os.Lstat(destDir); err == nil {
		bakParent, err = os.MkdirTemp(parentDir, ".karsis-bak-*")
		if err != nil {
			return LockEntry{}, err
		}
		bakDir = filepath.Join(bakParent, "old")
		if err := os.Rename(destDir, bakDir); err != nil {
			_ = os.RemoveAll(bakParent)
			bakParent = ""
			return LockEntry{}, err
		}
		if err := os.Rename(stageDir, destDir); err != nil {
			_ = os.Rename(bakDir, destDir)
			_ = os.RemoveAll(bakParent)
			bakParent = ""
			return LockEntry{}, err
		}
		hadPrev = true
		installed = true
	} else if os.IsNotExist(err) {
		if err := os.Rename(stageDir, destDir); err != nil {
			return LockEntry{}, err
		}
		installed = true
	} else {
		return LockEntry{}, err
	}

	sum, err := hashPackage(destDir, modPath)
	if err != nil {
		return LockEntry{}, err
	}

	var prevModErr error
	prevMod, prevModErr = os.ReadFile(modFile)
	if prevModErr == nil {
		hadPrevMod = true
	} else if !os.IsNotExist(prevModErr) {
		return LockEntry{}, prevModErr
	}

	m.Requires[modPath] = resolvedVer
	modWritten = true
	if err := WriteKarsisMod(projectRoot, m); err != nil {
		return LockEntry{}, err
	}

	lockEntries, err := readLockEntries(projectRoot)
	if err != nil && !os.IsNotExist(err) {
		return LockEntry{}, err
	}
	entry := LockEntry{Module: modPath, Version: resolvedVer, Hash: sum}
	lockMap := make(map[string]LockEntry, len(lockEntries)+1)
	for _, e := range lockEntries {
		lockMap[e.Module] = e
	}
	lockMap[modPath] = entry

	// Rebuild lock entries matching karsis.mod requires.
	reqMods := make([]string, 0, len(m.Requires))
	for mod := range m.Requires {
		reqMods = append(reqMods, mod)
	}
	sort.Strings(reqMods)
	var next []LockEntry
	for _, mod := range reqMods {
		reqVer := m.Requires[mod]
		e, ok := lockMap[mod]
		if !ok {
			return LockEntry{}, fmt.Errorf("error: required module %q (%s) is missing from karsis.lock (run: karsis tidy)", mod, reqVer)
		}
		if e.Version != reqVer {
			return LockEntry{}, fmt.Errorf("error: karsis.lock entry %q version %q does not match karsis.mod require %q", mod, e.Version, reqVer)
		}
		next = append(next, e)
	}
	if err := WriteLockfile(projectRoot, next); err != nil {
		return LockEntry{}, err
	}
	finalized = true
	return entry, nil
}

// Tidy recomputes karsis.lock from karsis.mod and the vendored packages under deps/.
func Tidy(projectRoot string) ([]LockEntry, error) {
	m, found, err := ParseKarsisMod(projectRoot)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("error: no karsis.mod found in %s", projectRoot)
	}
	keys := make([]string, 0, len(m.Requires))
	for k := range m.Requires {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var entries []LockEntry
	for _, mod := range keys {
		ver := m.Requires[mod]
		if err := checkNoSymlinkComponents(projectRoot, "deps/"+mod); err != nil {
			return nil, err
		}
		pkgDir := filepath.Join(projectRoot, "deps", filepath.FromSlash(mod))
		if !isDir(pkgDir) {
			return nil, fmt.Errorf("error: required module %q (%s) is missing from deps/ (run: karsis get %s@%s)", mod, ver, mod, ver)
		}
		sum, err := hashPackage(pkgDir, mod)
		if err != nil {
			return nil, err
		}
		entries = append(entries, LockEntry{Module: mod, Version: ver, Hash: sum})
	}
	if err := WriteLockfile(projectRoot, entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func splitModSpec(spec string) (mod, ver string) {
	if i := strings.LastIndex(spec, "@"); i >= 0 {
		return spec[:i], spec[i+1:]
	}
	return spec, ""
}

func isValidVersionRef(ver string) bool {
	if ver == "" || strings.HasPrefix(ver, "-") || strings.HasPrefix(ver, "+") || strings.HasPrefix(ver, "/") {
		return false
	}
	if strings.HasSuffix(ver, ".") || strings.HasSuffix(ver, "/") {
		return false
	}
	if strings.Contains(ver, "..") || strings.Contains(ver, "@{") {
		return false
	}
	for i := 0; i < len(ver); i++ {
		c := ver[i]
		if c <= 0x20 || c == 0x7f || c == '\\' || c == ':' ||
			c == '^' || c == '~' || c == '?' || c == '*' || c == '[' {
			return false
		}
	}
	return true
}

func checkNoSymlinkComponents(root, relSlash string) error {
	cur := root
	for _, seg := range strings.Split(relSlash, "/") {
		if seg == "" {
			continue
		}
		cur = filepath.Join(cur, seg)
		st, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("error: symlink prohibited at %s", cur)
		}
	}
	return nil
}

func gitCmd(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s failed: %w\n%s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func gitClone(repoURL, dest, ver string) error {
	if ver == "" {
		_, err := gitCmd("", "clone", "--depth", "1", "--", repoURL, dest)
		return err
	}
	if _, err := gitCmd("", "clone", "--depth", "1", "--branch", ver, "--", repoURL, dest); err == nil {
		return nil
	}
	// Fallback for commit SHAs (not supported by --branch).
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	if _, err := gitCmd(dest, "init"); err != nil {
		return err
	}
	if _, err := gitCmd(dest, "remote", "add", "origin", "--", repoURL); err != nil {
		return err
	}
	if _, err := gitCmd(dest, "fetch", "--depth", "1", "origin", "--", ver); err != nil {
		return err
	}
	_, err := gitCmd(dest, "checkout", "FETCH_HEAD")
	return err
}

func readLockEntries(projectRoot string) ([]LockEntry, error) {
	data, err := os.ReadFile(filepath.Join(projectRoot, "karsis.lock"))
	if err != nil {
		return nil, err
	}
	var out []LockEntry
	seen := make(map[string]bool)
	for idx, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) != 3 || !strings.HasPrefix(parts[2], "sha256:") {
			return nil, fmt.Errorf("error: malformed line %d in karsis.lock: %q", idx+1, line)
		}
		if !isValidModulePath(parts[0]) {
			return nil, fmt.Errorf("error: karsis.lock line %d: invalid module path %q", idx+1, parts[0])
		}
		if !isValidVersionRef(parts[1]) {
			return nil, fmt.Errorf("error: karsis.lock line %d: invalid version ref %q", idx+1, parts[1])
		}
		if seen[parts[0]] {
			return nil, fmt.Errorf("error: karsis.lock line %d: duplicate entry for %q", idx+1, parts[0])
		}
		seen[parts[0]] = true
		out = append(out, LockEntry{
			Module:  parts[0],
			Version: parts[1],
			Hash:    strings.TrimPrefix(parts[2], "sha256:"),
		})
	}
	return out, nil
}

func copyDirNoSymlinks(src, dst, modPath string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("error: symlink prohibited inside fetched module %q: %s", modPath, p)
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if d.IsDir() && rel != "." && d.Name() == ".git" {
			return filepath.SkipDir
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}
