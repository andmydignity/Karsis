package compiler_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"karsis/compiler"
	"karsis/diag"
	"karsis/internal/testkit"
)

func writeFile(t *testing.T, root, rel, content string) string {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(full), err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
	return full
}

func sha256Pkg(files map[string]string) string {
	// Sort by relative path to match compiler.hashPackage.
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	h := sha256.New()
	for _, rel := range keys {
		b := []byte(files[rel])
		fmt.Fprintf(h, "%s\x00%d\x00", rel, len(b))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func TestParseKarsisMod(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		m, found, err := compiler.ParseKarsisMod(t.TempDir())
		if err != nil || found || m.Name != "" {
			t.Fatalf("expected missing mod (found=false, err=nil), got m=%+v found=%v err=%v", m, found, err)
		}
	})

	t.Run("valid", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "karsis.mod", "# comment\n\nname = \"my_app\"\nkarsis = \"1.0\"\nrequire crypto v0.1.0\nrequire net v2.3.4\n")
		m, found, err := compiler.ParseKarsisMod(dir)
		if err != nil || !found {
			t.Fatalf("expected valid mod, got found=%v err=%v", found, err)
		}
		if m.Name != "my_app" || m.Version != "1.0" {
			t.Fatalf("unexpected header: %+v", m)
		}
		if m.Requires["crypto"] != "v0.1.0" || m.Requires["net"] != "v2.3.4" {
			t.Fatalf("unexpected requires: %+v", m.Requires)
		}
	})

	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"dup_name", "name = \"a\"\nname = \"b\"\n", "duplicate 'name'"},
		{"dup_karsis", "karsis = \"1.0\"\nkarsis = \"2.0\"\n", "duplicate 'karsis'"},
		{"dup_require", "require foo v1\nrequire foo v2\n", "duplicate require"},
		{"unquoted", "name = my_app\n", "double-quoted"},
		{"invalid_ident", "name = \"123bad\"\n", "invalid package name"},
		{"unknown_kv", "edition = \"2025\"\n", "unknown directive"},
		{"unknown_line", "bogus\n", "unknown directive"},
		{"malformed_require", "require onlyname\n", "malformed require"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, "karsis.mod", tc.content)
			_, _, err := compiler.ParseKarsisMod(dir)
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.want)) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestVerifyLockfile(t *testing.T) {
	t.Run("clean_project", func(t *testing.T) {
		if err := compiler.VerifyLockfile(t.TempDir(), nil); err != nil {
			t.Fatalf("expected clean project ok, got %v", err)
		}
	})

	pkgSrc := "package foo\npublic i32 val() { return 7 }\n"
	pkgHash := sha256Pkg(map[string]string{"foo.krs": pkgSrc})

	t.Run("valid_vendored_sha256", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "deps/foo/foo.krs", pkgSrc)
		writeFile(t, dir, "karsis.lock", fmt.Sprintf("foo v1.0.0 sha256:%s\n", pkgHash))
		if err := compiler.VerifyLockfile(dir, map[string]string{"foo": "v1.0.0"}); err != nil {
			t.Fatalf("expected valid lockfile ok, got %v", err)
		}
	})

	t.Run("tampered_sha256", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "deps/foo/foo.krs", "package foo\npublic i32 val() { return 999 }\n")
		writeFile(t, dir, "karsis.lock", fmt.Sprintf("foo v1.0.0 sha256:%s\n", pkgHash))
		if err := compiler.VerifyLockfile(dir, map[string]string{"foo": "v1.0.0"}); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
			t.Fatalf("expected SHA-256 mismatch, got %v", err)
		}
	})

	t.Run("missing_lockfile_nonempty_libs", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "deps/foo/foo.krs", pkgSrc)
		if err := compiler.VerifyLockfile(dir, nil); err == nil || !strings.Contains(err.Error(), "karsis.lock is missing") {
			t.Fatalf("expected missing lockfile error, got %v", err)
		}
	})

	t.Run("symlink_prohibited_top", func(t *testing.T) {
		dir := t.TempDir()
		target := t.TempDir()
		writeFile(t, target, "foo.krs", pkgSrc)
		libsDir := filepath.Join(dir, "deps")
		if err := os.MkdirAll(libsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(libsDir, "foo")); err != nil {
			t.Skipf("symlink unsupported: %v", err)
		}
		if err := compiler.VerifyLockfile(dir, nil); err == nil || !strings.Contains(strings.ToLower(err.Error()), "symlink prohibited") {
			t.Fatalf("expected symlink prohibited error, got %v", err)
		}
	})

	t.Run("symlink_prohibited_nested", func(t *testing.T) {
		dir := t.TempDir()
		extFile := writeFile(t, t.TempDir(), "evil.krs", pkgSrc)
		writeFile(t, dir, "deps/foo/foo.krs", pkgSrc)
		if err := os.Symlink(extFile, filepath.Join(dir, "deps", "foo", "link.krs")); err != nil {
			t.Skipf("symlink unsupported: %v", err)
		}
		writeFile(t, dir, "karsis.lock", fmt.Sprintf("foo v1.0.0 sha256:%s\n", pkgHash))
		if err := compiler.VerifyLockfile(dir, nil); err == nil || !strings.Contains(strings.ToLower(err.Error()), "symlink prohibited") {
			t.Fatalf("expected nested symlink prohibited error, got %v", err)
		}
	})

	t.Run("version_mismatch", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "deps/foo/foo.krs", pkgSrc)
		writeFile(t, dir, "karsis.lock", fmt.Sprintf("foo v1.0.0 sha256:%s\n", pkgHash))
		if err := compiler.VerifyLockfile(dir, map[string]string{"foo": "v2.0.0"}); err == nil || !strings.Contains(err.Error(), "does not match") {
			t.Fatalf("expected version mismatch error, got %v", err)
		}
	})

	t.Run("malformed_lockfile_line", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "deps/foo/foo.krs", pkgSrc)
		writeFile(t, dir, "karsis.lock", "foo v1.0.0 notasha\n")
		if err := compiler.VerifyLockfile(dir, nil); err == nil || !strings.Contains(err.Error(), "malformed line") {
			t.Fatalf("expected malformed line error, got %v", err)
		}
	})

	t.Run("lock_entry_missing_from_libs", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "karsis.lock", fmt.Sprintf("foo v1.0.0 sha256:%s\n", pkgHash))
		if err := compiler.VerifyLockfile(dir, nil); err == nil || !strings.Contains(err.Error(), "missing from deps/") {
			t.Fatalf("expected lock entry missing from libs error, got %v", err)
		}
	})

	t.Run("require_missing_from_libs", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "karsis.lock", "")
		if err := compiler.VerifyLockfile(dir, map[string]string{"foo": "v1.0.0"}); err == nil || !strings.Contains(err.Error(), `require "foo" is missing from deps/`) {
			t.Fatalf("expected require missing from libs error, got %v", err)
		}
	})

	t.Run("vendored_dir_missing_from_lock", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "deps/foo/foo.krs", pkgSrc)
		writeFile(t, dir, "karsis.lock", "")
		if err := compiler.VerifyLockfile(dir, nil); err == nil || !strings.Contains(err.Error(), "not found in karsis.lock") {
			t.Fatalf("expected vendored package not found in lock error, got %v", err)
		}
	})

	t.Run("requires_with_empty_libs_missing_lock", func(t *testing.T) {
		dir := t.TempDir()
		if err := compiler.VerifyLockfile(dir, map[string]string{"foo": "v1.0.0"}); err == nil || !strings.Contains(err.Error(), "karsis.lock is missing") {
			t.Fatalf("expected missing lockfile error with requires, got %v", err)
		}
	})

	t.Run("case_insensitive_sha256", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "deps/foo/foo.krs", pkgSrc)
		writeFile(t, dir, "karsis.lock", fmt.Sprintf("foo v1.0.0 sha256:%s\n", strings.ToUpper(pkgHash)))
		if err := compiler.VerifyLockfile(dir, map[string]string{"foo": "v1.0.0"}); err != nil {
			t.Fatalf("expected case-insensitive SHA-256 match, got %v", err)
		}
	})
}

