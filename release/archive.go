package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"path"
	"time"
)

type file struct {
	name      string
	contents  []byte
	isProgram bool
}

func (f file) mode() fs.FileMode {
	if f.isProgram {
		return 0o755
	}
	return 0o644
}

// modified is the same for every file, so that builds can be compared. It is
// the earliest time that both formats can hold.
var modified = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

// Writing to a buffer can't fail, so an error in these is a mistake in here.
func must(err error) {
	if err != nil {
		panic(err)
	}
}

func tarball(folder string, files []file) []byte {
	var buffer bytes.Buffer
	compressed, err := gzip.NewWriterLevel(&buffer, gzip.BestCompression)
	must(err)
	archive := tar.NewWriter(compressed)
	for _, f := range files {
		must(archive.WriteHeader(&tar.Header{
			Name: folder + "/" + f.name, Mode: int64(f.mode()), Size: int64(len(f.contents)), ModTime: modified,
		}))
		_, err := archive.Write(f.contents)
		must(err)
	}
	must(archive.Close())
	must(compressed.Close())
	return buffer.Bytes()
}

func zipped(folder string, files []file) []byte {
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	for _, f := range files {
		header := &zip.FileHeader{Name: path.Join(folder, f.name), Method: zip.Deflate, Modified: modified}
		header.SetMode(f.mode())
		entry, err := archive.CreateHeader(header)
		must(err)
		_, err = entry.Write(f.contents)
		must(err)
	}
	must(archive.Close())
	return buffer.Bytes()
}

func sum(contents []byte) string {
	hash := sha256.Sum256(contents)
	return hex.EncodeToString(hash[:])
}
