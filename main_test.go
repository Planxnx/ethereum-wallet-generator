package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadPassphrases(t *testing.T) {
	t.Run("default empty when no passphrase flag or file provided", func(t *testing.T) {
		list, hasCustom, err := loadPassphrases(nil, "")
		require.NoError(t, err)
		assert.False(t, hasCustom)
		assert.Equal(t, []string{""}, list)
	})

	t.Run("single passphrase", func(t *testing.T) {
		list, hasCustom, err := loadPassphrases([]string{"myvanity-01"}, "")
		require.NoError(t, err)
		assert.True(t, hasCustom)
		assert.Equal(t, []string{"myvanity-01"}, list)
	})

	t.Run("comma-separated and repeated flags deduplicate while preserving order", func(t *testing.T) {
		list, hasCustom, err := loadPassphrases([]string{"p1,p2", "p2,p3", "my secret phrase"}, "")
		require.NoError(t, err)
		assert.True(t, hasCustom)
		assert.Equal(t, []string{"p1", "p2", "p3", "my secret phrase"}, list)
	})

	t.Run("passphrase file preserves commas and spaces per line and strips CRLF", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "passphrases.txt")
		content := "pass-one\r\npass,with,commas\n\n  keep spaces  \r\npass-one\n"
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))

		list, hasCustom, err := loadPassphrases([]string{"from-flag"}, path)
		require.NoError(t, err)
		assert.True(t, hasCustom)
		assert.Equal(t, []string{"from-flag", "pass-one", "pass,with,commas", "  keep spaces  "}, list)
	})

	t.Run("missing passphrase file returns error", func(t *testing.T) {
		_, _, err := loadPassphrases(nil, filepath.Join(t.TempDir(), "does-not-exist.txt"))
		require.Error(t, err)
	})
}

func TestValidatePassphraseMode(t *testing.T) {
	assert.NoError(t, validatePassphraseMode(1, false))
	assert.NoError(t, validatePassphraseMode(1, true))
	assert.NoError(t, validatePassphraseMode(2, false))
	assert.Error(t, validatePassphraseMode(2, true))
}
