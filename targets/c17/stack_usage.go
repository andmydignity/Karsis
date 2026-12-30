package c17

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// StackFrame holds one GCC -fstack-usage entry.
type StackFrame struct {
	Bytes   int64
	Dynamic bool
}

// ParseStackUsage parses GCC -fstack-usage (.su) text into func -> StackFrame.
func ParseStackUsage(suText string) map[string]StackFrame {
	frames := make(map[string]StackFrame)
	for _, line := range strings.Split(suText, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			continue
		}
		loc := parts[0]
		colon := strings.LastIndexByte(loc, ':')
		if colon < 0 || colon+1 >= len(loc) {
			continue
		}
		name := strings.TrimSpace(loc[colon+1:])
		bytes, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		if err != nil {
			continue
		}
		kind := strings.TrimSpace(parts[2])
		dyn := strings.Contains(kind, "dynamic") && !strings.Contains(kind, "bounded")
		if prev, ok := frames[name]; !ok {
			frames[name] = StackFrame{Bytes: bytes, Dynamic: dyn}
		} else {
			if bytes > prev.Bytes {
				prev.Bytes = bytes
			}
			prev.Dynamic = prev.Dynamic || dyn
			frames[name] = prev
		}
	}
	return frames
}

var (
	cFuncDefRe = regexp.MustCompile(`(?m)^(?:static\s+|inline\s+|KARSIS_NOIPA\s+)*(?:const\s+)?[A-Za-z_][A-Za-z0-9_*\s]*\b([A-Za-z_][A-Za-z0-9_]*)\s*\([^;]*\)\s*\{`)
	cCallRe    = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
)

// matchCBody scans a C function body starting at the opening '{', skipping string
// literals, character literals, and // or /* */ comments during brace matching.
// It returns the comment/literal-stripped body text so regex call extraction
// does not mistake text inside literals or comments for calls.
func matchCBody(cSrc string, open int) string {
	var clean strings.Builder
	depth := 0
	for i := open; i < len(cSrc); {
		ch := cSrc[i]
		// Line comment: // ... \n
		if ch == '/' && i+1 < len(cSrc) && cSrc[i+1] == '/' {
			i += 2
			for i < len(cSrc) && cSrc[i] != '\n' {
				i++
			}
			clean.WriteByte(' ')
			continue
		}
		// Block comment: /* ... */
		if ch == '/' && i+1 < len(cSrc) && cSrc[i+1] == '*' {
			i += 2
			for i+1 < len(cSrc) && !(cSrc[i] == '*' && cSrc[i+1] == '/') {
				i++
			}
			if i+1 < len(cSrc) {
				i += 2
			} else {
				i = len(cSrc)
			}
			clean.WriteByte(' ')
			continue
		}
		// String literal: "..."
		if ch == '"' {
			i++
			for i < len(cSrc) {
				if cSrc[i] == '\\' && i+1 < len(cSrc) {
					i += 2
					continue
				}
				if cSrc[i] == '"' {
					i++
					break
				}
				i++
			}
			clean.WriteByte(' ')
			continue
		}
		// Char literal: '...'
		if ch == '\'' {
			i++
			for i < len(cSrc) {
				if cSrc[i] == '\\' && i+1 < len(cSrc) {
					i += 2
					continue
				}
				if cSrc[i] == '\'' {
					i++
					break
				}
				i++
			}
			clean.WriteByte(' ')
			continue
		}
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				break
			}
		}
		clean.WriteByte(ch)
		i++
	}
	return clean.String()
}

// ExtractCCallGraph builds a conservative direct call graph from generated C source.
// Note: indirect calls (e.g. through function pointers) are not resolved statically.
func ExtractCCallGraph(cSrc string, knownFuncs map[string]StackFrame) map[string][]string {
	cg := make(map[string][]string)
	matches := cFuncDefRe.FindAllStringSubmatchIndex(cSrc, -1)
	for _, m := range matches {
		fn := cSrc[m[2]:m[3]]
		// Match balanced braces starting at the '{' ending the regex match.
		body := matchCBody(cSrc, m[1]-1)
		seen := map[string]bool{}
		for _, cm := range cCallRe.FindAllStringSubmatch(body, -1) {
			callee := cm[1]
			if seen[callee] || callee == "if" || callee == "for" || callee == "while" || callee == "switch" || callee == "return" || callee == "sizeof" {
				continue
			}
			seen[callee] = true
			cg[fn] = append(cg[fn], callee)
		}
	}
	return cg
}

