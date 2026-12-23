package history

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type countingReader struct {
	*bytes.Reader
	read int
}

func (r *countingReader) ReadAt(p []byte, off int64) (int, error) {
	n, err := r.Reader.ReadAt(p, off)
	r.read += n
	return n, err
}

const testMaxBytes = 10 << 20

func readAll(path string) ([]Entry, error) {
	var entries []Entry
	_, err := ScanNewest(path, func(entry Entry) bool {
		entries = append(entries, entry)
		return true
	})
	slices.Reverse(entries)
	return entries, err
}

func TestScanNewestStopsAfterFirstMatch(t *testing.T) {
	data := strings.Repeat("{\"id\":\"old\"}\n", 10000) + "{\"id\":\"latest\"}\n"
	r := &countingReader{Reader: bytes.NewReader([]byte(data))}
	report, err := scanNewest(r, r.Size(), func(e Entry) bool {
		assert.Equal(t, "latest", e.ID)
		return false
	})
	require.NoError(t, err)
	assert.Equal(t, ScanReport{Valid: 1}, report)
	assert.Equal(t, readBlockSize, r.read)
}

func TestScanNewestHandlesBlockBoundariesAndMissingFinalNewline(t *testing.T) {
	for _, size := range []int{readBlockSize - 1, readBlockSize, readBlockSize + 1, 2*readBlockSize + 1} {
		const last = `{"id":"last","userPrompt":""}`
		value := strings.Repeat("x", size-len(last))
		data := "{\"id\":\"first\"}\r\n\n" + strings.Replace(last, `""`, `"`+value+`"`, 1)
		var rows []Entry
		report, err := scanNewest(strings.NewReader(data), int64(len(data)), func(e Entry) bool {
			rows = append(rows, e)
			return true
		})
		require.NoError(t, err)
		assert.Equal(t, ScanReport{Valid: 2}, report)
		assert.Equal(t, []Entry{{ID: "last", UserPrompt: value}, {ID: "first"}}, rows)
	}
}

func TestScanNewestReportsPhysicalLineOfDamagedTail(t *testing.T) {
	prefix := strings.Repeat("{\"id\":\"old\"}\n", 10000)
	data := prefix + "\n{\"id\":\"latest\"}\n{\"id\":"
	report, err := scanNewest(strings.NewReader(data), int64(len(data)), func(e Entry) bool {
		assert.Equal(t, "latest", e.ID)
		return false
	})
	require.NoError(t, err)
	assert.Equal(t, ScanReport{Valid: 1, Skipped: 1, FirstInvalidLine: 10003}, report)
}

func TestScanNewestSkipsOversizeAndMalformedRows(t *testing.T) {
	data := "{\"id\":\"one\"}\n" + strings.Repeat("x", maxLineSize+1) + "\nnull\n{}\n{\"id\":\"two\"}\n{\"id\":"
	var ids []string
	report, err := scanNewest(strings.NewReader(data), int64(len(data)), func(e Entry) bool {
		ids = append(ids, e.ID)
		return true
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"two", "one"}, ids)
	assert.Equal(t, ScanReport{Valid: 2, Skipped: 4, FirstInvalidLine: 2}, report)
}

func TestAppendAfterInterruptedWritePreservesBothSides(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	before := []byte("{\"id\":\"old\"}\n{\"id\":")
	require.NoError(t, os.WriteFile(path, before, 0o600))
	require.NoError(t, Append(path, Entry{ID: "new"}, testMaxBytes))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.True(t, bytes.HasPrefix(data, before))
	rows, err := readAll(path)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "old", rows[0].ID)
	assert.Equal(t, "new", rows[1].ID)
}

func TestAppendRotatesBeforeExceedingLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	const limit = 4000
	for i := range 100 {
		require.NoError(t, Append(path, Entry{ID: fmt.Sprintf("row-%03d", i)}, limit))
		info, err := os.Stat(path)
		require.NoError(t, err)
		require.LessOrEqual(t, info.Size(), int64(limit))
	}
	files, err := filepath.Glob(path + "*")
	require.NoError(t, err)
	assert.Equal(t, []string{path, path + ".1"}, files)

	rows, err := readAll(path)
	require.NoError(t, err)
	require.Greater(t, len(rows), 1)
	assert.Less(t, len(rows), 100)
	for i, row := range rows {
		assert.Equal(t, fmt.Sprintf("row-%03d", 100-len(rows)+i), row.ID)
	}
}

func TestAppendKeepsRowLargerThanLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	require.NoError(t, Append(path, Entry{ID: "big", UserPrompt: strings.Repeat("x ", 200)}, 100))
	assert.NoFileExists(t, path+".1")
	rows, err := readAll(path)
	require.NoError(t, err)
	assert.Len(t, rows, 1)
}

func TestScanNewestStopsBeforeRotatedFileAndLocatesDamage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	require.NoError(t, os.WriteFile(path, []byte("{\"id\":\"new\"}\n"), 0o600))
	require.NoError(t, os.WriteFile(path+".1", []byte("{\"id\":\"old\"}\nbroken\n"), 0o600))

	report, err := ScanNewest(path, func(Entry) bool { return false })
	require.NoError(t, err)
	assert.Equal(t, ScanReport{Valid: 1}, report)

	report, err = ScanNewest(path, func(Entry) bool { return true })
	require.NoError(t, err)
	assert.Equal(t, ScanReport{Valid: 2, Skipped: 1, FirstInvalidFile: path + ".1", FirstInvalidLine: 2}, report)
}

func TestClearRemovesRotatedRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	require.NoError(t, Append(path, Entry{ID: "old"}, testMaxBytes))
	require.NoError(t, os.Rename(path, path+".1"))
	require.NoError(t, Append(path, Entry{ID: "new"}, testMaxBytes))
	require.NoError(t, Clear(path))
	rows, err := readAll(path)
	require.NoError(t, err)
	assert.Empty(t, rows)
	assert.NoFileExists(t, path+".1")
}
