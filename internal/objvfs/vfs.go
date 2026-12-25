package objvfs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/ncruces/go-sqlite3/vfs"
)

const PageSize = 4096

type metaDoc struct {
	Size      int64 `json:"size"`
	UpdatedAt int64 `json:"updated_at"`
}

type VFS struct {
	prefix string
	store  ObjectStore
}

func Register(name, prefix string, st ObjectStore) *VFS {
	v := &VFS{
		prefix: strings.Trim(prefix, "/"),
		store:  st,
	}
	vfs.Register(name, v)
	return v
}

func (v *VFS) FullPathname(name string) (string, error) {
	return strings.TrimLeft(name, "/"), nil
}

func (v *VFS) metaKey(name string) string {
	return path.Join(v.prefix, name, "meta.json")
}

func (v *VFS) pageKey(name string, pageNum int64) string {
	return path.Join(v.prefix, name, "pages", fmt.Sprintf("%d", pageNum))
}

func (v *VFS) Access(name string, _ vfs.AccessFlag) (bool, error) {
	if isEphemeral(name) {
		return false, nil
	}
	_, err := v.store.Get(context.Background(), v.metaKey(name))
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (v *VFS) Delete(name string, _ bool) error {
	if isEphemeral(name) {
		return nil
	}
	return v.store.Delete(context.Background(), v.metaKey(name))
}

func (v *VFS) Open(name string, flags vfs.OpenFlag) (vfs.File, vfs.OpenFlag, error) {
	if name == "" || isEphemeral(name) || flags&(vfs.OPEN_TEMP_DB|vfs.OPEN_TRANSIENT_DB|vfs.OPEN_TEMP_JOURNAL|vfs.OPEN_SUBJOURNAL|vfs.OPEN_SUPER_JOURNAL) != 0 {
		return &memFile{}, flags, nil
	}
	f := &objFile{
		vfs:   v,
		name:  name,
		cache: make(map[int64][]byte),
		dirty: make(map[int64]struct{}),
	}
	raw, err := v.store.Get(context.Background(), v.metaKey(name))
	if err == nil {
		var m metaDoc
		if json.Unmarshal(raw, &m) == nil {
			f.size = m.Size
		}
	} else if !errors.Is(err, ErrNotFound) {
		return nil, flags, err
	}
	return f, flags, nil
}

func isEphemeral(name string) bool {
	return strings.HasSuffix(name, "-journal") || strings.HasSuffix(name, "-wal") || strings.HasSuffix(name, "-shm")
}

type objFile struct {
	vfs   *VFS
	name  string
	mu    sync.Mutex
	size  int64
	cache map[int64][]byte
	dirty map[int64]struct{}
}

func (f *objFile) loadPageLocked(pageNum int64) ([]byte, error) {
	if pg, ok := f.cache[pageNum]; ok {
		return pg, nil
	}
	pg := make([]byte, PageSize)
	raw, err := f.vfs.store.Get(context.Background(), f.vfs.pageKey(f.name, pageNum))
	if err == nil {
		copy(pg, raw)
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	f.cache[pageNum] = pg
	return pg, nil
}

func (f *objFile) ReadAt(p []byte, off int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if off >= f.size {
		return 0, io.EOF
	}
	toRead := len(p)
	eof := false
	if off+int64(toRead) > f.size {
		toRead = int(f.size - off)
		eof = true
	}
	read := 0
	for read < toRead {
		curOff := off + int64(read)
		pageNum := curOff / PageSize
		pageOff := int(curOff % PageSize)
		pg, err := f.loadPageLocked(pageNum)
		if err != nil {
			return read, err
		}
		n := copy(p[read:toRead], pg[pageOff:])
		read += n
	}
	if eof {
		return read, io.EOF
	}
	return read, nil
}

func (f *objFile) WriteAt(p []byte, off int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	written := 0
	for written < len(p) {
		curOff := off + int64(written)
		pageNum := curOff / PageSize
		pageOff := int(curOff % PageSize)
		var pg []byte
		if pageOff == 0 && len(p)-written >= PageSize {
			pg = make([]byte, PageSize)
			f.cache[pageNum] = pg
		} else {
			var err error
			pg, err = f.loadPageLocked(pageNum)
			if err != nil {
				return written, err
			}
		}
		n := copy(pg[pageOff:], p[written:])
		f.dirty[pageNum] = struct{}{}
		written += n
	}
	if end := off + int64(written); end > f.size {
		f.size = end
	}
	return written, nil
}

func (f *objFile) Truncate(size int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.size = size
	maxPage := (size + PageSize - 1) / PageSize
	for p := range f.cache {
		if p >= maxPage {
			delete(f.cache, p)
			delete(f.dirty, p)
		}
	}
	return nil
}

func (f *objFile) Sync(_ vfs.SyncFlag) error {
	f.mu.Lock()
	if len(f.dirty) == 0 && f.size == 0 {
		f.mu.Unlock()
		return nil
	}
	toFlush := make(map[int64][]byte, len(f.dirty))
	for pageNum := range f.dirty {
		if pg, ok := f.cache[pageNum]; ok {
			cp := make([]byte, len(pg))
			copy(cp, pg)
			toFlush[pageNum] = cp
		}
	}
	size := f.size
	f.mu.Unlock()

	ctx := context.Background()
	var wg sync.WaitGroup
	var errMu sync.Mutex
	var firstErr error
	for pageNum, data := range toFlush {
		wg.Add(1)
		go func(pn int64, b []byte) {
			defer wg.Done()
			if err := f.vfs.store.Put(ctx, f.vfs.pageKey(f.name, pn), b); err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
			}
		}(pageNum, data)
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}

	metaBytes, err := json.Marshal(metaDoc{Size: size, UpdatedAt: time.Now().UnixMilli()})
	if err != nil {
		return err
	}
	if err := f.vfs.store.Put(ctx, f.vfs.metaKey(f.name), metaBytes); err != nil {
		return err
	}

	f.mu.Lock()
	for pageNum := range toFlush {
		delete(f.dirty, pageNum)
	}
	f.mu.Unlock()
	return nil
}

func (f *objFile) Close() error {
	return f.Sync(0)
}

func (f *objFile) Size() (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.size, nil
}

func (f *objFile) Lock(_ vfs.LockLevel) error        { return nil }
func (f *objFile) Unlock(_ vfs.LockLevel) error      { return nil }
func (f *objFile) CheckReservedLock() (bool, error)  { return false, nil }
func (f *objFile) SectorSize() int                   { return PageSize }
func (f *objFile) DeviceCharacteristics() vfs.DeviceCharacteristic {
	return vfs.IOCAP_ATOMIC4K | vfs.IOCAP_SAFE_APPEND | vfs.IOCAP_SEQUENTIAL
}

type memFile struct {
	mu   sync.Mutex
	data []byte
}

func (m *memFile) ReadAt(p []byte, off int64) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if off >= int64(len(m.data)) {
		return 0, io.EOF
	}
	n := copy(p, m.data[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (m *memFile) WriteAt(p []byte, off int64) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	end := int(off) + len(p)
	if end > len(m.data) {
		grown := make([]byte, end)
		copy(grown, m.data)
		m.data = grown
	}
	return copy(m.data[off:], p), nil
}

func (m *memFile) Truncate(size int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if int(size) < len(m.data) {
		m.data = m.data[:size]
	}
	return nil
}

func (m *memFile) Sync(_ vfs.SyncFlag) error        { return nil }
func (m *memFile) Close() error                     { return nil }
func (m *memFile) Size() (int64, error)             { m.mu.Lock(); defer m.mu.Unlock(); return int64(len(m.data)), nil }
func (m *memFile) Lock(_ vfs.LockLevel) error       { return nil }
func (m *memFile) Unlock(_ vfs.LockLevel) error     { return nil }
func (m *memFile) CheckReservedLock() (bool, error) { return false, nil }
func (m *memFile) SectorSize() int                  { return PageSize }
func (m *memFile) DeviceCharacteristics() vfs.DeviceCharacteristic {
	return vfs.IOCAP_ATOMIC
}
