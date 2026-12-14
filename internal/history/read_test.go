package history

import (
	"bytes"
	"os"
	"path/filepath"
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
	require.NoError(t, Append(path, Entry{ID: "new"}))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.True(t, bytes.HasPrefix(data, before))
	rows, err := Read(path)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "old", rows[0].ID)
	assert.Equal(t, "new", rows[1].ID)
}
