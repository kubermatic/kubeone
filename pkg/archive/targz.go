/*
Copyright 2019 The KubeOne Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package archive

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path"

	"github.com/pkg/errors"

	"k8c.io/kubeone/pkg/fail"
)

type tarGzip struct {
	file *os.File
	gz   *gzip.Writer
	arch *tar.Writer
}

// NewTarGzip returns a new tar.gz archive.
func NewTarGzip(filename string) (Archive, error) {
	f, err := os.OpenFile(filename, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}

	gz := gzip.NewWriter(f)
	arch := tar.NewWriter(gz)

	return &tarGzip{
		file: f,
		gz:   gz,
		arch: arch,
	}, nil
}

func (tgz tarGzip) Add(file, content string) error {
	if tgz.arch == nil {
		return fail.RuntimeError{
			Op:  "adding file to archive",
			Err: errors.New("archive has already been closed"),
		}
	}

	hdr := &tar.Header{
		Name: file,
		Mode: 0o600,
		Size: int64(len(content)),
	}

	if err := tgz.arch.WriteHeader(hdr); err != nil {
		return fail.Runtime(err, "writing tar file header")
	}

	if _, err := tgz.arch.Write([]byte(content)); err != nil {
		return fail.Runtime(err, "writing tar file data")
	}

	return nil
}

func (tgz *tarGzip) Close() {
	if tgz.arch != nil {
		tgz.arch.Close()
		tgz.arch = nil
	}

	if tgz.gz != nil {
		tgz.gz.Close()
		tgz.gz = nil
	}

	if tgz.file != nil {
		tgz.file.Close()
		tgz.file = nil
	}
}

// maxReadFileSize limits the size of a single file read from an archive.
const maxReadFileSize = 16 << 20

// ReadTarGzip reads all regular files of a tar.gz archive written by NewTarGzip, keyed by their name in the archive.
func ReadTarGzip(filename string) (map[string][]byte, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, fail.Runtime(err, "opening archive %s", filename)
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, fail.Runtime(err, "reading gzip header of %s", filename)
	}
	defer gz.Close()

	files := map[string][]byte{}
	arch := tar.NewReader(gz)

	for {
		hdr, err := arch.Next()
		if errors.Is(err, io.EOF) {
			return files, nil
		}
		if err != nil {
			return nil, fail.Runtime(err, "reading %s", filename)
		}

		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if hdr.Size > maxReadFileSize {
			return nil, fail.RuntimeError{Op: "reading " + filename, Err: errors.Errorf("%s is too large (%d bytes)", hdr.Name, hdr.Size)}
		}

		buf, err := io.ReadAll(io.LimitReader(arch, maxReadFileSize))
		if err != nil {
			return nil, fail.Runtime(err, "reading %s from %s", hdr.Name, filename)
		}

		files[path.Clean(hdr.Name)] = buf
	}
}
