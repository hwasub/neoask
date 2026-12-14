package history

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
)

const (
	readBlockSize = 64 << 10
	maxLineSize   = 4 << 20
)

type ScanReport struct {
	Valid            int
	Skipped          int
	FirstInvalidLine int
}

func Read(filePath string) ([]Entry, error) {
	var entries []Entry
	_, err := ScanNewest(filePath, func(entry Entry) bool {
		entries = append(entries, entry)
		return true
	})
	slices.Reverse(entries)
	return entries, err
}

// ScanNewest visits valid rows newest first until visit returns false.
func ScanNewest(filePath string, visit func(Entry) bool) (ScanReport, error) {
	info, err := os.Stat(filePath)
	if errors.Is(err, fs.ErrNotExist) {
		return ScanReport{}, nil
	}
	if err != nil {
		return ScanReport{}, err
	}
	if !info.Mode().IsRegular() {
		return ScanReport{}, &os.PathError{Op: "read", Path: filePath, Err: fs.ErrInvalid}
	}
	f, err := os.Open(filePath)
	if err != nil {
		return ScanReport{}, err
	}
	defer f.Close()
	return scanNewest(f, info.Size(), visit)
}

func scanNewest(f io.ReaderAt, size int64, visit func(Entry) bool) (ScanReport, error) {
	var report ScanReport
	buf := make([]byte, readBlockSize)
	lineEnd := size
	done := false
	for offset := size; offset > 0; {
		block := buf[:min(offset, readBlockSize)]
		offset -= int64(len(block))
		if _, err := f.ReadAt(block, offset); err != nil {
			return report, err
		}
		for {
			if done {
				// Only damaged tails need a newline count in the unread prefix.
				report.FirstInvalidLine += bytes.Count(block, []byte{'\n'})
				break
			}
			i := bytes.LastIndexByte(block, '\n')
			if i < 0 && offset > 0 {
				break
			}
			start := offset + int64(i+1)
			length := lineEnd - start
			line := block[i+1:]
			if length <= maxLineSize && length > int64(len(line)) {
				// A row crossing a block boundary is read once at its full size.
				line = make([]byte, length)
				if _, err := f.ReadAt(line, start); err != nil {
					return report, err
				}
			}
			var entry Entry
			switch {
			case length <= maxLineSize && len(bytes.TrimSpace(line)) == 0:
			case length > maxLineSize || json.Unmarshal(line, &entry) != nil || entry.ID == "":
				report.Skipped++
				report.FirstInvalidLine = 1
			default:
				report.Valid++
				done = !visit(entry)
				if done && report.Skipped == 0 {
					return report, nil
				}
			}
			if i < 0 {
				break
			}
			if report.Skipped > 0 {
				report.FirstInvalidLine++
			}
			lineEnd = start - 1
			block = block[:i]
		}
	}
	return report, nil
}
