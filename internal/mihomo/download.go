package mihomo

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/downloadnet"
)

// Download shares the release resolver, bounded extraction, executable checks,
// and no-replace publication with explicit-version installs.
func Download(ctx context.Context, dest string, progress func(string)) error {
	release, err := Resolve(ctx, "latest", downloadnet.Config{})
	if err != nil {
		return err
	}
	return DownloadRelease(ctx, dest, release, downloadnet.Config{}, func(p Progress) {
		if progress != nil && p.Stage != "download" {
			progress(p.Detail)
		}
	})
}

func DownloadRelease(ctx context.Context, dest string, release Release, cfg downloadnet.Config, progress func(Progress)) error {
	return DownloadReleaseWithPartial(ctx, dest, "", release, cfg, progress)
}

// DownloadReleaseWithPartial can save an interrupted transfer between attempts.
// The caller owns partialPath in its private instance directory and serializes
// access under the installation lock. An empty path disables retention.
func DownloadReleaseWithPartial(ctx context.Context, dest, partialPath string, release Release, cfg downloadnet.Config, progress func(Progress)) error {
	if err := validRelease(release); err != nil {
		return err
	}
	client, err := downloadnet.NewClient(cfg, 5*time.Minute)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	source, err := cfg.URL(release.URL)
	if err != nil {
		return err
	}
	return transferRelease(ctx, dest, source, release.Size, release.Version, client, progress, partialPath)
}

type downloadWriter struct {
	writer                    io.Writer
	stage, detail             string
	report                    func(Progress)
	downloaded, total, offset int64
	writeErr                  error
	started, last             time.Time
}

func (w *downloadWriter) Write(p []byte) (int, error) {
	n, err := w.writer.Write(p)
	w.writeErr = err
	w.downloaded += int64(n)
	now := time.Now()
	if now.Sub(w.last) >= 100*time.Millisecond {
		w.last = now
		w.report(Progress{Stage: w.stage, Downloaded: w.offset + w.downloaded, Total: w.total, BytesPerSecond: float64(w.downloaded) / now.Sub(w.started).Seconds(), Detail: w.detail})
	}
	return n, err
}

func transfer(ctx context.Context, dest string, source string, expectedSize int64, expectedVersion string, client *http.Client, progress func(Progress)) error {
	return transferRelease(ctx, dest, source, expectedSize, expectedVersion, client, progress, "")
}

