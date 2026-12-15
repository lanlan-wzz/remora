package remora

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// The relay accepts 32 MiB WebSocket replies, including base64 and JSON.
const maxFileBytes = 16 << 20

func readUploads(paths []string) ([]object, error) {
	files := make([]object, 0, len(paths))
	left := int64(maxFileBytes)
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("Expected a regular file: %s", path)
		}
		if info.Size() > left {
			return nil, errors.New("Uploads are limited to 16 MiB total")
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(file, left+1))
		file.Close()
		if err != nil {
			return nil, err
		}
		if int64(len(data)) > left {
			return nil, errors.New("Uploads are limited to 16 MiB total")
		}
		left -= int64(len(data))
		kind := mime.TypeByExtension(filepath.Ext(path))
		if kind == "" {
			kind = http.DetectContentType(data)
		}
		kind, _, _ = strings.Cut(kind, ";")
		files = append(files, object{"name": filepath.Base(path), "data": data, "type": kind, "modified": info.ModTime().UnixMilli()})
	}
	return files, nil
}

func saveBinary(result object, dest string) (object, error) {
	encoded, ok := result["data"].(string)
	if !ok || (encoded == "" && result["status"] == nil && result["sha256"] == nil) {
		return nil, errors.New("Missing file data from Chrome")
	}
	path, err := filepath.Abs(dest)
	if err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	size, err := io.Copy(file, base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded)))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
		return nil, err
	}
	delete(result, "data")
	result["file"], result["bytes"] = path, size
	return result, nil
}
