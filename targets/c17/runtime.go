package c17

import (
	_ "embed"
	"strings"
)

// RuntimeCTx8664 returns the normative ~12-symbol x86_64 constant-time assembly core (Annex A(2)).
//
//go:embed runtime/karsis_ct_x86_64.S
var RuntimeCTx8664 string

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
