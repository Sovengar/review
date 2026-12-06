package gitx

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os/exec"
	"path"
	"strconv"
	"strings"

	"reviewcli.dev/review/internal/wire"
)

const MaxBlobSize = int64(1 << 20)
const BinaryProbe = 8 << 10

func (r *Repo) BlobSize(ref, file string) (int64, error) {
	out, err := runGit(r.Root, nil, "cat-file", "-s", ref+":"+file)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil {
		return 0, err
	}
	return n, nil
}

func (r *Repo) ReadBlob(ref, file string) ([]byte, error) {
	out, err := runGit(r.Root, nil, "cat-file", "blob", ref+":"+file)
	if err != nil {
		return nil, err
	}
	return []byte(out), nil
}

func (r *Repo) PathExists(ref, file string) bool {
	_, err := runGit(r.Root, nil, "cat-file", "-e", ref+":"+file)
	return err == nil
}

func IsBinary(data []byte) bool {
	if len(data) > BinaryProbe {
		data = data[:BinaryProbe]
	}
	for _, b := range data {
		if b == 0 {
			return true
		}
	}
	return false
}

func Language(file string) string {
	switch strings.ToLower(path.Ext(file)) {
	case ".go":
		return "go"
	case ".ts":
		return "typescript"
	case ".tsx":
		return "tsx"
	case ".js", ".mjs", ".cjs":
		return "javascript"
	case ".py":
		return "python"
	case ".rs":
		return "rust"
	case ".md":
		return "markdown"
	case ".json":
		return "json"
	case ".yaml", ".yml":
		return "yaml"
	case ".sh", ".bash":
		return "bash"
	case ".c", ".h":
		return "c"
	case ".cc", ".cpp", ".hpp":
		return "cpp"
	case ".html":
		return "html"
	case ".css":
		return "css"
	case ".sql":
		return "sql"
	default:
		return "text"
	}
}

type change struct {
	status string
	file   string
}

func (r *Repo) changes(from, to string) ([]change, error) {
	out, err := runGit(r.Root, nil, "diff", "--name-status", "-z", "--no-renames", from, to, "--")
	if err != nil {
		return nil, err
	}
	parts := strings.Split(out, "\x00")
	var changes []change
	for i := 0; i+1 < len(parts); i += 2 {
		st := strings.TrimSpace(parts[i])
		file := parts[i+1]
		if st == "" || file == "" {
			continue
		}
		status := "modified"
		switch st[0] {
		case 'A':
			status = "added"
		case 'D':
			status = "deleted"
		case 'R':
			status = "renamed"
		case 'C':
			status = "copied"
		}
		changes = append(changes, change{status: status, file: file})
	}
	return changes, nil
}

func (r *Repo) DiffFiles(from, to string) ([]wire.FileDiff, error) {
	changes, err := r.changes(from, to)
	if err != nil {
		return nil, err
	}
	files := make([]wire.FileDiff, 0, len(changes))
	for _, c := range changes {
		fd := wire.FileDiff{Path: c.file, Status: c.status}
		probeRef := to
		if c.status == "deleted" {
			probeRef = from
		}
		size, sizeErr := r.BlobSize(probeRef, c.file)
		if sizeErr == nil && size > MaxBlobSize {
			fd.TooLarge = true
		}
		if !fd.TooLarge {
			if data, err := r.ReadBlob(probeRef, c.file); err == nil && IsBinary(data) {
				fd.Binary = true
			}
		}
		num, err := runGit(r.Root, nil, "diff", "--numstat", "--no-renames", from, to, "--", c.file)
		if err == nil {
			line := strings.SplitN(strings.TrimSpace(num), "\n", 2)[0]
			fields := strings.Split(line, "\t")
			if len(fields) >= 2 {
				if fields[0] == "-" || fields[1] == "-" {
					fd.Binary = true
				} else {
					fd.Additions, _ = strconv.Atoi(fields[0])
					fd.Deletions, _ = strconv.Atoi(fields[1])
				}
			}
		}
		if fd.Binary || fd.TooLarge {
			files = append(files, fd)
			continue
		}
		raw, err := runGit(r.Root, nil, "diff", "--no-color", "--no-ext-diff", "--no-renames", "--unified=3", from, to, "--", c.file)
		if err != nil {
			return nil, err
		}
		fd.Hunks = ParseHunks(raw)
		files = append(files, fd)
	}
	return files, nil
}

// RawDiff returns the unified patch between two refs with no colour and no
// external diff driver. Paging is the caller's job.
func (r *Repo) RawDiff(from, to string) (string, error) {
	return runGit(r.Root, nil, "diff", "--no-color", "--no-ext-diff", "--no-renames", "--unified=3", from, to, "--")
}

func ParseHunks(diff string) []wire.Hunk {
	lines := strings.Split(strings.ReplaceAll(diff, "\r\n", "\n"), "\n")
	var hunks []wire.Hunk
	var cur *wire.Hunk
	oldLine, newLine := 0, 0
	flush := func() {
		if cur == nil {
			return
		}
		sum := sha256.Sum256([]byte(cur.Header + "\n" + hunkText(cur.Lines)))
		cur.Fingerprint = hex.EncodeToString(sum[:])[:16]
		cur.ID = "h" + cur.Fingerprint[:8]
		hunks = append(hunks, *cur)
		cur = nil
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "@@ ") {
			flush()
			h := wire.Hunk{Header: line}
			parseHunkHeader(line, &h.OldStart, &h.NewStart)
			oldLine, newLine = h.OldStart, h.NewStart
			cur = &h
			continue
		}
		if cur == nil {
			continue
		}
		if strings.HasPrefix(line, "diff --git ") || strings.HasPrefix(line, "index ") || strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "+++ ") || strings.HasPrefix(line, "new file mode") || strings.HasPrefix(line, "deleted file mode") || strings.HasPrefix(line, "similarity index") || strings.HasPrefix(line, "rename ") {
			flush()
			continue
		}
		if strings.HasPrefix(line, "\\ No newline") {
			continue
		}
		if line == "" {
			// git emits a sentinel empty string after the final newline; a real
			// context line always starts with a space.
			continue
		}
		switch line[0] {
		case ' ':
			cur.Lines = append(cur.Lines, wire.DiffLine{Kind: "context", OldLine: oldLine, NewLine: newLine, Text: line[1:]})
			oldLine++
			newLine++
		case '-':
			cur.Lines = append(cur.Lines, wire.DiffLine{Kind: "del", OldLine: oldLine, Text: line[1:]})
			oldLine++
		case '+':
			cur.Lines = append(cur.Lines, wire.DiffLine{Kind: "add", NewLine: newLine, Text: line[1:]})
			newLine++
		}
	}
	flush()
	return hunks
}