func TestPackageBoundaries(t *testing.T) {
	t.Run("ambiguous_import", func(t *testing.T) {
		depSrc := "package dup\npublic i32 x() { return 1 }\n"
		depHash := sha256Pkg(map[string]string{"dup.krs": depSrc})
		testkit.CheckMultiErr(t, map[string]string{
			"main.krs":     "import dup\nvoid main() { _ = dup.x() }\n",
			"dup/dup.krs":  depSrc,
			"deps/dup/dup.krs":  depSrc,
			"karsis.lock":              fmt.Sprintf("dup v1.0.0 sha256:%s\n", depHash),
		}, []testkit.Opt{testkit.Mode("app")}, "ambiguous import")
	})

	t.Run("circular_import", func(t *testing.T) {
		testkit.CheckMultiErr(t, map[string]string{
			"main.krs": "import a\nvoid main() {}\n",
			"a/a.krs":  "package a\nimport b\npublic i32 fa() { return b.fb() }\n",
			"b/b.krs":  "package b\nimport a\npublic i32 fb() { return a.fa() }\n",
		}, []testkit.Opt{testkit.Mode("app")}, "circular package import")
	})

	t.Run("krs_importing_krx_prohibited", func(t *testing.T) {
		testkit.CheckMultiErr(t, map[string]string{
			"main.krs":    "import ext\nvoid main() { _ = ext.f() }\n",
			"ext/ext.krx": "package ext\npublic i32 f() { return 1 }\n",
		}, []testkit.Opt{testkit.Mode("app")}, "cannot import karex (.krx)")
	})

	t.Run("mixed_krs_krx_same_dir", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "a.krs", "void main() {}\n")
		writeFile(t, dir, "b.krx", "void helper() {}\n")
		_, _, err := compiler.ListPackageFiles(dir, false)
		if err == nil || !strings.Contains(err.Error(), "cannot mix .krs and .krx") {
			t.Fatalf("expected mixed ext error, got %v", err)
		}
	})
}