// ComputeMaxStack returns the worst-case static stack size (in bytes) along any
// call path starting at entry, the critical path, and whether any dynamic frame
// was encountered.
func ComputeMaxStack(entry string, frames map[string]StackFrame, callGraph map[string][]string) (int64, []string, bool) {
	type memoEntry struct {
		bytes int64
		path  []string
		dyn   bool
	}
	memo := make(map[string]memoEntry)
	visiting := make(map[string]bool)

	var dfs func(fn string) memoEntry
	dfs = func(fn string) memoEntry {
		if m, ok := memo[fn]; ok {
			return m
		}
		if visiting[fn] {
			return memoEntry{dyn: true, path: []string{fn}}
		}
		visiting[fn] = true
		fr := frames[fn]
		best := memoEntry{bytes: fr.Bytes, path: []string{fn}, dyn: fr.Dynamic}
		for _, callee := range callGraph[fn] {
			sub := dfs(callee)
			total := fr.Bytes + sub.bytes
			dyn := best.dyn || fr.Dynamic || sub.dyn
			if (sub.dyn && !best.dyn) || (total > best.bytes && (sub.dyn || !best.dyn)) {
				p := make([]string, 0, 1+len(sub.path))
				p = append(p, fn)
				p = append(p, sub.path...)
				if total < best.bytes {
					total = best.bytes
				}
				best = memoEntry{bytes: total, path: p, dyn: dyn}
			} else if total > best.bytes {
				best.bytes = total
				best.dyn = dyn
			}
		}
		delete(visiting, fn)
		memo[fn] = best
		return best
	}

	res := dfs(entry)
	return res.bytes, res.path, res.dyn
}

func checkStackBudget(outDir, outBin string, cFiles []string, maxStack int) error {
	frames := make(map[string]StackFrame)
	scanDirs := []string{outDir, filepath.Dir(outBin)}
	seenDir := make(map[string]bool)
	for _, d := range scanDirs {
		if d == "" || seenDir[d] {
			continue
		}
		seenDir[d] = true
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".su") {
				if data, rErr := os.ReadFile(filepath.Join(d, e.Name())); rErr == nil {
					for k, v := range ParseStackUsage(string(data)) {
						if prev, ok := frames[k]; !ok {
							frames[k] = v
						} else {
							if v.Bytes > prev.Bytes {
								prev.Bytes = v.Bytes
							}
							prev.Dynamic = prev.Dynamic || v.Dynamic
							frames[k] = prev
						}
					}
				}
			}
		}
	}
	var allC strings.Builder
	for _, cf := range cFiles {
		if data, err := os.ReadFile(cf); err == nil {
			allC.Write(data)
			allC.WriteByte('\n')
		}
	}
	cg := ExtractCCallGraph(allC.String(), frames)
	var total int64
	var path []string
	var hasDyn bool
	entry := "main"
	if _, ok := frames[entry]; !ok {
		entry = "karsis_user_main"
	}
	if _, ok := frames[entry]; ok {
		total, path, hasDyn = ComputeMaxStack(entry, frames, cg)
	} else {
		if len(frames) == 0 {
			return fmt.Errorf("stack usage verification failed: no .su frame info found for entry %q (found 0 frames)", entry)
		}
		names := make([]string, 0, len(frames))
		for k := range frames {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, fn := range names {
			fnTotal, fnPath, fnDyn := ComputeMaxStack(fn, frames, cg)
			if fnDyn && !hasDyn {
				hasDyn = true
				total = fnTotal
				path = fnPath
			} else if fnDyn == hasDyn && fnTotal > total {
				total = fnTotal
				path = fnPath
			}
		}
	}
	fmt.Fprintf(os.Stderr, "max stack: %d bytes (%s)\n", total, strings.Join(path, " -> "))
	if hasDyn {
		return fmt.Errorf("stack usage verification failed: dynamic/unbounded frame detected along %s", strings.Join(path, " -> "))
	}
	if total > int64(maxStack) {
		return fmt.Errorf("stack budget exceeded: %d bytes > --max-stack=%d (%s)", total, maxStack, strings.Join(path, " -> "))
	}
	return nil
}
