package c17

import (
	_ "embed"
	"runtime"
	"strings"
)

// RuntimeCTx8664 returns the x86_64 constant-time assembly core.
//
//go:embed runtime/karsis_ct_x86_64.S
var RuntimeCTx8664 string

// RuntimeCTAArch64 returns the aarch64 constant-time assembly core.
//
//go:embed runtime/karsis_ct_aarch64.S
var RuntimeCTAArch64 string

// RuntimeCTRISCV64 returns the riscv64 constant-time assembly core.
//
//go:embed runtime/karsis_ct_riscv64.S
var RuntimeCTRISCV64 string

// RuntimeCTForTarget selects the constant-time assembly file matching a target triple.
func RuntimeCTForTarget(triple string) (filename, content string) {
	t := strings.ToLower(triple)
	if t == "" {
		if runtime.GOARCH == "arm64" {
			return "karsis_ct_aarch64.S", RuntimeCTAArch64
		}
		if runtime.GOARCH == "riscv64" {
			return "karsis_ct_riscv64.S", RuntimeCTRISCV64
		}
		return "karsis_ct_x86_64.S", RuntimeCTx8664
	}
	switch {
	case strings.HasPrefix(t, "aarch64"), strings.HasPrefix(t, "arm64"):
		return "karsis_ct_aarch64.S", RuntimeCTAArch64
	case strings.HasPrefix(t, "riscv64"), strings.HasPrefix(t, "riscv"):
		return "karsis_ct_riscv64.S", RuntimeCTRISCV64
	default:
		return "karsis_ct_x86_64.S", RuntimeCTx8664
	}
}

func isX86Target(triple string) bool {
	t := strings.ToLower(triple)
	if t == "" {
		return runtime.GOARCH == "amd64" || runtime.GOARCH == "386"
	}
	return strings.HasPrefix(t, "x86_64") || strings.HasPrefix(t, "amd64")
}

// RuntimeHeader returns karsis_runtime.h content.
//
//go:embed runtime/karsis_runtime.h
var RuntimeHeader string

// RuntimeSource returns karsis_runtime.c content (including karsis_bridges.c).
var RuntimeSource string

//go:embed runtime/karsis_runtime.c
var runtimeSourceCore string

func init() {
	RuntimeSource = strings.Replace(runtimeSourceCore, "/* @KARSIS_BRIDGES_C@ */", BridgesSource, 1)
}

//go:embed runtime/karsis_selftest.c
var runtimeSelfTest string

//go:embed runtime/karsis_lib_trailer.h
var runtimeLibTrailer string

//go:embed runtime/karsis_templates.c
var runtimeTemplatesRaw string

var runtimeTemplates = func() map[string]string {
	m := make(map[string]string)
	var name string
	var buf strings.Builder
	for _, line := range strings.SplitAfter(runtimeTemplatesRaw, "\n") {
		if strings.HasPrefix(line, "/* ===== ") && strings.Contains(line, " ===== */") {
			if name != "" {
				m[name] = buf.String()
				buf.Reset()
			}
			name = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(line), "/* ===== "), " ===== */")
			continue
		}
		buf.WriteString(line)
	}
	if name != "" {
		m[name] = buf.String()
	}
	return m
}()
