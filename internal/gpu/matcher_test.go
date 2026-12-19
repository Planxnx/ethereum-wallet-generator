package gpu

import (
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mustAddrBytes(t *testing.T, hexAddr string) [20]byte {
	t.Helper()
	if len(hexAddr) >= 2 && (hexAddr[:2] == "0x" || hexAddr[:2] == "0X") {
		hexAddr = hexAddr[2:]
	}
	b, err := hex.DecodeString(hexAddr)
	require.NoError(t, err)
	require.Len(t, b, 20)
	var out [20]byte
	copy(out[:], b)
	return out
}

func TestCompileFilter(t *testing.T) {
	t.Run("strips 0x prefix and filters empty contains", func(t *testing.T) {
		f, err := CompileFilter("0x000a", "dead", []string{""}, false, "")
		require.NoError(t, err)
		assert.Equal(t, []byte{0x0, 0x0, 0x0, 0xa}, f.PrefixNibbles)
		assert.Equal(t, []byte{0xd, 0xe, 0xa, 0xd}, f.SuffixNibbles)
		assert.Empty(t, f.Contains)
		assert.False(t, f.NeedsCPUFallback)
	})

	t.Run("extracts literal prefix and suffix hints from simple regex", func(t *testing.T) {
		f, err := CompileFilter("0x", "", []string{""}, false, "^0x99a.*beef$")
		require.NoError(t, err)
		assert.Equal(t, []byte{0x9, 0x9, 0xa}, f.PrefixNibbles)
		assert.Equal(t, []byte{0xb, 0xe, 0xe, 0xf}, f.SuffixNibbles)
		assert.False(t, f.NeedsCPUFallback)
	})

	t.Run("does not extract regex hint when top-level alternation exists", func(t *testing.T) {
		f, err := CompileFilter("0x", "", []string{""}, false, "^0x00|^0xff")
		require.NoError(t, err)
		assert.Empty(t, f.PrefixNibbles)
		assert.True(t, f.NeedsCPUFallback)
	})

	t.Run("rejects invalid hex in prefix or suffix", func(t *testing.T) {
		_, err := CompileFilter("0x00zz", "", nil, false, "")
		require.Error(t, err)
		_, err = CompileFilter("", "xyz", nil, false, "")
		require.Error(t, err)
	})

	t.Run("matches prefix, suffix, contains any and strict accurately", func(t *testing.T) {
		addr := mustAddrBytes(t, "0x000a112233445566778899aabbccddeeff11dead")

		f1, err := CompileFilter("0x000a", "dead", nil, false, "")
		require.NoError(t, err)
		assert.True(t, f1.MatchesBytes(addr))

		f2, err := CompileFilter("0x000b", "dead", nil, false, "")
		require.NoError(t, err)
		assert.False(t, f2.MatchesBytes(addr))

		fAny, err := CompileFilter("", "", []string{"0x000a", "ffffff"}, false, "")
		require.NoError(t, err)
		assert.True(t, fAny.MatchesBytes(addr))

		fStrictFail, err := CompileFilter("", "", []string{"0x000a", "ffffff"}, true, "")
		require.NoError(t, err)
		assert.False(t, fStrictFail.MatchesBytes(addr))

		fStrictPass, err := CompileFilter("", "", []string{"0x000a", "7788", "dead"}, true, "")
		require.NoError(t, err)
		assert.True(t, fStrictPass.MatchesBytes(addr))
	})
}