func TestOptionAndTargetValidation(t *testing.T) {
	src := "void main() {}\n"

	// Unsupported target triples for c17 backend.
	for _, triple := range []string{"mips64-linux-gnu", "sparc64-linux-gnu"} {
		t.Run("reject_target_"+triple, func(t *testing.T) {
			testkit.CheckErrOpts(t, src, []testkit.Opt{testkit.Target(triple)}, "unsupported target triple")
		})
	}

	t.Run("reject_verifier_smt", func(t *testing.T) {
		testkit.CheckErrOpts(t, src, []testkit.Opt{testkit.Verifier("smt")}, "not implemented")
	})

	t.Run("reject_invalid_mode", func(t *testing.T) {
		testkit.CheckErrOpts(t, src, []testkit.Opt{testkit.Mode("wasm")}, "invalid --mode")
	})

	in := writeFile(t, t.TempDir(), "main.krs", src)
	baseOpts := func() compiler.Options {
		return compiler.Options{
			Input:       in,
			Mode:        "single",
			BackendName: "c17",
			OutDir:      t.TempDir(),
			Target:      "x86_64-linux-gnu",
			Verifier:    "vra",
			PointerTags: "none",
			MaxStreams:  16,
			MaxCPUs:     4,
			MaxFDs:      64,
			EmitOnly:    true,
		}
	}

	t.Run("reject_zero_max_streams", func(t *testing.T) {
		o := baseOpts()
		o.MaxStreams = 0
		if _, err := compiler.Run(o); err == nil || !strings.Contains(err.Error(), "--max-streams") {
			t.Fatalf("expected --max-streams error, got %v", err)
		}
	})

	t.Run("reject_invalid_verifier", func(t *testing.T) {
		o := baseOpts()
		o.Verifier = "bogus"
		if _, err := compiler.Run(o); err == nil || !strings.Contains(err.Error(), "invalid --verifier") {
			t.Fatalf("expected invalid --verifier error, got %v", err)
		}
	})

	t.Run("reject_invalid_pointer_tags", func(t *testing.T) {
		o := baseOpts()
		o.PointerTags = "pauth"
		if _, err := compiler.Run(o); err == nil || !strings.Contains(err.Error(), "invalid --pointer-tags") {
			t.Fatalf("expected invalid --pointer-tags error, got %v", err)
		}
	})

	t.Run("reject_zero_max_cpus", func(t *testing.T) {
		o := baseOpts()
		o.MaxCPUs = 0
		if _, err := compiler.Run(o); err == nil || !strings.Contains(err.Error(), "--max-cpus") {
			t.Fatalf("expected --max-cpus error, got %v", err)
		}
	})

	t.Run("reject_zero_max_fds", func(t *testing.T) {
		o := baseOpts()
		o.MaxFDs = 0
		if _, err := compiler.Run(o); err == nil || !strings.Contains(err.Error(), "--max-fds") {
			t.Fatalf("expected --max-fds error, got %v", err)
		}
	})

	t.Run("reject_invalid_lib_name", func(t *testing.T) {
		o := baseOpts()
		o.LibName = "123bad"
		if _, err := compiler.Run(o); err == nil || !strings.Contains(err.Error(), "invalid --lib-name") {
			t.Fatalf("expected invalid --lib-name error, got %v", err)
		}
	})

	t.Run("lib_mode_without_mod", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "lib.krs", "package mylib\npublic i32 val() { return 1 }\n")
		o := baseOpts()
		o.Input = dir
		o.Mode = "lib"
		if _, err := compiler.Run(o); err == nil || !strings.Contains(err.Error(), "requires karsis.mod") {
			t.Fatalf("expected missing karsis.mod error, got %v", err)
		}
	})

	t.Run("lib_mode_without_name", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "karsis.mod", "karsis = \"1.0\"\n")
		writeFile(t, dir, "lib.krs", "package mylib\npublic i32 val() { return 1 }\n")
		o := baseOpts()
		o.Input = dir
		o.Mode = "lib"
		if _, err := compiler.Run(o); err == nil || !strings.Contains(err.Error(), "requires karsis.mod") {
			t.Fatalf("expected missing name directive error, got %v", err)
		}
	})

	t.Run("lib_mode_valid_mangle_prefix", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "karsis.mod", "name = \"mylib\"\nkarsis = \"1.0\"\n")
		writeFile(t, dir, "lib.krs", "package mylib\npublic i32 val() { return 1 }\n")
		o := baseOpts()
		o.Input = dir
		o.Mode = "lib"
		res, err := compiler.Run(o)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(res.IRPrograms) != 1 || res.IRPrograms[0].LibPrefix != "5mylib" {
			t.Fatalf("expected LibPrefix='5mylib', got %+v", res.IRPrograms)
		}
	})

	t.Run("single_auto_promotes_to_app", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "main.krs", "void main() {}\n")
		o := baseOpts()
		o.Input = dir
		o.Mode = "single"
		res, err := compiler.Run(o)
		if err != nil {
			t.Fatalf("unexpected error on auto-promoted app: %v", err)
		}
		if res.PkgCount != 1 {
			t.Fatalf("expected PkgCount=1 for auto-promoted app, got %d", res.PkgCount)
		}
	})

	t.Run("mismatched_package_decls", func(t *testing.T) {
		testkit.CheckMultiErr(t, map[string]string{
			"a.krs": "package alpha\nvoid main() {}\n",
			"b.krs": "package beta\nvoid helper() {}\n",
		}, []testkit.Opt{testkit.Mode("app")}, "mismatched package names")
	})

	t.Run("missing_import_dir", func(t *testing.T) {
		testkit.CheckMultiErr(t, map[string]string{
			"main.krs": "import missing_pkg\nvoid main() {}\n",
		}, []testkit.Opt{testkit.Mode("app")}, "cannot locate imported package")
	})

	t.Run("krx_rejected_in_metal", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "ext.krx", "void main() {}\n")
		if _, _, err := compiler.ListPackageFiles(dir, true); err == nil || !strings.Contains(err.Error(), ".krx Karex files are ill-formed in --metal mode") {
			t.Fatalf("expected .krx metal rejection, got %v", err)
		}
	})

	t.Run("empty_dir_rejected", func(t *testing.T) {
		dir := t.TempDir()
		if _, _, err := compiler.ListPackageFiles(dir, false); err == nil || !strings.Contains(err.Error(), "no .krs or .krx source files found") {
			t.Fatalf("expected empty dir error, got %v", err)
		}
	})

	t.Run("parse_files_wrapper", func(t *testing.T) {
		dir := t.TempDir()
		f := writeFile(t, dir, "ok.krs", "struct Point { i32 x; i32 y }\nvoid main() { _ = Point{1, 2} }\n")
		asts, err := compiler.ParseFiles([]string{f})
		if err != nil {
			t.Fatalf("unexpected ParseFiles error: %v", err)
		}
		if len(asts) != 1 || len(asts[0].Decls) != 2 {
			t.Fatalf("unexpected ParseFiles result: %+v", asts)
		}
	})
}