func hunkText(lines []wire.DiffLine) string {
	var b strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&b, "%s:%d:%d:%s\n", l.Kind, l.OldLine, l.NewLine, l.Text)
	}
	return b.String()
}

func parseHunkHeader(header string, oldStart, newStart *int) {
	// @@ -a,b +c,d @@
	fields := strings.Fields(header)
	if len(fields) < 3 {
		return
	}
	parse := func(s string) int {
		s = strings.TrimPrefix(s, "-")
		s = strings.TrimPrefix(s, "+")
		if i := strings.IndexByte(s, ','); i >= 0 {
			s = s[:i]
		}
		n, _ := strconv.Atoi(s)
		return n
	}
	*oldStart = parse(fields[1])
	*newStart = parse(fields[2])
}

type TreeFile struct {
	Path     string
	Size     int64
	Binary   bool
	TooLarge bool
}

func (r *Repo) TreeFiles(ref string) ([]TreeFile, error) {
	out, err := runGit(r.Root, nil, "ls-tree", "-r", "-l", "-z", ref, "--")
	if err != nil {
		return nil, err
	}
	var files []TreeFile
	var probe []int
	for _, rec := range strings.Split(out, "\x00") {
		rec = strings.TrimPrefix(rec, "\n")
		if rec == "" {
			continue
		}
		meta, file, ok := strings.Cut(rec, "\t")
		if !ok {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) < 4 || fields[1] != "blob" {
			continue
		}
		size, _ := strconv.ParseInt(fields[3], 10, 64)
		tf := TreeFile{Path: file, Size: size}
		if size > MaxBlobSize {
			tf.TooLarge = true
		} else {
			probe = append(probe, len(files))
		}
		files = append(files, tf)
	}
	if len(probe) > 0 {
		paths := make([]string, len(probe))
		for i, idx := range probe {
			paths[i] = files[idx].Path
		}
		binaries := r.batchBinaries(ref, paths)
		for i, idx := range probe {
			files[idx].Binary = binaries[i]
		}
	}
	return files, nil
}

// batchBinaries reports the binary flag of every path in one pass, through a
// single long-lived git cat-file --batch process. One cat-file per file costs
// a whole process spawn, and a repository with a few hundred tracked files
// spent ~1.7 s of every cockpit open on those spawns alone.
//
// Only BinaryProbe bytes of each blob are inspected; the rest is drained so
// the next header stays aligned. A missing object or a non-blob entry loses
// its own flag and nothing else, which keeps the old best-effort behaviour.
func (r *Repo) batchBinaries(ref string, paths []string) []bool {
	flags := make([]bool, len(paths))
	cmd := exec.Command("git", "cat-file", "--batch", "--buffer")
	cmd.Dir = r.Root
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return flags
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return flags
	}
	if err := cmd.Start(); err != nil {
		return flags
	}
	go func() {
		w := bufio.NewWriter(stdin)
		for _, p := range paths {
			fmt.Fprintf(w, "%s:%s\n", ref, p)
		}
		_ = w.Flush()
		_ = stdin.Close()
	}()
	br := bufio.NewReaderSize(stdout, 64<<10)
	probe := make([]byte, BinaryProbe)
	for i := range paths {
		header, err := br.ReadString('\n')
		if err != nil {
			break
		}
		// "<oid> <type> <size>", or "<spec> missing" for an absent object.
		fields := strings.Fields(header)
		if len(fields) != 3 {
			continue
		}
		size, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil || size < 0 {
			break
		}
		if fields[1] != "blob" {
			_, _ = io.CopyN(io.Discard, br, size+1)
			continue
		}
		n := int64(len(probe))
		if size < n {
			n = size
		}
		if _, err := io.ReadFull(br, probe[:n]); err != nil {
			break
		}
		flags[i] = IsBinary(probe[:n])
		// cat-file terminates the payload with one newline.
		if rest := size - n + 1; rest > 0 {
			if _, err := io.CopyN(io.Discard, br, rest); err != nil {
				break
			}
		}
	}
	_ = cmd.Wait()
	return flags
}

func (r *Repo) ReadFileLines(ref, file string) (wire.File, error) {
	f := wire.File{Path: file, Ref: ref, Side: wire.SideNew, Language: Language(file)}
	size, err := r.BlobSize(ref, file)
	if err != nil {
		return f, err
	}
	if size > MaxBlobSize {
		f.TooLarge = true
		return f, nil
	}
	data, err := r.ReadBlob(ref, file)
	if err != nil {
		return f, err
	}
	if IsBinary(data) {
		f.Binary = true
		return f, nil
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	parts := strings.Split(text, "\n")
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	for i, line := range parts {
		f.Lines = append(f.Lines, wire.FileLine{N: i + 1, Text: line})
	}
	return f, nil
}
