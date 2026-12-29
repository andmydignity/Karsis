package ts

import _ "embed"

// RuntimeTS is the minimal TypeScript runtime emitted alongside generated TS code.
//
//go:embed runtime/karsis_runtime.ts
var RuntimeTS string
