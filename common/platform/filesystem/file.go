package filesystem

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/platform"
)

type FileReaderFunc func(path string) (io.ReadCloser, error)

var NewFileReader FileReaderFunc = func(path string) (io.ReadCloser, error) {
	return os.Open(path)
}

var customFileReader atomic.Pointer[FileReaderFunc]

// SetFileReader atomically installs a custom file reader without racing against
// concurrent OpenAsset or ReadFile calls.
func SetFileReader(fn FileReaderFunc) {
	if fn == nil {
		customFileReader.Store(nil)
		return
	}
	customFileReader.Store(&fn)
}

func currentFileReader() FileReaderFunc {
	if fn := customFileReader.Load(); fn != nil && *fn != nil {
		return *fn
	}
	return NewFileReader
}

func ReadFile(path string) ([]byte, error) {
	reader, err := currentFileReader()(path)
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	return buf.ReadAllToBytes(reader)
}

func OpenAsset(file string) (io.ReadCloser, int64, error) {
	path, info, err := getAssetFileLocation(file)
	if err != nil {
		return nil, 0, err
	}
	r, err := currentFileReader()(path)
	return r, info.Size(), err
}

func ResolveAsset(file string) (string, error) {
	path, _, err := getAssetFileLocation(file)
	return path, err
}

func getAssetFileLocation(file string) (string, os.FileInfo, error) {
	if !filepath.IsLocal(file) || file == "." {
		return "", nil, errors.New("asset path must stay in asset directory")
	}
	local, err := filepath.Localize(file)
	if err != nil {
		return "", nil, err
	}
	path := platform.GetAssetLocation(local)
	info, err := os.Stat(path)
	if err != nil {
		return "", nil, err
	}
	if !info.Mode().IsRegular() {
		return "", nil, errors.New("asset is not a regular file")
	}
	depth := len(strings.Split(filepath.ToSlash(filepath.Clean(local)), "/"))
	root := path
	for range depth {
		root = filepath.Dir(root)
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", nil, err
	}
	resolvedPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", nil, err
	}
	rel, err := filepath.Rel(resolvedRoot, resolvedPath)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return "", nil, errors.New("asset symlink escapes asset directory")
	}
	return path, info, nil
}

func ReadCert(file string) ([]byte, error) {
	path := file
	if !filepath.IsAbs(file) {
		path = platform.GetCertLocation(file)
	}
	if fn := customFileReader.Load(); fn == nil || *fn == nil {
		if info, err := os.Stat(path); err == nil && !info.Mode().IsRegular() {
			return nil, errors.New("certificate path is not a regular file")
		}
	}
	reader, err := currentFileReader()(path)
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	const maxCertBytes = 16 << 20 // 16 MiB
	data, err := io.ReadAll(io.LimitReader(reader, maxCertBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxCertBytes {
		return nil, errors.New("certificate file exceeds maximum size")
	}
	return data, nil
}

// ResolveLuaFile finds a local .lua script and returns its absolute path.
// Relative paths: XRAY_LOCATION_CONFDIR > XRAY_LOCATION_CONFIG > working dir > executable dir.
func ResolveLuaFile(path string) (string, error) {
	if !strings.EqualFold(filepath.Ext(path), ".lua") {
		return "", errors.New("Lua file extension must be .lua")
	}
	if filepath.IsAbs(path) {
		return path, nil
	}
	for _, dir := range []string{
		platform.GetConfDirPath(),
		platform.NewEnvFlag(platform.ConfigLocation).GetValue(func() string { return "" }),
		".",
		platform.GetExecutableDir(),
	} {
		if dir != "" {
			resolved := filepath.Join(dir, path)
			if _, err := os.Stat(resolved); err == nil {
				return filepath.Abs(resolved)
			} else if !os.IsNotExist(err) {
				return "", err
			}
		}
	}
	return "", os.ErrNotExist
}
