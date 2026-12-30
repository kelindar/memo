package main

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResponseCache(t *testing.T) {
	t.Chdir(t.TempDir())
	db, err := openResponses()
	require.NoError(t, err)
	responses = db
	t.Cleanup(func() { responses = nil; require.NoError(t, db.Close()) })
	path := cachePath(model, "example")
	_, err = readResponse(path)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.NoError(t, os.WriteFile(path, []byte("legacy"), 0600))
	value, err := readResponse(path)
	require.NoError(t, err)
	require.Equal(t, "legacy", string(value))
	other, err := openResponses()
	require.NoError(t, err)
	defer other.Close()
	for _, key := range []string{path, path + ".route"} {
		require.NoError(t, writeResponse(key, []byte(key)))
		var stored string
		require.NoError(t, other.QueryRow("SELECT value FROM responses WHERE value=?", []byte(key)).Scan(&stored))
		require.Equal(t, key, stored)
	}
	for _, key := range []string{path, path + ".route"} {
		value, err := readResponse(key)
		require.NoError(t, err)
		require.Equal(t, key, string(value))
	}
	require.NoError(t, db.Close())
	_, err = readResponse(path)
	require.Error(t, err)
	require.NotErrorIs(t, err, os.ErrNotExist)
}
