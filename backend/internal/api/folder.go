package api

import (
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"kognity-backend/internal/coursesync"
	"kognity-backend/internal/ingestion"
)

// A folder has one ordered manifest, one stream of binary files and optionally
// one gzip stream of text files. Sizes delimit files without per-file headers.
// Reused entries have no bytes on the wire and are verified before publication.
type folderEntry struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Reuse  string `json:"reuse,omitempty"`
	Packed bool   `json:"packed,omitempty"`
}

type stagedUpload struct {
	dir     string
	fields  map[string]string
	files   []ingestion.UploadFile
	entries []folderEntry
	writer  *bufio.Writer
	buffer  []byte
}

func (u *stagedUpload) store(i int, src io.Reader) error {
	path := filepath.Join(u.dir, strconv.Itoa(i))
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	h := sha256.New()
	u.writer.Reset(io.MultiWriter(f, h))
	n, err := io.CopyBuffer(u.writer, src, u.buffer)
	if err == nil {
		err = u.writer.Flush()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	u.files[i] = ingestion.UploadFile{Path: path, SHA256: hex.EncodeToString(h.Sum(nil)), Size: n}
	return nil
}

func validPath(path string) bool {
	return fs.ValidPath(path) && path != "." && !strings.ContainsAny(path, "\\:\x00")
}

func (u *stagedUpload) manifest(raw []byte) error {
	if len(u.files) != 0 || json.Unmarshal(raw, &u.entries) != nil || len(u.entries) == 0 {
		return fmt.Errorf("invalid folder manifest")
	}
	var textBytes int64
	seen := map[string]bool{}
	for _, entry := range u.entries {
		if !validPath(entry.Path) || seen[entry.Path] || entry.Size < 0 {
			return fmt.Errorf("invalid or duplicate file path")
		}
		seen[entry.Path] = true
		if entry.Packed {
			ext := strings.ToLower(filepath.Ext(entry.Path))
			if (ext != ".txt" && ext != ".md") || entry.Reuse != "" || entry.Size > (32<<20)-textBytes {
				return fmt.Errorf("invalid text bundle")
			}
			textBytes += entry.Size
		}
	}
	u.files = make([]ingestion.UploadFile, len(u.entries))
	return nil
}

func (u *stagedUpload) payload(part io.Reader, packed bool) error {
	if len(u.entries) == 0 {
		return fmt.Errorf("missing folder manifest")
	}
	var src io.Reader = part
	if packed {
		gz, err := gzip.NewReader(part)
		if err != nil {
			return err
		}
		defer gz.Close()
		src = gz
	}
	for i, entry := range u.entries {
		if entry.Reuse != "" || entry.Packed != packed {
			continue
		}
		if u.files[i].Path != "" {
			return fmt.Errorf("duplicate folder stream")
		}
		if err := u.store(i, io.LimitReader(src, entry.Size)); err != nil {
			return err
		}
		if u.files[i].Size != entry.Size {
			return fmt.Errorf("incomplete file %s", entry.Path)
		}
	}
	// Read through the gzip trailer, checking both CRC and exact byte count.
	if n, err := io.CopyN(io.Discard, src, 1); n != 0 || err != io.EOF {
		return fmt.Errorf("invalid folder stream")
	}
	return nil
}

func (u *stagedUpload) read(reader *multipart.Reader) error {
	u.fields = make(map[string]string)
	u.writer = bufio.NewWriterSize(io.Discard, 128<<10)
	u.buffer = make([]byte, 32<<10)
	var names []string
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("incomplete upload")
		}
		key := part.FormName()
		switch key {
		case "payload", "text_gzip":
			if err = u.payload(part, key == "text_gzip"); err != nil {
				return err
			}
		case "files":
			if len(u.entries) != 0 {
				return fmt.Errorf("mixed upload formats")
			}
			u.files = append(u.files, ingestion.UploadFile{})
			if err = u.store(len(names), part); err != nil {
				return err
			}
			names = append(names, part.FileName())
		default:
			data, e := io.ReadAll(io.LimitReader(part, (4<<20)+1))
			if e != nil || len(data) > 4<<20 {
				return fmt.Errorf("invalid upload metadata")
			}
			if key == "folder" {
				if err = u.manifest(data); err != nil {
					return err
				}
			} else {
				u.fields[key] = string(data)
			}
		}
	}
	if len(u.files) == 0 {
		return fmt.Errorf("no files uploaded")
	}
	if len(u.entries) > 0 {
		for i, entry := range u.entries {
			if entry.Reuse != "" && u.fields["course_id"] == "" {
				return fmt.Errorf("cannot reuse files in a new course")
			}
			if entry.Reuse == "" && u.files[i].Path == "" {
				return fmt.Errorf("missing folder stream")
			}
		}
		return nil
	}
	// Original multipart format for single files, ZIPs and older clients.
	paths := names
	if raw, ok := u.fields["paths"]; ok {
		paths = nil
		if json.Unmarshal([]byte(raw), &paths) != nil || len(paths) != len(names) {
			return fmt.Errorf("invalid folder manifest")
		}
	}
	seen := map[string]bool{}
	for i, path := range paths {
		if !validPath(path) || seen[path] || filepath.Base(path) != names[i] {
			return fmt.Errorf("invalid or duplicate file path")
		}
		seen[path] = true
		u.entries = append(u.entries, folderEntry{Path: path})
	}
	return nil
}

func (u *stagedUpload) verifyReuse(root string) bool {
	for i, entry := range u.entries {
		if entry.Reuse == "" {
			continue
		}
		path := filepath.Join(root, entry.Path)
		hash, size, err := coursesync.SHA256File(path)
		if err != nil || hash != entry.Reuse || size != entry.Size {
			return false
		}
		u.files[i] = ingestion.UploadFile{Path: path, Size: size, SHA256: hash}
	}
	return true
}

func (u *stagedUpload) publish(root string) error {
	dirs := map[string]bool{}
	for i, entry := range u.entries {
		if entry.Reuse != "" {
			continue
		}
		dest := filepath.Join(root, entry.Path)
		dir := filepath.Dir(dest)
		if !dirs[dir] {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return err
			}
			dirs[dir] = true
		}
		if err := os.Rename(u.files[i].Path, dest); err != nil {
			return err
		}
		u.files[i].Path = dest
	}
	return nil
}
