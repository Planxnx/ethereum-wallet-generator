package gpu

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
)

// Filter holds compiled vanity-address filter criteria ready for OpenCL upload.
type Filter struct {
	PrefixNibbles    []byte
	SuffixNibbles    []byte
	Contains         []string
	Strict           bool
	NeedsCPUFallback bool
}

const (
	// MaxAddressNibbles is the number of hex digits in an Ethereum address (20 bytes = 40 nibbles).
	MaxAddressNibbles = 40
	// MaxContainsPatterns is the maximum number of -contains patterns evaluated on GPU.
	MaxContainsPatterns = 16
	// MaxPatternLen is the maximum length of a single -contains pattern ("0x" + 40 hex chars).
	MaxPatternLen = 42
	// FilterBufferSize is the exact packed byte size of the OpenCL FilterConfig struct.
	FilterBufferSize = 40 + 40 + (MaxContainsPatterns * MaxPatternLen) + MaxContainsPatterns + 16
)

// CompileFilter converts CLI vanity filter inputs into a GPU-ready Filter.
func CompileFilter(prefix, suffix string, contains []string, strict bool, regexStr string) (*Filter, error) {
	cleanPrefix, cleanSuffix := applyRegexHints(
		strings.TrimPrefix(strings.TrimPrefix(prefix, "0x"), "0X"),
		suffix,
		regexStr,
	)

	prefixNibbles, err := parseLowerHexNibbles(cleanPrefix)
	if err != nil {
		return nil, fmt.Errorf("invalid prefix %q: %w", prefix, err)
	}
	suffixNibbles, err := parseLowerHexNibbles(cleanSuffix)
	if err != nil {
		return nil, fmt.Errorf("invalid suffix %q: %w", suffix, err)
	}

	cleanContains := filterNonEmptyStrings(contains)
	f := &Filter{
		PrefixNibbles: prefixNibbles,
		SuffixNibbles: suffixNibbles,
		Contains:      cleanContains,
		Strict:        strict,
	}
	f.NeedsCPUFallback = requiresCPUFallback(f, regexStr)
	return f, nil
}

// Pack serializes the Filter into the exact 784-byte layout expected by OpenCL FilterConfig.
func (f *Filter) Pack() []byte {
	buf := make([]byte, FilterBufferSize)
	if f == nil {
		return buf
	}
	copy(buf[0:40], f.PrefixNibbles)
	copy(buf[40:80], f.SuffixNibbles)

	containsArea := buf[80 : 80+MaxContainsPatterns*MaxPatternLen]
	lensArea := buf[752 : 752+MaxContainsPatterns]

	count := len(f.Contains)
	if count > len(lensArea) {
		count = len(lensArea)
	}
	for i := 0; i < count; i++ {
		p := f.Contains[i]
		if len(p) > MaxPatternLen {
			p = p[:MaxPatternLen]
		}
		copy(containsArea[i*MaxPatternLen:i*MaxPatternLen+len(p)], p)
		lensArea[i] = byte(len(p))
	}

	binary.LittleEndian.PutUint32(buf[768:772], uint32(len(f.PrefixNibbles)))
	binary.LittleEndian.PutUint32(buf[772:776], uint32(len(f.SuffixNibbles)))
	binary.LittleEndian.PutUint32(buf[776:780], uint32(count))
	if f.Strict {
		binary.LittleEndian.PutUint32(buf[780:784], 1)
	}
	return buf
}

// MatchesBytes evaluates the filter against a raw 20-byte Ethereum address (Go reference for GPU matcher).
func (f *Filter) MatchesBytes(addr [20]byte) bool {
	for i, want := range f.PrefixNibbles {
		if nibbleAt(addr, i) != want {
			return false
		}
	}
	suffixStart := MaxAddressNibbles - len(f.SuffixNibbles)
	for i, want := range f.SuffixNibbles {
		if nibbleAt(addr, suffixStart+i) != want {
			return false
		}
	}
	if len(f.Contains) == 0 {
		return true
	}

	addrStr := "0x" + hex.EncodeToString(addr[:])
	if f.Strict {
		for _, p := range f.Contains {
			if !strings.Contains(addrStr, p) {
				return false
			}
		}
		return true
	}
	for _, p := range f.Contains {
		if strings.Contains(addrStr, p) {
			return true
		}
	}
	return false
}

func applyRegexHints(prefix, suffix, regexStr string) (outPrefix, outSuffix string) {
	outPrefix, outSuffix = prefix, suffix
	if regexStr == "" || hasTopLevelAlternation(regexStr) {
		return outPrefix, outSuffix
	}
	if hint := extractRegexPrefixHint(regexStr); len(hint) > len(outPrefix) {
		if outPrefix == "" || strings.HasPrefix(hint, outPrefix) {
			outPrefix = hint
		}
	}
	if hint := extractRegexSuffixHint(regexStr); len(hint) > len(outSuffix) {
		if outSuffix == "" || strings.HasSuffix(hint, outSuffix) {
			outSuffix = hint
		}
	}
	return outPrefix, outSuffix
}

func filterNonEmptyStrings(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

func requiresCPUFallback(f *Filter, regexStr string) bool {
	if len(f.Contains) > MaxContainsPatterns {
		return true
	}
	for _, c := range f.Contains {
		if len(c) > MaxPatternLen {
			return true
		}
	}
	return regexStr != "" && len(f.PrefixNibbles) == 0 && len(f.SuffixNibbles) == 0 && len(f.Contains) == 0
}

func nibbleAt(addr [20]byte, idx int) byte {
	b := addr[idx/2]
	if idx%2 == 0 {
		return b >> 4
	}
	return b & 0x0f
}

func parseLowerHexNibbles(s string) ([]byte, error) {
	if len(s) > MaxAddressNibbles {
		return nil, fmt.Errorf("exceeds maximum Ethereum address length of %d hex characters", MaxAddressNibbles)
	}
	if s == "" {
		return nil, nil
	}
	out := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			out[i] = c - '0'
		case c >= 'a' && c <= 'f':
			out[i] = c - 'a' + 10
		default:
			return nil, fmt.Errorf("character %q is not lowercase hex [0-9a-f]", c)
		}
	}
	return out, nil
}

func hasTopLevelAlternation(pattern string) bool {
	depth := 0
	escaped := false
	inClass := false
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '\\' {
			escaped = true
			continue
		}
		if inClass {
			if c == ']' {
				inClass = false
			}
			continue
		}
		switch c {
		case '[':
			inClass = true
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '|':
			if depth == 0 {
				return true
			}
		}
	}
	return false
}

func extractRegexPrefixHint(pattern string) string {
	if !strings.HasPrefix(pattern, "^0x") {
		return ""
	}
	rest := pattern[3:]
	end := 0
	for end < len(rest) && isLowerHex(rest[end]) {
		end++
	}
	// If the next char is a quantifier that allows zero repetitions ('*' or '?') or '{0', drop the last char.
	if end > 0 && end < len(rest) && (rest[end] == '*' || rest[end] == '?' || strings.HasPrefix(rest[end:], "{0")) {
		end--
	}
	return rest[:end]
}

func extractRegexSuffixHint(pattern string) string {
	if !strings.HasSuffix(pattern, "$") {
		return ""
	}
	rest := pattern[:len(pattern)-1]
	start := len(rest)
	for start > 0 && isLowerHex(rest[start-1]) {
		start--
	}
	// Avoid misreading a trailing hex character that follows a backslash escape or 0x prefix.
	if start > 0 && rest[start-1] == '\\' {
		return ""
	}
	return rest[start:]
}

func isLowerHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')
}
