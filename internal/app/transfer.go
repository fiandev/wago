package app

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/fiandev/wago/internal/model"
)

const (
	MaxImportEntries               = 20_000
	MaxImportEntryUncompressed     = 512 * 1024 * 1024
	MaxImportTotalUncompressed     = 2 * 1024 * 1024 * 1024
)

// ExportSessionZip disconnects the session if active and zips its local storage directory.
func (a *App) ExportSessionZip(ctx context.Context, sessionID string) ([]byte, error) {
	sess, err := a.DB.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return nil, &model.NotFoundError{Kind: "Session", ID: sessionID}
	}

	if rt := a.Sessions.Get(sessionID); rt != nil {
		a.teardownClient(rt)
		rt.SetStatus(model.StatusDisconnected)
		rt.ClearReconnecting()
	}
	_ = a.DB.UpdateSessionStatus(ctx, sessionID, model.StatusDisconnected, false)

	storagePath, ok, err := a.DB.GetStoragePath(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if !ok || storagePath == "" {
		storagePath = filepath.Join(a.Config.WhatsAppStoragePath, sessionID)
	}

	return zipDirectory(storagePath)
}

// ImportSessionZip restores a session's storage directory from an exported zip archive.
func (a *App) ImportSessionZip(ctx context.Context, sessionID string, zipBytes []byte) error {
	sess, err := a.DB.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if sess == nil {
		return &model.NotFoundError{Kind: "Session", ID: sessionID}
	}
	if rt := a.Sessions.Get(sessionID); rt != nil && rt.IsAlive() {
		return model.ErrAlreadyConnected
	}

	storagePath, ok, err := a.DB.GetStoragePath(ctx, sessionID)
	if err != nil {
		return err
	}
	if !ok || storagePath == "" {
		storagePath = filepath.Join(a.Config.WhatsAppStoragePath, sessionID)
	}

	if err := unzipDirectory(storagePath, zipBytes); err != nil {
		return &model.BadRequestError{Message: fmt.Sprintf("import failed: %v", err)}
	}
	return nil
}

func zipDirectory(dir string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	info, err := os.Stat(dir)
	if err == nil && info.IsDir() {
		err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			w, err := zw.Create(rel)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			_, err = w.Write(data)
			return err
		})
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
	}

	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func unzipDirectory(dir string, zipBytes []byte) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return err
	}
	if len(zr.File) > MaxImportEntries {
		return fmt.Errorf("zip has %d entries, exceeding the %d entry limit", len(zr.File), MaxImportEntries)
	}

	cleanBase := filepath.Clean(dir)
	var totalUncompressed uint64
	for _, f := range zr.File {
		rel := filepath.Clean(filepath.FromSlash(f.Name))
		if filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || strings.Contains(f.Name, "\x00") {
			return fmt.Errorf("zip entry %q has an unsafe path, refusing to extract", f.Name)
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if f.UncompressedSize64 > MaxImportEntryUncompressed {
			return fmt.Errorf("zip entry %q declares %d uncompressed bytes, exceeding limit", f.Name, f.UncompressedSize64)
		}
		totalUncompressed += f.UncompressedSize64
		if totalUncompressed > MaxImportTotalUncompressed {
			return fmt.Errorf("zip total uncompressed size exceeds %d byte limit", MaxImportTotalUncompressed)
		}

		outPath := filepath.Join(cleanBase, rel)
		if !strings.HasPrefix(outPath, cleanBase+string(filepath.Separator)) && outPath != cleanBase {
			return fmt.Errorf("zip entry %q escapes target directory", f.Name)
		}
		if err := os.MkdirAll(filepath.Dir(outPath), 0o750); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
		if err != nil {
			_ = rc.Close()
			return err
		}
		copied, copyErr := io.Copy(out, io.LimitReader(rc, MaxImportEntryUncompressed+1))
		_ = out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if copied > MaxImportEntryUncompressed {
			return fmt.Errorf("zip entry %q exceeded per-file uncompressed limit while extracting", f.Name)
		}
	}
	return nil
}