func transferRelease(ctx context.Context, dest string, source string, expectedSize int64, expectedVersion string, client *http.Client, progress func(Progress), partialPath string) error {
	report := func(p Progress) {
		if progress != nil {
			progress(p)
		}
	}
	if _, err := os.Lstat(dest); err == nil {
		return diagnostic.New("diagnostic.download.noReplace", "refusing to replace an existing binary")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if partialPath != "" {
		defer func() {
			if ctx.Err() != nil {
				os.Remove(partialPath)
			}
		}()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	report(Progress{Stage: "query", Total: expectedSize, Detail: "Connecting to selected release-file source"})
	key := releasePartialKey(source, expectedVersion)
	saved := readReleasePartial(partialPath, key, expectedSize)
	if saved != nil {
		defer saved.file.Close()
	}
	resp, offset, err := releaseResponse(ctx, client, source, saved)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if offset == 0 && saved != nil {
		os.Remove(partialPath)
	}
	if badArchiveMedia(resp.Header.Get("Content-Type")) {
		return diagnostic.New("diagnostic.download.contentType", "release-file source returned HTML or JSON instead of gzip")
	}
	if expectedSize > 0 && resp.ContentLength >= 0 && resp.ContentLength != expectedSize-offset {
		return diagnostic.New("diagnostic.download.contentLength", "release-file Content-Length differs from the probed release size")
	}
	if resp.ContentLength > MaxArchiveSize {
		return diagnostic.New("diagnostic.download.archiveLimit", "Mihomo archive exceeds 64 MiB")
	}
	archive, err := os.CreateTemp(filepath.Dir(dest), ".mihomo-download-*")
	if err != nil {
		return err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	total := expectedSize
	if offset > 0 {
		total = saved.Total
	} else if total == 0 && resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	// A resumable staging file starts with its identity, so one rename can
	// publish the validator and its exact bytes together after interruption.
	var archiveStart int64
	tag := resp.Header.Get("ETag")
	retain := partialPath != "" && strongReleaseTag(tag) && total > 0 && total <= MaxArchiveSize
	if retain {
		archiveStart, err = writeReleasePartialHeader(archive, releasePartialHeader{key, tag, total})
		if err != nil {
			return err
		}
	}
	if offset > 0 {
		if _, err := io.CopyN(archive, saved.file, offset); err != nil {
			os.Remove(partialPath)
			return err
		}
	}
	started := time.Now()
	writer := &downloadWriter{writer: archive, report: report, stage: "download", detail: "Downloading Mihomo release bytes", total: total, offset: offset, started: started, last: started}
	report(Progress{Stage: "download", Downloaded: offset, Total: total, Detail: writer.detail})
	copied, err := io.Copy(writer, io.LimitReader(resp.Body, MaxArchiveSize-offset+1))
	n := offset + copied
	if ctx.Err() != nil {
		report(Progress{Stage: "download", Downloaded: n, Total: total, Detail: writer.detail})
		return ctx.Err()
	}
	if n > MaxArchiveSize {
		return diagnostic.New("diagnostic.download.archiveLimit", "Mihomo archive exceeds 64 MiB")
	}
	if err != nil || (total > 0 && n != total) {
		report(Progress{Stage: "download", Downloaded: n, Total: total, Detail: writer.detail})
		if writer.writeErr != nil {
			return writer.writeErr
		}
		if retain && copied > 0 && n < total && archive.Sync() == nil {
			// Caching is best-effort. Preserve the actual download error.
			_ = os.Rename(archive.Name(), partialPath)
		}
		if err != nil {
			return downloadnet.Failure(ctx, "release-file download", err)
		}
		return diagnostic.New("diagnostic.download.assetSize", "release-file size differs from the probed release size")
	}
	if saved != nil {
		os.Remove(partialPath)
	}
	elapsed := time.Since(writer.started).Seconds()
	report(Progress{Stage: "download", Downloaded: n, Total: total, BytesPerSecond: float64(copied) / elapsed, Detail: "Release-file transfer complete"})
	if _, err = archive.Seek(archiveStart, io.SeekStart); err != nil {
		return err
	}
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return diagnostic.New("diagnostic.download.invalidArchive", "Mihomo release archive is invalid")
	}
	defer gz.Close()
	report(Progress{Stage: "extract", Downloaded: n, Total: total, Detail: "Extracting and checking gzip integrity"})
	out, err := os.CreateTemp(filepath.Dir(dest), ".mihomo-binary-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	defer out.Close()
	const binaryLimit = 128 << 20
	extracted, err := io.Copy(out, io.LimitReader(gz, binaryLimit+1))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || extracted == 0 {
		return diagnostic.New("diagnostic.download.extract", "cannot extract Mihomo release")
	}
	if extracted > binaryLimit {
		return diagnostic.New("diagnostic.download.executableLimit", "Mihomo executable exceeds 128 MiB")
	}
	if err = prepareDownloadedExecutable(ctx, out); err != nil {
		return err
	}
	if err = out.Sync(); err != nil {
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	report(Progress{Stage: "verify", Downloaded: n, Total: total, Detail: "Verifying Mihomo executable"})
	version, err := BinaryVersion(ctx, out.Name())
	if err != nil {
		return err
	}
	if version != expectedVersion {
		return diagnostic.New("diagnostic.download.versionMismatch", "downloaded Mihomo version does not match the selected release")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = os.Link(out.Name(), dest); err != nil {
		return diagnostic.New("diagnostic.download.commit", "commit downloaded Mihomo: %w", err)
	}
	report(Progress{Stage: "done", Downloaded: n, Total: total, Detail: "Mihomo release downloaded and checked"})
	return nil
}