func TestDiagBagPopulation(t *testing.T) {
	cases := []struct {
		name string
		src  string
		cat  string
	}{
		{"lex", "void main() { i32 x = @ }\n", "lexer"},
		{"syntax", "void main() { i32 x = }\n", "syntax"},
		{"type", "void main() { i32 x = true }\n", "type"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := testkit.RunSingle(t, tc.src)
			if err == nil {
				t.Fatalf("expected error for %s case", tc.name)
			}
			if res == nil || !res.DiagBag.HasErrors() {
				t.Fatalf("expected populated DiagBag with errors, got res=%v err=%v", res, err)
			}
			found := false
			for _, d := range res.DiagBag.Items {
				if d.Severity == diag.Error && d.Category == tc.cat {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("expected diagnostic with Severity=Error Category=%q, got %+v", tc.cat, res.DiagBag.Items)
			}
		})
	}
}

func TestHierarchicalNestedPackages(t *testing.T) {
	res := testkit.CheckMultiOK(t, map[string]string{
		"main.krs":        "import \"a/util\" as au\nimport \"b/util\" as bu\nvoid main() { _ = au.val()\n _ = bu.val() }\n",
		"a/util/util.krs": "package util\npublic i32 val() { return 10 }\n",
		"b/util/util.krs": "package util\npublic i32 val() { return 20 }\n",
	}, testkit.Mode("app"))

	want := map[string]bool{
		"include/karsis/a/util.h": false,
		"include/karsis/b/util.h": false,
		"src/karsis/a/util.c":     false,
		"src/karsis/b/util.c":     false,
	}
	var got []string
	for _, f := range res.Artifacts.Files {
		rel := filepath.ToSlash(f.RelPath)
		got = append(got, rel)
		if _, ok := want[rel]; ok {
			want[rel] = true
		}
	}
	for rel, ok := range want {
		if !ok {
			t.Fatalf("missing expected artifact %q (got: %v)", rel, got)
		}
	}
}

