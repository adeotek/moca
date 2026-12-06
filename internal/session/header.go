package session

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
)

// donorCodemodeKeys are the header keys a codemode-enabled build writes into
// a session's first line. main's Header struct has none of them, so a typed
// decode silently drops them — and resume would then run a session whose
// stored system prompt still promises the tools that build declared. Reading
// the header raw and refusing is the typed fix: the file is not corrupted, it
// is from a build this one cannot honor.
var donorCodemodeKeys = []string{"codemode", "codemodeNetwork", "codemodeExposure", "codemodeEdits"}

// maxHeaderLine is the largest first line a session reader accepts. The header
// embeds the whole rendered system prompt, global and project instructions
// included, so it can be far larger than bufio's 64 KiB default. The transcript
// reader and the journal's identity reader share this limit: two readers
// disagreeing about what a valid session is would let a session open and then
// fail every resume and journal open.
const maxHeaderLine = 64 << 20

// ReadRawHeader returns the raw JSON object of the first `session` entry —
// the header exactly as the file stores it, keys this build's Header struct
// does not decode included.
//
// The first line is not small: it embeds the whole rendered system prompt,
// global and project instructions included, so the scanner gets maxHeaderLine
// of headroom instead of bufio's 64 KiB default — a valid session whose prompt
// crosses that line must not read as an empty file. A scan failure keeps its
// own error.
func ReadRawHeader(path string) (json.RawMessage, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), maxHeaderLine)
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return nil, fmt.Errorf("%s: reading the first line: %w", path, err)
		}
		return nil, fmt.Errorf("%s: empty session file", path)
	}
	var line struct {
		Session json.RawMessage `json:"session"`
	}
	if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
		return nil, fmt.Errorf("%s: first line: %w", path, err)
	}
	if len(line.Session) == 0 {
		return nil, fmt.Errorf("%s: not a moca session", path)
	}
	return line.Session, nil
}

// RawHeaderCodemodeKeys lists the codemode keys the raw header carries, in
// donorCodemodeKeys order. Empty means a header this build can decode fully.
func RawHeaderCodemodeKeys(raw json.RawMessage) []string {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return nil
	}
	var out []string
	for _, k := range donorCodemodeKeys {
		if _, ok := fields[k]; ok {
			out = append(out, k)
		}
	}
	return out
}
