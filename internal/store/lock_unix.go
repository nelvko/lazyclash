//go:build linux || darwin

package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"golang.org/x/sys/unix"
)

// Lock acquires the namespace lock shared with ReadLock.
func Lock(ctx context.Context, root string) (func(), error) {
	return LockFile(ctx, root, ".lock")
}

// LockFile acquires an exclusive lock on a named file within root.
// Lock files remain in place so waiters always contend on the same inode.
func LockFile(ctx context.Context, root, basename string) (func(), error) {
	if basename == "" || basename == "." || basename == ".." || strings.ContainsRune(basename, filepath.Separator) {
		return nil, os.ErrInvalid
	}
	if err := Dir(root); err != nil {
		return nil, err
	}
	fd, err := unix.Open(filepath.Join(root, basename), unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "lazyclash lock")
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, diagnostic.New("diagnostic.store.lockFile", "application lock must be a regular file")
	}
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			f.Close()
			return nil, err
		}
		err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return func() { _ = unix.Flock(fd, unix.LOCK_UN); _ = f.Close() }, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EAGAIN) {
			f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

// ReadLock synchronizes observations with managed mutations without creating a
// directory or lock file. An absent namespace has nothing to observe yet.
func ReadLock(ctx context.Context, root string) (func(), error) {
	return readLock(ctx, root, true)
}

// TryReadLock returns immediately when a writer owns the namespace.
func TryReadLock(ctx context.Context, root string) (func(), error) {
	return readLock(ctx, root, false)
}

func readLock(ctx context.Context, root string, wait bool) (func(), error) {
	info, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		return func() {}, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, diagnostic.New("diagnostic.store.realDirectory", "application data path must be a real directory")
	}
	fd, err := unix.Open(filepath.Join(root, ".lock"), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return func() {}, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "lazyclash read lock")
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, diagnostic.New("diagnostic.store.lockFile", "application lock must be a regular file")
	}
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		if err := ctx.Err(); err != nil {
			f.Close()
			return nil, err
		}
		err := unix.Flock(fd, unix.LOCK_SH|unix.LOCK_NB)
		if err == nil {
			return func() { _ = unix.Flock(fd, unix.LOCK_UN); _ = f.Close() }, nil
		}
		if !wait || (!errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EAGAIN)) {
			f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-tick.C:
		}
	}
}