func TestCompilerExtraPaths(t *testing.T) {
	src := "void main() {}\n"

	t.Run("missing_input", func(t *testing.T) {
		_, err := compiler.Run(compiler.Options{
			Input:       filepath.Join(t.TempDir(), "does_not_exist.krs"),
			Mode:        "single",
			Verifier:    "vra",
			PointerTags: "none",
			MaxStreams:  1,
			MaxCPUs:     1,
			MaxFDs:      1,
		})
		if err == nil {
			t.Fatal("expected error for missing input")
		}
	})

	t.Run("unknown_backend", func(t *testing.T) {
		in := writeFile(t, t.TempDir(), "main.krs", src)
		_, err := compiler.Run(compiler.Options{
			Input:       in,
			Mode:        "single",
			BackendName: "nonexistent",
			Verifier:    "vra",
			PointerTags: "none",
			MaxStreams:  1,
			MaxCPUs:     1,
			MaxFDs:      1,
		})
		if err == nil {
			t.Fatal("expected error for unknown backend")
		}
	})

	t.Run("default_backend_and_outdir_single", func(t *testing.T) {
		in := writeFile(t, t.TempDir(), "main.krs", "void main() { secret ui32 s = secret(ui32(1)); _ = s }\n")
		res, err := compiler.Run(compiler.Options{
			Input:       in,
			Mode:        "single",
			Target:      "x86_64-linux-gnu",
			Verifier:    "vra",
			PointerTags: "none",
			MaxStreams:  1,
			MaxCPUs:     1,
			MaxFDs:      1,
			EmitOnly:    true,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v (diags=%+v)", err, res.DiagBag.Items)
		}
		if !res.HasSecret {
			t.Fatal("expected HasSecret=true")
		}
		if res.OutDir == "" {
			t.Fatal("expected non-empty default OutDir")
		}
	})

	t.Run("ts_backend_build_bin_unsupported", func(t *testing.T) {
		in := writeFile(t, t.TempDir(), "main.krs", src)
		_, err := compiler.Run(compiler.Options{
			Input:       in,
			Mode:        "single",
			BackendName: "ts",
			OutDir:      t.TempDir(),
			BuildBin:    filepath.Join(t.TempDir(), "out"),
			EmitOnly:    false,
			Target:      "x86_64-linux-gnu",
			Verifier:    "vra",
			PointerTags: "none",
			MaxStreams:  1,
			MaxCPUs:     1,
			MaxFDs:      1,
		})
		if err == nil || !strings.Contains(err.Error(), "does not support building a native binary") {
			t.Fatalf("expected unsupported toolchain error, got %v", err)
		}
	})

	t.Run("app_mode_with_mod_name_and_local_import", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "karsis.mod", "name = \"myapp\"\nkarsis = \"1.0\"\n")
		writeFile(t, dir, "main.krs", "import helper\nvoid main() { _ = helper.one() }\n")
		writeFile(t, dir, "helper/helper.krs", "package helper\npublic i32 one() { return 1 }\n")
		res, err := compiler.Run(compiler.Options{
			Input:       dir,
			Mode:        "app",
			BackendName: "c17",
			Target:      "x86_64-linux-gnu",
			Verifier:    "vra",
			PointerTags: "none",
			MaxStreams:  1,
			MaxCPUs:     1,
			MaxFDs:      1,
			EmitOnly:    true,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.PkgCount != 2 || res.OutDir != filepath.Join(dir, "build") {
			t.Fatalf("unexpected result: PkgCount=%d OutDir=%q", res.PkgCount, res.OutDir)
		}
	})

	t.Run("app_mode_bad_mod_and_diag_err", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, dir, "karsis.mod", "bogus\n")
		writeFile(t, dir, "main.krs", src)
		_, err := compiler.Run(compiler.Options{
			Input:       dir,
			Mode:        "app",
			BackendName: "c17",
			OutDir:      t.TempDir(),
			Target:      "x86_64-linux-gnu",
			Verifier:    "vra",
			PointerTags: "none",
			MaxStreams:  1,
			MaxCPUs:     1,
			MaxFDs:      1,
			EmitOnly:    true,
		})
		if err == nil {
			t.Fatal("expected karsis.mod parse error")
		}

		dir2 := t.TempDir()
		writeFile(t, dir2, "main.krs", "void main() { i32 x = true }\n")
		res2, err2 := compiler.Run(compiler.Options{
			Input:       dir2,
			Mode:        "app",
			BackendName: "c17",
			OutDir:      t.TempDir(),
			Target:      "x86_64-linux-gnu",
			Verifier:    "vra",
			PointerTags: "none",
			MaxStreams:  1,
			MaxCPUs:     1,
			MaxFDs:      1,
			EmitOnly:    true,
		})
		if err2 == nil || res2 == nil || !res2.DiagBag.HasErrors() {
			t.Fatalf("expected diag error in app mode, got res=%v err=%v", res2, err2)
		}
	})

	t.Run("write_artifacts_error", func(t *testing.T) {
		blocker := writeFile(t, t.TempDir(), "file", "x")
		_, err := compiler.Run(compiler.Options{
			Input:       writeFile(t, t.TempDir(), "main.krs", src),
			Mode:        "single",
			BackendName: "c17",
			OutDir:      blocker,
			Target:      "x86_64-linux-gnu",
			Verifier:    "vra",
			PointerTags: "none",
			MaxStreams:  1,
			MaxCPUs:     1,
			MaxFDs:      1,
			EmitOnly:    true,
		})
		if err == nil {
			t.Fatal("expected WriteArtifacts error when OutDir is a file")
		}
	})

	t.Run("lockfile_ignores_non_source_files", func(t *testing.T) {
		dir := t.TempDir()
		pkgSrc := "package foo\npublic i32 val() { return 7 }\n"
		pkgHash := sha256Pkg(map[string]string{"foo.krs": pkgSrc})
		writeFile(t, dir, "deps/foo/foo.krs", pkgSrc)
		writeFile(t, dir, "deps/foo/README.md", "ignored")
		writeFile(t, dir, "karsis.lock", fmt.Sprintf("foo v1.0.0 sha256:%s\n", pkgHash))
		if err := compiler.VerifyLockfile(dir, map[string]string{"foo": "v1.0.0"}); err != nil {
			t.Fatalf("expected non-source file to be ignored, got %v", err)
		}
	})

	t.Run("app_mode_file_input_libname_and_lockfile_error", func(t *testing.T) {
		dir := t.TempDir()
		mainFile := writeFile(t, dir, "main.krs", src)
		res, err := compiler.Run(compiler.Options{
			Input:       mainFile,
			Mode:        "app",
			LibName:     "mylib",
			BackendName: "c17",
			OutDir:      t.TempDir(),
			Target:      "x86_64-linux-gnu",
			Verifier:    "vra",
			PointerTags: "none",
			MaxStreams:  1,
			MaxCPUs:     1,
			MaxFDs:      1,
			EmitOnly:    true,
		})
		if err != nil || res == nil {
			t.Fatalf("expected app mode with file input + LibName to succeed, got res=%v err=%v", res, err)
		}

		// Lockfile mismatch fails Run in app mode.
		dirBad := t.TempDir()
		writeFile(t, dirBad, "main.krs", src)
		writeFile(t, dirBad, "deps/foo/foo.krs", "package foo\npublic i32 v() { return 1 }\n")
		writeFile(t, dirBad, "karsis.lock", "foo v1.0.0 sha256:0000\n")
		if _, err := compiler.Run(compiler.Options{
			Input:       dirBad,
			Mode:        "app",
			BackendName: "c17",
			OutDir:      t.TempDir(),
			Target:      "x86_64-linux-gnu",
			Verifier:    "vra",
			PointerTags: "none",
			MaxStreams:  1,
			MaxCPUs:     1,
			MaxFDs:      1,
			EmitOnly:    true,
		}); err == nil {
			t.Fatal("expected VerifyLockfile error in Run")
		}

		// ParseFiles with nil diag.Bag reports error to stderr.
		badFile := writeFile(t, t.TempDir(), "bad.krs", "void main() { @ }\n")
		if _, err := compiler.ParseFiles([]string{badFile}); err == nil {
			t.Fatal("expected ParseFiles lex error")
		}
	})
}
