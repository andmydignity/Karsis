package c17

import _ "embed"

// BridgesHeader contains C declarations for <fs>, <net>, and <metal> stdlib bridges.
//
//go:embed runtime/karsis_bridges.h
var BridgesHeader string

// BridgesSource contains C implementations for <fs> and <net> hosted bridges.
//
//go:embed runtime/karsis_bridges.c
var BridgesSource string
